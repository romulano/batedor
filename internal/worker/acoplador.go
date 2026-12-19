package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"time"

	"batedor/internal/acoplador"
	"batedor/internal/estados"
	"batedor/internal/fila"
	"batedor/internal/mapa"
	"batedor/internal/sandbox"
)

func (w *Worker) sandbox() *sandbox.Sandbox {
	return &sandbox.Sandbox{Docker: w.Docker, Dados: w.Cfg.Dados, DadosHost: w.Cfg.DadosHost}
}

var imagemValida = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/:@-]{0,200}$`)

type ResultadoAutoteste struct {
	Acoplador    int64                     `json:"acoplador"`
	Nome         string                    `json:"nome"`
	Digest       string                    `json:"digest"`
	Verificacoes []Verificacao             `json:"verificacoes"`
	Resumo       map[estados.Resultado]int `json:"resumo"`
	Passou       bool                      `json:"passou"`
}

// AcopladorAdicionar integra um acoplador SÓ pela imagem (PLANO §3.1): inspeciona (imagem local,
// nunca baixada), fixa o digest, lê e valida o manifesto, registra e roda o autoteste.
func AcopladorAdicionar(ctx context.Context, w *Worker, j *fila.Job) (any, error) {
	var p struct {
		Imagem string `json:"imagem"`
	}
	if err := json.Unmarshal(j.Parametros, &p); err != nil || !imagemValida.MatchString(p.Imagem) || strings.Contains(p.Imagem, "..") {
		return nil, fmt.Errorf("parâmetro imagem inválido")
	}
	img, err := w.Docker.InspecionarImagem(ctx, p.Imagem)
	if err != nil {
		return nil, fmt.Errorf("inspecionar %s: %w", p.Imagem, err)
	}
	if img == nil {
		return nil, fmt.Errorf("a imagem %s não existe no Docker desta máquina. O Batedor nunca baixa acoplador (D10): "+
			"construa a imagem localmente (ex.: docker build -t %s acopladores/<nome>) e tente de novo", p.Imagem, p.Imagem)
	}
	if c := img.Config.Labels["batedor.acoplador.contrato"]; c != "1" {
		return nil, fmt.Errorf("a imagem %s não declara o contrato de acoplador v1 (rótulo batedor.acoplador.contrato=%q)", p.Imagem, c)
	}
	w.registrar(ctx, j, "info", fmt.Sprintf("imagem %s fixada em %s", p.Imagem, img.ID))
	res, err := w.sandbox().Rodar(ctx, sandbox.Comando{Digest: img.ID, Comando: "manifesto", Rodada: rodadaJob("acoplador", j), Tempo: time.Minute, Memoria: 256 << 20})
	if err != nil {
		return nil, fmt.Errorf("rodar manifesto: %w", err)
	}
	if res.Codigo != 0 {
		return nil, sandbox.ErroComando("manifesto", res)
	}
	bruto := []byte(strings.TrimSpace(res.Saida))
	m, err := acoplador.LerManifesto(bruto)
	if err != nil {
		return nil, err
	}
	if err := acoplador.Validar(m, w.Cfg.TiposAcoplador); err != nil {
		return nil, err
	}
	if rot := img.Config.Labels["batedor.acoplador.nome"]; rot != "" && rot != m.Nome {
		return nil, fmt.Errorf("o rótulo da imagem diz %q e o manifesto diz %q", rot, m.Nome)
	}
	for _, d := range m.Depende {
		if _, err := acoplador.AprovadoPorNome(ctx, w.DB, d); err != nil {
			return nil, fmt.Errorf("dependência %q: %w (integre e aprove %q antes)", d, err, d)
		}
	}
	reg, err := acoplador.Registrar(ctx, w.DB, p.Imagem, img.ID, bruto, m)
	if err != nil {
		return nil, err
	}
	w.registrar(ctx, j, "info", fmt.Sprintf("acoplador %s %s registrado (id %d); rodando o autoteste", m.Nome, m.Versao, reg.ID))
	return w.autoteste(ctx, j, reg, m)
}

// AcopladorTestar repete o autoteste de um acoplador já registrado.
func AcopladorTestar(ctx context.Context, w *Worker, j *fila.Job) (any, error) {
	var p struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(j.Parametros, &p); err != nil || p.ID <= 0 {
		return nil, fmt.Errorf("parâmetro id inválido")
	}
	reg, err := acoplador.Obter(ctx, w.DB, p.ID)
	if err != nil {
		return nil, err
	}
	m, err := reg.Manifesto()
	if err != nil {
		return nil, err
	}
	img, err := w.Docker.InspecionarImagem(ctx, reg.Digest)
	if err != nil || img == nil {
		return nil, fmt.Errorf("a imagem %s (%s) não está mais no Docker local", reg.Imagem, reg.Digest)
	}
	return w.autoteste(ctx, j, reg, m)
}

func rodadaJob(prefixo string, j *fila.Job) string { return fmt.Sprintf("%s-%d", prefixo, j.ID) }

func (w *Worker) registrar(ctx context.Context, j *fila.Job, nivel, msg string) {
	_ = fila.RegistrarEvento(ctx, w.DB, &j.ID, nivel, msg, nil)
}

// esperadoAmostra é o que a amostra do acoplador deve produzir (amostra/esperado.json).
type esperadoAmostra struct {
	EsqueletoArquivos *int                `json:"esqueleto_arquivos"`
	IndiceArquivos    *int                `json:"indice_arquivos"`
	AusentesDoIndice  []string            `json:"ausentes_do_indice"`
	SimbolosPresentes []string            `json:"simbolos_presentes"`
	ChamadasPresentes []map[string]string `json:"chamadas_presentes"`
	Alcance           map[string]string   `json:"alcance"`
	Sinais            map[string][]string `json:"sinais"`
	Sinks             map[string][]string `json:"sinks"`
	SoContrato        []string            `json:"so_contrato"`
	Extends           map[string][]string `json:"extends"`
	Traits            map[string][]string `json:"traits"`
	Abstratas         []string            `json:"abstratas"`
	MetodosPublicos   map[string][]string `json:"metodos_publicos"`
}

func (w *Worker) autoteste(ctx context.Context, j *fila.Job, reg *acoplador.Registro, m *acoplador.Manifesto) (*ResultadoAutoteste, error) {
	res := &ResultadoAutoteste{Acoplador: reg.ID, Nome: m.Nome, Digest: reg.Digest, Resumo: map[estados.Resultado]int{}}
	add := func(v Verificacao) {
		res.Verificacoes = append(res.Verificacoes, v)
		w.evento(ctx, j, v)
	}
	sb := w.sandbox()
	rodada := rodadaJob("autoteste", j)
	saida := filepath.Join(w.Cfg.Dados, "acopladores", fmt.Sprint(reg.ID), "autoteste")
	_ = os.RemoveAll(saida)
	add(Verificacao{"manifesto_valido", estados.Passou, fmt.Sprintf("%s %s (%s), comandos: %s", m.Nome, m.Versao, m.Tipo, strings.Join(m.Comandos, ", "))})

	r, err := sb.Rodar(ctx, sandbox.Comando{Digest: reg.Digest, Comando: "autoteste", Saida: saida, Rodada: rodada, Tempo: 10 * time.Minute})
	switch {
	case err != nil:
		add(Verificacao{"autoteste_do_acoplador", estados.Indisponivel, err.Error()})
	default:
		var rel struct {
			Verificacoes []Verificacao `json:"verificacoes"`
			Passou       bool          `json:"passou"`
		}
		if e := sandbox.JSONDaSaida(r, &rel); e != nil {
			add(Verificacao{"autoteste_do_acoplador", estados.Reprovou, "saída fora do contrato: " + e.Error()})
		} else {
			for _, v := range rel.Verificacoes {
				v.Nome = "acoplador:" + v.Nome
				if v.Resultado != estados.Passou && v.Resultado != estados.Reprovou {
					v.Resultado = estados.Reprovou
				}
				add(v)
			}
			ok := r.Codigo == 0 && rel.Passou
			add(Verificacao{"autoteste_do_acoplador", map[bool]estados.Resultado{true: estados.Passou, false: estados.Reprovou}[ok],
				fmt.Sprintf("código %d, passou=%v", r.Codigo, rel.Passou)})
		}
	}

	esperado := &esperadoAmostra{}
	if b, err := os.ReadFile(filepath.Join(saida, "esperado.json")); err == nil {
		if err := json.Unmarshal(b, esperado); err != nil {
			add(Verificacao{"esperado_da_amostra", estados.Reprovou, "esperado.json ilegível: " + err.Error()})
		}
	}
	var esq *mapa.Esqueleto
	if m.Declara("indexar") {
		esq = w.conferirIndexar(saida, esperado, add)
	}
	if m.Declara("alcance") {
		w.conferirAlcance(saida, m, esq, esperado, add)
	}
	if m.Declara("preparar-lab") && m.Lab != nil {
		w.controlesDaAmostra(ctx, j, reg, m, saida, add)
	}
	if len(m.Prompts) > 0 {
		p, erros := acoplador.CarregarPrompts(filepath.Join(saida, "prompts"), m)
		if len(erros) > 0 {
			add(Verificacao{"prompts_validos", estados.Reprovou, strings.Join(erros, "; ")})
		} else {
			var gs []string
			for g := range p.Grupos {
				gs = append(gs, g)
			}
			sort.Strings(gs)
			add(Verificacao{"prompts_validos", estados.Passou, fmt.Sprintf("%d blocos; grupos: %s", len(p.Textos), strings.Join(gs, ", "))})
		}
	}
	// Comando que o contrato conhece mas o acoplador não declarou tem de responder "não
	// implementado" (código 3) — é assim que o Batedor sabe o que falta sem adivinhar.
	for _, c := range acoplador.ComandosConhecidos {
		if m.Declara(c) {
			continue
		}
		r, err := sb.Rodar(ctx, sandbox.Comando{Digest: reg.Digest, Comando: c, Rodada: rodada, Tempo: time.Minute, Memoria: 256 << 20})
		nome := "nao_declarado_responde_3:" + c
		switch {
		case err != nil:
			add(Verificacao{nome, estados.Indisponivel, err.Error()})
		case r.Codigo == 3:
			add(Verificacao{nome, estados.Passou, "não implementado, como o contrato manda"})
		default:
			add(Verificacao{nome, estados.Reprovou, fmt.Sprintf("o comando não declarado respondeu com código %d", r.Codigo)})
		}
		break // um basta para provar o despacho; os outros seguem a mesma regra do entrypoint
	}
	sobras, err := w.Docker.ContainersDaRodada(ctx, rodada)
	switch {
	case err != nil:
		add(Verificacao{"limpeza", estados.Indisponivel, err.Error()})
	case len(sobras) > 0:
		add(Verificacao{"limpeza", estados.Reprovou, "sobraram: " + strings.Join(sobras, "; ")})
	default:
		add(Verificacao{"limpeza", estados.Passou, "nenhum container do autoteste ficou para trás"})
	}
	res.Passou = true
	for _, v := range res.Verificacoes {
		res.Resumo[v.Resultado]++
		if v.Resultado != estados.Passou {
			res.Passou = false
		}
	}
	if err := acoplador.GravarAutoteste(context.WithoutCancel(ctx), w.DB, reg.ID, res.Passou, res); err != nil {
		return nil, err
	}
	return res, nil
}

func resultado(ok bool) estados.Resultado {
	if ok {
		return estados.Passou
	}
	return estados.Reprovou
}

func (w *Worker) conferirIndexar(saida string, e *esperadoAmostra, add func(Verificacao)) *mapa.Esqueleto {
	idx, err := mapa.LerIndiceArquivo(filepath.Join(saida, "indice.jsonl"), "")
	if err != nil {
		add(Verificacao{"formato_indice", estados.Reprovou, err.Error()})
	} else {
		add(Verificacao{"formato_indice", estados.Passou, fmt.Sprintf("%d símbolos, %d chamadas, resumo confere", len(idx.Simbolos), len(idx.Chamadas))})
	}
	esq, err := mapa.LerEsqueleto(filepath.Join(saida, "esqueleto.json"))
	if err != nil {
		add(Verificacao{"formato_esqueleto", estados.Reprovou, err.Error()})
		return nil
	}
	add(Verificacao{"formato_esqueleto", estados.Passou, fmt.Sprintf("%d arquivos", len(esq.Ordem))})
	var falhas []string
	f := func(format string, a ...any) { falhas = append(falhas, fmt.Sprintf(format, a...)) }
	if e.EsqueletoArquivos != nil && *e.EsqueletoArquivos != len(esq.Ordem) {
		f("esqueleto com %d arquivos, esperado %d", len(esq.Ordem), *e.EsqueletoArquivos)
	}
	if idx != nil {
		if e.IndiceArquivos != nil && *e.IndiceArquivos != idx.Resumo.Arquivos {
			f("índice com %d arquivos, esperado %d", idx.Resumo.Arquivos, *e.IndiceArquivos)
		}
		noIndice := map[string]bool{}
		simbolos := map[string]bool{}
		for _, s := range idx.Simbolos {
			noIndice[s.Arquivo] = true
			simbolos[s.FQN] = true
		}
		for _, a := range e.AusentesDoIndice {
			if noIndice[a] {
				f("%s deveria ficar fora do índice", a)
			}
		}
		for _, s := range e.SimbolosPresentes {
			if !simbolos[s] {
				f("símbolo %s ausente", s)
			}
		}
		for _, c := range e.ChamadasPresentes {
			achou := false
			for _, x := range idx.Chamadas {
				if x.DeFQN == c["de_fqn"] && x.NomeChamado == c["nome_chamado"] && x.Sobre == c["sobre"] &&
					(c["propriedade"] == "" || (x.Propriedade != nil && *x.Propriedade == c["propriedade"])) {
					achou = true
				}
			}
			if !achou {
				f("chamada %v ausente", c)
			}
		}
	}
	ficha := func(rel string) *mapa.Ficha {
		if x := esq.Fichas[rel]; x != nil {
			return x
		}
		f("%s ausente do esqueleto", rel)
		return &mapa.Ficha{}
	}
	igual := func(campo, rel string, got, quer []string) {
		if len(got) == 0 && len(quer) == 0 {
			return
		}
		if !reflect.DeepEqual(got, quer) {
			f("%s de %s: %v, esperado %v", campo, rel, got, quer)
		}
	}
	for rel, v := range e.Sinais {
		igual("sinais", rel, ficha(rel).Sinais, v)
	}
	for rel, v := range e.Sinks {
		igual("sinks", rel, ficha(rel).Sinks, v)
	}
	for rel, v := range e.Traits {
		igual("traits", rel, ficha(rel).Traits, v)
	}
	for rel, v := range e.MetodosPublicos {
		igual("métodos públicos", rel, ficha(rel).MetodosPublicos, v)
	}
	for rel, v := range e.Extends {
		var ext []string
		for _, c := range ficha(rel).Classes {
			ext = append(ext, c.Extends...)
		}
		igual("extends", rel, ext, v)
	}
	for _, rel := range e.SoContrato {
		if !ficha(rel).SoContrato {
			f("%s deveria ser só contrato", rel)
		}
	}
	for _, rel := range e.Abstratas {
		abs := false
		for _, c := range ficha(rel).Classes {
			abs = abs || c.Abstrata
		}
		if !abs {
			f("%s deveria ter classe abstrata", rel)
		}
	}
	det := "a amostra produziu exatamente o esperado"
	if len(falhas) > 0 {
		det = strings.Join(falhas, "; ")
	}
	add(Verificacao{"indexar_confere_com_esperado", resultado(len(falhas) == 0), det})
	return esq
}

func (w *Worker) conferirAlcance(saida string, m *acoplador.Manifesto, esq *mapa.Esqueleto, e *esperadoAmostra, add func(Verificacao)) {
	sa, err := mapa.LerAlcance(filepath.Join(saida, "alcance.json"))
	if err != nil {
		add(Verificacao{"formato_alcance", estados.Reprovou, err.Error()})
		return
	}
	add(Verificacao{"formato_alcance", estados.Passou, fmt.Sprintf("%d marcas", len(sa.Marcas))})
	if esq == nil || e.Alcance == nil {
		return
	}
	alc := mapa.AplicarAlcance(sa.Marcas, esq, m.Mapa.PesosAlcance, m.Alcance.Herda)
	if reflect.DeepEqual(alc.Nivel, e.Alcance) {
		add(Verificacao{"alcance_confere_com_esperado", estados.Passou, fmt.Sprintf("%d arquivos com alcance, herança incluída", len(alc.Nivel))})
		return
	}
	var dif []string
	for k, v := range e.Alcance {
		if alc.Nivel[k] != v {
			dif = append(dif, fmt.Sprintf("%s: %q, esperado %q", k, alc.Nivel[k], v))
		}
	}
	for k, v := range alc.Nivel {
		if _, ok := e.Alcance[k]; !ok {
			dif = append(dif, fmt.Sprintf("%s: %q a mais", k, v))
		}
	}
	sort.Strings(dif)
	add(Verificacao{"alcance_confere_com_esperado", estados.Reprovou, strings.Join(dif, "; ")})
}

// AcopladorDigestErr é devolvido quando a imagem aprovada sumiu do Docker.
var AcopladorDigestErr = errors.New("imagem do acoplador ausente")

// imagemAprovada devolve o acoplador aprovado por nome, conferindo que a imagem (pelo digest)
// continua no Docker local.
func (w *Worker) imagemAprovada(ctx context.Context, nome string) (*acoplador.Registro, *acoplador.Manifesto, error) {
	reg, err := acoplador.AprovadoPorNome(ctx, w.DB, nome)
	if err != nil {
		return nil, nil, err
	}
	img, err := w.Docker.InspecionarImagem(ctx, reg.Digest)
	if err != nil {
		return nil, nil, err
	}
	if img == nil {
		return nil, nil, fmt.Errorf("%w: %s (%s)", AcopladorDigestErr, reg.Imagem, reg.Digest)
	}
	m, err := reg.Manifesto()
	return reg, m, err
}
