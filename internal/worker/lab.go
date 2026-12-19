package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"batedor/internal/acoplador"
	"batedor/internal/estados"
	"batedor/internal/fila"
	"batedor/internal/fonte"
	"batedor/internal/lab"
	"batedor/internal/nucleo"
)

// novoLab devolve o lab do acoplador aprovado.
func (w *Worker) novoLab(ctx context.Context, j *fila.Job, reg *acoplador.Registro, m *acoplador.Manifesto) *lab.Lab {
	return &lab.Lab{SB: w.sandbox(), Docker: w.Docker, Dados: w.Cfg.Dados, ImagemBatedor: w.Cfg.Imagem, Reg: reg, Man: m,
		Log: func(nivel, msg string) { w.registrar(ctx, j, nivel, msg) }}
}

// casoControle: um PoC de controle e o veredito que a TABELA tem de dar para ele.
type casoControle struct {
	nome     string // chave em lab.controles (o arquivo do PoC)
	esperado string
	rotulo   string // nome da verificação e da pasta; vazio = nome
}

func (c casoControle) id() string {
	if c.rotulo != "" {
		return c.rotulo
	}
	return c.nome
}

var controlesPadrao = []casoControle{
	{nome: "positivo", esperado: nucleo.Comprovado},
	{nome: "negativo", esperado: nucleo.RefutadoPorExecucao},
	{nome: "harness", esperado: nucleo.Invalido},
	{nome: "rede", esperado: nucleo.RefutadoPorExecucao},
}

// rodarControle roda um controle e confere o veredito. O refutador não existe aqui: o controle
// mede o LAB (harness, marcadores, rede), não uma hipótese.
func (w *Worker) rodarControle(ctx context.Context, lb *lab.Lab, p *lab.Pronto, dirControles, dirExec, rodada string,
	c casoControle, spec *lab.Spec, servidor string) Verificacao {
	nome := "controle_" + c.id()
	rel := lb.Man.Lab.Controles[c.nome]
	b, err := os.ReadFile(filepath.Join(dirControles, filepath.Base(rel)))
	if err != nil {
		return Verificacao{nome, estados.Reprovou, "controle ausente: " + err.Error()}
	}
	nonce := nucleo.NovoNonce()
	res, err := lb.RodarPoC(ctx, p, lab.PedidoPoC{Dir: filepath.Join(dirExec, c.id()), Codigo: strings.ReplaceAll(string(b), "__NONCE__", nonce),
		Nonce: nonce, Spec: spec, Servidor: servidor, Rodada: rodada})
	if err != nil {
		return Verificacao{nome, estados.Indisponivel, err.Error()}
	}
	dec := nucleo.VereditoCiclo(res.Execucao, nucleo.Refutacao{})
	_ = gravarJSON(filepath.Join(dirExec, c.id(), "resultado.json"), map[string]any{"execucao": res, "decisao": dec, "esperado": c.esperado})
	det := fmt.Sprintf("veredito %s (esperado %s); código %d; nonce=%v positivo=%v efeito=%v quieto=%v",
		dec.Veredito, c.esperado, res.CodigoDeSaida, res.TemNonce, res.ControlePositivoOK, res.Disparou, res.NegativoQuieto)
	if res.ErroHarness != "" {
		det += "; " + nucleo.Corte(res.ErroHarness, 120)
	}
	if res.SobMedida != nil {
		var et []string
		for _, e := range res.SobMedida.Etapas {
			et = append(et, fmt.Sprintf("%s:%v", e.Etapa, e.OK))
		}
		det += fmt.Sprintf("; etapas %s; %.0f s", strings.Join(et, " "), res.SobMedida.Segundos)
		if res.Estado == nucleo.ExecSemLab {
			for _, e := range res.SobMedida.Etapas {
				if !e.OK {
					det += "; " + nucleo.Corte(e.Saida, 300)
				}
			}
		}
	}
	if len(res.Sobras) > 0 {
		return Verificacao{nome, estados.Reprovou, det + "; SOBROU: " + strings.Join(res.Sobras, "; ")}
	}
	return Verificacao{nome, resultado(dec.Veredito == c.esperado), det}
}

// conferirLimpeza: nenhum container nem rede das rodadas ficou para trás.
func (w *Worker) conferirLimpeza(ctx context.Context, rodadas []string) Verificacao {
	var sobras []string
	for _, r := range rodadas {
		cs, err := w.Docker.ContainersDaRodada(ctx, r)
		if err != nil {
			return Verificacao{"limpeza", estados.Indisponivel, err.Error()}
		}
		rs, err := w.Docker.RedesDaRodada(ctx, r)
		if err != nil {
			return Verificacao{"limpeza", estados.Indisponivel, err.Error()}
		}
		sobras = append(sobras, cs...)
		for _, x := range rs {
			sobras = append(sobras, "rede "+x)
		}
	}
	if len(sobras) > 0 {
		return Verificacao{"limpeza", estados.Reprovou, "sobraram: " + strings.Join(sobras, "; ")}
	}
	return Verificacao{"limpeza", estados.Passou, fmt.Sprintf("nenhum container nem rede de %d execução(ões) ficou para trás", len(rodadas))}
}

// controlesDaAmostra: parte de lab do autoteste — os controles no lab da AMOSTRA (sem rede).
func (w *Worker) controlesDaAmostra(ctx context.Context, j *fila.Job, reg *acoplador.Registro, m *acoplador.Manifesto, saida string, add func(Verificacao)) {
	lb := w.novoLab(ctx, j, reg, m)
	p := &lab.Pronto{Acoplador: m.Nome, Digest: reg.Digest, Tag: "amostra", Dir: filepath.Join(saida, "lab-amostra")}
	// Cada linguagem instala de um jeito (vendor/, node_modules/, um binário compilado): basta o
	// lab da amostra existir e não estar vazio; quem prova que ele funciona são os controles.
	if ents, err := os.ReadDir(p.App()); err != nil || len(ents) == 0 {
		add(Verificacao{"lab_da_amostra", estados.Reprovou, "o autoteste do acoplador não deixou o lab da amostra em /saida/lab-amostra/app"})
		return
	}
	var rodadas []string
	for _, c := range controlesPadrao {
		if m.Lab.Controles[c.nome] == "" {
			continue
		}
		r := fmt.Sprintf("autoteste-%d-%s", j.ID, c.nome)
		rodadas = append(rodadas, r)
		add(w.rodarControle(ctx, lb, p, filepath.Join(saida, "controle"), filepath.Join(saida, "execucoes"), r, c, nil, ""))
	}
	v := w.conferirLimpeza(ctx, rodadas)
	v.Nome = "limpeza_do_lab"
	add(v)
}

type paramsLab struct {
	Acoplador   string `json:"acoplador"`
	Tag         string `json:"tag"`
	Refazer     bool   `json:"refazer"`
	SemSobMedia bool   `json:"sem_sob_medida"`
	Servicos    bool   `json:"servicos"` // sobe cada serviço do catálogo que o acoplador aceita
}

func (w *Worker) labDoJob(ctx context.Context, j *fila.Job) (*lab.Lab, *Alvo, paramsLab, error) {
	var p paramsLab
	if err := json.Unmarshal(j.Parametros, &p); err != nil || p.Acoplador == "" {
		return nil, nil, p, fmt.Errorf("parâmetros: acoplador e tag são obrigatórios")
	}
	if err := fonte.ValidarRef(p.Tag); err != nil {
		return nil, nil, p, err
	}
	a, err := w.prepararAlvo(ctx, j, p.Acoplador, false)
	if err != nil {
		return nil, nil, p, err
	}
	if a.Man.Lab == nil || !a.Man.Declara("preparar-lab") {
		return nil, nil, p, fmt.Errorf("o acoplador %s não tem lab", a.Man.Nome)
	}
	return w.novoLab(ctx, j, a.Reg, a.Man), a, p, nil
}

// LabPreparar monta (ou reaproveita) o lab de uma tag.
func LabPreparar(ctx context.Context, w *Worker, j *fila.Job) (any, error) {
	lb, a, p, err := w.labDoJob(ctx, j)
	if err != nil {
		return nil, err
	}
	return lb.Preparar(ctx, a.Repo, p.Tag, rodadaJob("lab", j), p.Refazer)
}

type ResultadoLabControle struct {
	Acoplador    string                    `json:"acoplador"`
	Tag          string                    `json:"tag"`
	Lab          *lab.Pronto               `json:"lab"`
	Normalizacao *lab.Normalizado          `json:"normalizacao,omitempty"`
	Verificacoes []Verificacao             `json:"verificacoes"`
	Resumo       map[estados.Resultado]int `json:"resumo"`
	Passou       bool                      `json:"passou"`
}

// LabControle: a prova do lab numa tag real (critério da F4) — controle positivo dispara,
// negativo fica quieto, erro de harness é detectado, o PoC não tem rede; o lab sob medida monta
// serviço, extensão, pacote e servidor numa rede interna; e nada sobra no Docker.
func LabControle(ctx context.Context, w *Worker, j *fila.Job) (any, error) {
	lb, a, p, err := w.labDoJob(ctx, j)
	if err != nil {
		return nil, err
	}
	res := &ResultadoLabControle{Acoplador: a.Man.Nome, Tag: p.Tag, Resumo: map[estados.Resultado]int{}}
	add := func(v Verificacao) {
		res.Verificacoes = append(res.Verificacoes, v)
		w.evento(ctx, j, v)
	}
	pronto, err := lb.Preparar(ctx, a.Repo, p.Tag, rodadaJob("lab", j), p.Refazer)
	if err != nil {
		add(Verificacao{"lab_preparado", estados.Reprovou, err.Error()})
	} else {
		res.Lab = pronto
		add(Verificacao{"lab_preparado", estados.Passou, fmt.Sprintf("%s · %s · %d pacotes · versão conferida %v · de cache: %v",
			pronto.Runtime, pronto.Autoload, pronto.Pacotes, pronto.Conferido["versao"], pronto.DeCache)})
		controles := filepath.Join(w.Cfg.Dados, "acopladores", fmt.Sprint(a.Reg.ID), "autoteste", "controle")
		dirExec := filepath.Join(lb.Dir(p.Tag), "controles", fmt.Sprint(j.ID))
		var rodadas []string
		for _, c := range controlesPadrao {
			if a.Man.Lab.Controles[c.nome] == "" {
				continue
			}
			r := fmt.Sprintf("lab-%d-%s", j.ID, c.nome)
			rodadas = append(rodadas, r)
			add(w.rodarControle(ctx, lb, pronto, controles, dirExec, r, c, nil, ""))
		}
		if !p.SemSobMedia && a.Man.Lab.ControleSobMedida != nil && a.Man.Lab.Controles["sob_medida"] != "" {
			servidor := ""
			if rel := a.Man.Lab.Controles["servidor"]; rel != "" {
				b, _ := os.ReadFile(filepath.Join(controles, filepath.Base(rel)))
				servidor = string(b)
			}
			norm := lab.Normalizar(a.Man.Lab.ControleSobMedida, a.Man, pronto.Instalados(), servidor != "")
			res.Normalizacao = &norm
			okN := norm.Aceito != nil && len(norm.Recusado) == 0
			add(Verificacao{"sob_medida_normalizado", resultado(okN), fmt.Sprintf("aceito: %s; recusado %v", norm.Aceito.Resumo(), norm.Recusado)})
			if okN {
				r := fmt.Sprintf("lab-%d-sob-medida", j.ID)
				rodadas = append(rodadas, r)
				add(w.rodarControle(ctx, lb, pronto, controles, dirExec, r, casoControle{nome: "sob_medida", esperado: nucleo.Comprovado}, norm.Aceito, servidor))
			}
		}
		if p.Servicos && a.Man.Lab.Controles["negativo"] != "" {
			// Cada serviço sozinho: sobe com usuário/tmpfs do catálogo, a porta abre, o PoC
			// (o controle negativo) roda ao lado e tudo é desmontado.
			for _, nome := range a.Man.Lab.Servicos {
				s, ok := lab.Catalogo[nome]
				if !ok {
					continue
				}
				r := fmt.Sprintf("lab-%d-servico-%s", j.ID, nome)
				rodadas = append(rodadas, r)
				spec := &lab.Spec{Servicos: []lab.ItemVersao{{Nome: nome, Versao: s.Tag}}}
				add(w.rodarControle(ctx, lb, pronto, controles, dirExec, r,
					casoControle{nome: "negativo", esperado: nucleo.RefutadoPorExecucao, rotulo: "servico_" + nome}, spec, ""))
			}
		}
		add(w.conferirLimpeza(ctx, rodadas))
		if sobra, _ := filepath.Glob(filepath.Join(lb.Dir(p.Tag), "sob-medida-*")); len(sobra) > 0 {
			add(Verificacao{"pastas_do_sob_medida", estados.Reprovou, "sobraram: " + strings.Join(sobra, ", ")})
		}
	}
	res.Passou = true
	for _, v := range res.Verificacoes {
		res.Resumo[v.Resultado]++
		if v.Resultado != estados.Passou {
			res.Passou = false
		}
	}
	return res, nil
}
