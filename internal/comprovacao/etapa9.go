package comprovacao

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"batedor/internal/caca"
	"batedor/internal/lab"
	"batedor/internal/llm"
	"batedor/internal/nucleo"
)

// Etapa 9: o papel `reprodutor` escreve o roteiro (≤ 12 passos) e um script independente; o
// script volta ao lab selado com um NONCE NOVO. Só CVE_CANDIDATA ganha roteiro. A etapa 9 nunca
// muda o rótulo da etapa 8: decide só `pronto_para_humano`.

// PassoRoteiro: um passo do roteiro.
type PassoRoteiro struct {
	N        any    `json:"n"`
	Acao     string `json:"acao"`
	Comando  any    `json:"comando"`
	Esperado string `json:"esperado"`
}

// Conferencia: a execução do script com o nonce desta etapa.
type Conferencia struct {
	Nonce         string            `json:"nonce_da_conferencia"`
	Arquivo       string            `json:"arquivo,omitempty"`
	CodigoDeSaida int               `json:"codigo_de_saida"`
	Marcadores    nucleo.Marcadores `json:"marcadores"`
	Saida         string            `json:"saida,omitempty"`
}

// ItemEtapa9: o roteiro de um item.
type ItemEtapa9 struct {
	N                int            `json:"n"`
	Nonce            string         `json:"nonce"`
	Parte            string         `json:"parte"`
	Classe           string         `json:"classe"`
	Onde             string         `json:"onde"`
	VereditoEtapa8   string         `json:"veredito_etapa8"`
	Resumo           string         `json:"resumo,omitempty"`
	Preparo          []string       `json:"preparo,omitempty"`
	Passos           []PassoRoteiro `json:"passos,omitempty"`
	Codigo           string         `json:"codigo,omitempty"`
	Observar         string         `json:"observar,omitempty"`
	Limpar           []string       `json:"limpar,omitempty"`
	Estado           string         `json:"estado"`
	PorQue           string         `json:"por_que"`
	Conferencia      *Conferencia   `json:"conferencia,omitempty"`
	ProntoParaHumano bool           `json:"pronto_para_humano"`
	Modelo           string         `json:"modelo,omitempty"`
	Quando           string         `json:"quando"`
}

// Etapa9: reproducao.json de uma rodada.
type Etapa9 struct {
	Quando            string         `json:"quando"`
	Candidatas        int            `json:"candidatas"`
	Reaproveitados    int            `json:"reaproveitados"`
	PorEstado         map[string]int `json:"por_estado"`
	ProntosParaHumano int            `json:"prontos_para_humano"`
	Itens             []ItemEtapa9   `json:"itens"`
	Regra             string         `json:"regra"`
}

// RegraEtapa9 vai no fim do capítulo.
const RegraEtapa9 = "`pronto_para_humano` exige CVE_CANDIDATA na etapa 8 **e** roteiro conferido por execução com nonce novo. Roteiro que não confere não rebaixa o veredito: sinaliza que o achado ainda não está pronto para sair da máquina."

func textoDe(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case nil:
		return ""
	default:
		return fmt.Sprint(x)
	}
}

func listaDe(v any) []string {
	var out []string
	if l, ok := v.([]any); ok {
		for _, x := range l {
			if s := textoDe(x); s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}

func passosDe(v any) []PassoRoteiro {
	var ps []PassoRoteiro
	b, _ := json.Marshal(v)
	_ = json.Unmarshal(b, &ps)
	return ps
}

// ambiente do item que só aparece num lab sob medida (o conferidor sobe o MESMO lab).
func (c *Config) ambiente(it *caca.Item, tag string) string {
	if it.LabSobMedida == nil || it.LabSobMedida.Aprovado == nil || !c.Prompts.Tem("reprodutor.ambiente") {
		return ""
	}
	srv := ""
	if s := c.servidorDoItem(it); s != "" {
		ling := ""
		if c.Man.Lab != nil {
			ling = c.Man.Lab.LinguagemPoC
		}
		srv = fmt.Sprintf("O servidor que o lab serve em http://app (o conferidor serve o MESMO arquivo):\n```%s\n%s\n```", ling, nucleo.Corte(s, 5000))
	}
	t, err := c.Prompts.Montar("reprodutor.ambiente", map[string]string{"descricao": it.LabSobMedida.Aprovado.Resumo() + " · " + tag, "servidor": srv, "tag": tag})
	if err != nil {
		return ""
	}
	return t
}

func (c *Config) servidorDoItem(it *caca.Item) string {
	if c.Man.Lab == nil || it.Nonce == "" {
		return ""
	}
	ps, _ := filepath.Glob(filepath.Join(c.Dir, "pocs", "*-"+it.Nonce, "servidor"+c.Man.Lab.ExtensaoPoC))
	for _, p := range ps {
		if b, err := os.ReadFile(p); err == nil {
			return string(b)
		}
	}
	return ""
}

func autorDoComprovador(it *caca.Item) *llm.Alvo {
	if q := it.Modelos["comprovador"]; q != nil && q.Casa != "" {
		return &llm.Alvo{Casa: q.Casa, Modelo: q.Modelo}
	}
	return nil
}

// RoteiroDe: o papel escreve, o lab confere.
func (c *Config) RoteiroDe(ctx context.Context, it *caca.Item, d8 ItemEtapa8) ItemEtapa9 {
	nonce := nucleo.NovoNonce()
	out := ItemEtapa9{N: it.N, Nonce: it.Nonce, Parte: it.Parte, Classe: it.Hipotese.Classe, Onde: it.Hipotese.Onde,
		VereditoEtapa8: d8.Veredito, Quando: c.agora()}
	if c.Prompts == nil || !c.Prompts.Grupos["reproducao"] {
		out.Estado, out.PorQue = nucleo.Indisponivel, "o acoplador não traz os prompts do reprodutor (grupo reproducao)"
		return out
	}
	if c.RT == nil {
		out.Estado, out.PorQue = nucleo.Indisponivel, "sem modelo nesta execução"
		return out
	}
	ext, campo := "", "codigo"
	if c.Man.Lab != nil {
		ext, campo = c.Man.Lab.ExtensaoPoC, c.Man.Lab.LinguagemPoC
	}
	fonte, saida := FonteESaida(c.Dir, ext, it)
	if fonte == "" {
		fonte = "(indisponível)"
	}
	if saida == "" {
		saida = "(indisponível)"
	}
	dec, _ := json.MarshalIndent(map[string]any{"veredito": d8.Veredito, "por_que": d8.PorQue, "limite": d8.Limite, "ressalvas": d8.Ressalvas}, "", " ")
	sis, err1 := c.Prompts.Montar("reprodutor.sistema", map[string]string{"nonce": nonce})
	ped, err2 := c.Prompts.Montar("reprodutor.pedido", map[string]string{"tag": it.Tag, "hipotese": it.Hipotese.JSON(), "decisao": string(dec),
		"poc": nucleo.Corte(fonte, 14000), "saida": nucleo.Corte(saida, 4000), "nonce": nonce, "ambiente": c.ambiente(it, it.Tag)})
	if err1 != nil || err2 != nil {
		out.Estado, out.PorQue = nucleo.Indisponivel, fmt.Sprintf("prompt do reprodutor: %v %v", err1, err2)
		return out
	}
	msgs := []llm.Mensagem{{Role: "system", Content: sis}, {Role: "user", Content: ped}}
	// Duas tentativas (resposta cortada no teto de tokens já custou uma candidata no antigo);
	// a segunda falha é INDISPONIVEL e aparece no laudo.
	var d map[string]any
	var r *llm.Resposta
	var ultimo error
	for t := 1; t <= 2; t++ {
		var err error
		r, d, err = llm.Pedir(ctx, c.RT, "reprodutor", msgs, llm.Exigencia{Campo: campo, NaoVazio: true}, autorDoComprovador(it), nil)
		if err == nil && len(passosDe(d["passos"])) == 0 {
			err = fmt.Errorf("papel reprodutor sem campo 'passos'")
		}
		if err == nil {
			ultimo = nil
			break
		}
		ultimo = err
	}
	if ultimo != nil {
		out.Estado, out.PorQue = nucleo.Indisponivel, "o papel reprodutor não respondeu: "+nucleo.Corte(ultimo.Error(), 200)
		return out
	}
	if r.Casa != "" {
		out.Modelo = r.Casa + "/" + r.ModeloPedido
	} else {
		out.Modelo = r.ModeloUsado
	}
	out.Resumo, out.Observar = textoDe(d["resumo"]), textoDe(d["observar"])
	out.Preparo, out.Limpar = listaDe(d["preparo"]), listaDe(d["limpar"])
	out.Passos = passosDe(d["passos"])
	if len(out.Passos) > 12 {
		out.Passos = out.Passos[:12]
	}
	out.Codigo = textoDe(d[campo])

	destino := filepath.Join(c.Dir, "reproducao", strings.ReplaceAll(it.Parte, ":", "-")+"-"+nonce)
	conf := &Conferencia{Nonce: nonce}
	var pronto *lab.Pronto
	var err error
	if c.PrepararLab != nil {
		pronto, err = c.PrepararLab(ctx, it.Tag)
	}
	estadoExec := nucleo.ExecSemLab
	if c.Lab != nil && pronto != nil && err == nil {
		var spec *lab.Spec
		srv := ""
		if it.LabSobMedida != nil && it.LabSobMedida.Aprovado != nil {
			spec = it.LabSobMedida.Aprovado
			if spec.HTTP != nil {
				srv = c.servidorDoItem(it)
			}
		}
		res, e := c.Lab.RodarPoC(ctx, pronto, lab.PedidoPoC{Dir: destino, Codigo: out.Codigo, Nonce: nonce, Spec: spec, Servidor: srv,
			Rodada: c.Rotulo + "-" + nonce[:12]})
		if e == nil && res != nil {
			estadoExec = res.Estado
			conf.Marcadores = res.Marcadores
			conf.CodigoDeSaida = res.CodigoDeSaida
			conf.Arquivo = filepath.Join(destino, "poc"+ext)
			conf.Saida = res.Saida
			if b, err := os.ReadFile(filepath.Join(destino, "saida.txt")); err == nil {
				conf.Saida = string(b)
				conf.Marcadores = nucleo.LerMarcadores(conf.Saida, nonce)
			}
			conf.Saida = nucleo.Fim(conf.Saida, 3000)
		}
	}
	out.Conferencia = conf
	out.Estado, out.PorQue = nucleo.EstadoReproducao(estadoExec, conf.Marcadores)
	out.ProntoParaHumano = nucleo.ProntoParaHumano(d8.Veredito, out.Estado)
	if err := os.MkdirAll(destino, 0o750); err == nil {
		_ = os.WriteFile(filepath.Join(destino, "ROTEIRO.md"), []byte(TextoDoRoteiro(out, ext)), 0o640)
	}
	return out
}

const (
	arquivoReproducao         = "reproducao.json"
	arquivoReproducaoAnterior = "reproducao.anterior.json"
)

// ArquivarReproducao: quando a etapa 9 não roda nesta execução, o reproducao.json de antes não
// descreve mais a rodada (o laudo e o export o leriam). Ele vira reproducao.anterior.json: fica
// para auditoria e para reaproveitar roteiro CONFERIDO se o item voltar a ser candidata.
func (c *Config) ArquivarReproducao() error {
	err := os.Rename(filepath.Join(c.Dir, arquivoReproducao), filepath.Join(c.Dir, arquivoReproducaoAnterior))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// Reproduzir roda a etapa 9 sobre as CVE_CANDIDATA da etapa 8. Roteiro já CONFERIDO numa execução
// anterior é reaproveitado (refazer=false).
func (c *Config) Reproduzir(ctx context.Context, e *caca.Estado, e8 *Etapa8, refazer bool) *Etapa9 {
	out := &Etapa9{Quando: c.agora(), PorEstado: map[string]int{}, Regra: RegraEtapa9}
	guardados := map[string]ItemEtapa9{}
	if !refazer {
		for _, nome := range []string{arquivoReproducaoAnterior, arquivoReproducao} {
			var ant Etapa9
			if b, err := os.ReadFile(filepath.Join(c.Dir, nome)); err == nil && json.Unmarshal(b, &ant) == nil {
				for _, x := range ant.Itens {
					if x.Estado == nucleo.Conferido && x.Nonce != "" {
						guardados[x.Nonce] = x
					}
				}
			}
		}
	}
	itens := map[string]*caca.Item{}
	for _, it := range e.Itens {
		if it.Nonce != "" {
			itens[it.Nonce] = it
		}
	}
	type alvo struct {
		it *caca.Item
		d8 ItemEtapa8
	}
	var alvos []alvo
	reaproveitados := 0
	for _, d := range e8.Itens {
		if d.Veredito != nucleo.CVECandidata {
			continue
		}
		if _, ok := guardados[d.Nonce]; ok {
			reaproveitados++
			continue
		}
		if it := itens[d.Nonce]; it != nil {
			alvos = append(alvos, alvo{it, d})
		}
	}
	c.fase("etapa 9 — roteiro de reprodução de %d candidata(s), conferido por execução no lab (%d já CONFERIDA(s) antes, reaproveitada(s))", len(alvos), reaproveitados)
	res := make([]ItemEtapa9, len(alvos))
	sem := make(chan struct{}, 3)
	var wg sync.WaitGroup
	for i, a := range alvos {
		wg.Add(1)
		go func(i int, a alvo) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			defer func() {
				if x := recover(); x != nil {
					res[i] = ItemEtapa9{N: a.it.N, Nonce: a.it.Nonce, Parte: a.it.Parte, Onde: a.it.Hipotese.Onde, Estado: nucleo.Indisponivel,
						PorQue: fmt.Sprintf("a etapa 9 falhou: %v", x), VereditoEtapa8: a.d8.Veredito}
				}
			}()
			res[i] = c.RoteiroDe(ctx, a.it, a.d8)
		}(i, a)
	}
	wg.Wait()
	for _, g := range guardados {
		res = append(res, g)
	}
	out.Reaproveitados = len(guardados)
	ordem := map[string]int{}
	for i, v := range nucleo.EstadosReproducao {
		ordem[v] = i
	}
	sort.SliceStable(res, func(a, b int) bool {
		if ordem[res[a].Estado] != ordem[res[b].Estado] {
			return ordem[res[a].Estado] < ordem[res[b].Estado]
		}
		return res[a].Parte < res[b].Parte
	})
	for _, r := range res {
		out.PorEstado[r.Estado]++
		if r.ProntoParaHumano {
			out.ProntosParaHumano++
		}
	}
	out.Candidatas = len(res)
	out.Itens = res
	_ = GravarJSON(filepath.Join(c.Dir, arquivoReproducao), out)
	return out
}

// Aplicar devolve a etapa 9 aos itens do estado.
func (r *Etapa9) Aplicar(e *caca.Estado) {
	por := map[string]ItemEtapa9{}
	for _, x := range r.Itens {
		por[x.Nonce] = x
	}
	for _, it := range e.Itens {
		if x, ok := por[it.Nonce]; ok && it.Nonce != "" {
			it.Reproducao = &caca.ItemEtapa9{Estado: x.Estado, PorQue: x.PorQue, ProntoParaHumano: x.ProntoParaHumano, Resumo: x.Resumo}
		}
	}
	e.Reproducao = r
}

// TextoDoRoteiro: o ROTEIRO.md — escrito para quem vai reproduzir, não para o painel.
func TextoDoRoteiro(r ItemEtapa9, ext string) string {
	titulo := r.Onde
	if titulo == "" {
		titulo = r.Classe
	}
	L := []string{"# Reprodução — " + titulo, ""}
	if r.Resumo != "" {
		L = append(L, r.Resumo, "")
	}
	nc := "—"
	if r.Conferencia != nil {
		nc = r.Conferencia.Nonce
	}
	L = append(L, fmt.Sprintf("* **conferido por execução:** `%s` — %s", r.Estado, r.PorQue),
		fmt.Sprintf("* **nonce da conferência:** `%s`", nc),
		fmt.Sprintf("* **veredito da etapa 8:** `%s`", r.VereditoEtapa8), "")
	if len(r.Preparo) > 0 {
		L = append(L, "## Preparo", "", "```sh")
		L = append(L, r.Preparo...)
		L = append(L, "```", "")
	}
	L = append(L, "## Passos", "")
	for _, p := range r.Passos {
		L = append(L, fmt.Sprintf("**%v. %s**", p.N, p.Acao))
		if cmd := textoDe(p.Comando); cmd != "" {
			L = append(L, "", "```sh", cmd, "```")
		}
		if p.Esperado != "" {
			L = append(L, "→ esperado: "+p.Esperado)
		}
		L = append(L, "")
	}
	if r.Observar != "" {
		L = append(L, "## Como saber que não foi acaso", "", r.Observar, "")
	}
	if r.Conferencia != nil && r.Conferencia.Saida != "" {
		L = append(L, "## Saída da conferência (esta execução, nonce novo)", "", "```", nucleo.Fim(r.Conferencia.Saida, 2000), "```", "")
	}
	if len(r.Limpar) > 0 {
		L = append(L, "## Limpar", "", "```sh")
		L = append(L, r.Limpar...)
		L = append(L, "```", "")
	}
	L = append(L, "---", "", fmt.Sprintf("`poc%s` (o script independente) está ao lado deste arquivo. Rodar o roteiro não é o mesmo que reportar: a divulgação é ato humano.", ext))
	return strings.Join(L, "\n")
}
