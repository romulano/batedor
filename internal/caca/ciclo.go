package caca

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"batedor/internal/acoplador"
	"batedor/internal/corpus"
	"batedor/internal/lab"
	"batedor/internal/llm"
	"batedor/internal/mapa"
	"batedor/internal/nucleo"
)

// Executor roda um PoC no lab (o lab real ou, nos testes, um dublê).
type Executor interface {
	RodarPoC(ctx context.Context, p *lab.Pronto, ped lab.PedidoPoC) (*lab.ResultadoPoC, error)
}

// Contexto de uma versão: o que todo ciclo dela usa.
type Contexto struct {
	Man              *acoplador.Manifesto
	Papeis           *Papeis
	Lab              Executor
	Pronto           *lab.Pronto
	Tag, Versao      string
	Corpus           *corpus.Corpus
	Vocabulario      string
	Mapa             *mapa.Mapa
	ArquivosPorParte map[string][]string // ordem do esqueleto
	Memoria          *Memoria            // só quando a rodada USA a memória
	SobMedida        bool
	MaxConsertos     int
	Paralelas        int
	DirExec          string // pasta da rodada (os PoCs vão em pocs/)
	Rotulo           string // prefixo do rótulo Docker das execuções
	Fase             func(string)
	Atual            func(*HipoteseAtual)
	Reencontro       bool // esconde as CVEs do corpus que afetam Tag
	Passada          int  // passadas completas pela versão nesta rodada (0 = a primeira)
}

// escondida: no modo reencontro, a CVE afeta a tag caçada e some do repertório.
func (c *Contexto) escondida(i corpus.Item) bool {
	return c.Reencontro && i.VersoesAfetadas != "" && mapa.Afetada(c.Tag, i.VersoesAfetadas)
}

// Escondidas lista as CVEs que o modo reencontro tirou do repertório.
func (c *Contexto) Escondidas() []string {
	out := []string{}
	if c.Corpus == nil {
		return out
	}
	for _, i := range c.Corpus.Itens {
		if c.escondida(i) {
			out = append(out, i.CVE)
		}
	}
	return out
}

func (c *Contexto) fase(f string, a ...any) {
	if c.Fase != nil {
		c.Fase(fmt.Sprintf(f, a...))
	}
}

// HipoteseAtual: o que o painel mostra enquanto o lab trabalha (pedido do dono, 24/11/2026:
// "mostrar qual hipótese ela está testando e por quê" — o porquê é do revisor).
type HipoteseAtual struct {
	Parte        string `json:"parte"`
	Onde         string `json:"onde"`
	Classe       string `json:"classe"`
	Mecanismo    string `json:"mecanismo"`
	Efeito       string `json:"efeito"`
	Entrada      string `json:"entrada"`
	PorQueTestar string `json:"por_que_testar"`
	Nonce        string `json:"nonce"`
	Desde        string `json:"desde"`
}

// Tentativa de execução de um PoC (a primeira e cada conserto).
type Tentativa struct {
	Tentativa      int    `json:"tentativa"`
	Nonce          string `json:"nonce"`
	Veredito       string `json:"veredito"`
	PorQue         string `json:"por_que"`
	CodigoDeSaida  int    `json:"codigo_de_saida"`
	Erro           string `json:"erro,omitempty"`
	LabSobMedida   string `json:"lab_sob_medida,omitempty"`
	Arquivo        string `json:"arquivo,omitempty"`
	ConsertoFalhou string `json:"conserto_falhou,omitempty"`
}

// ExecucaoItem: o que o lab fez na última tentativa.
type ExecucaoItem struct {
	nucleo.Execucao
	Saida string `json:"saida"`
}

// InfoPoC: o que o comprovador disse que o experimento mede.
type InfoPoC struct {
	OQueObservar     string `json:"o_que_observar"`
	ControlePositivo string `json:"controle_positivo"`
	ControleNegativo string `json:"controle_negativo,omitempty"`
	Arquivo          string `json:"arquivo,omitempty"`
}

// PedidoLab: o lab sob medida, do pedido ao que foi montado — e por quem.
type PedidoLab struct {
	Pedido           any                `json:"pedido"`
	Validacao        *lab.Normalizado   `json:"validacao,omitempty"`
	Juiz             *Juizo             `json:"juiz,omitempty"`
	JuizIndisponivel string             `json:"juiz_indisponivel,omitempty"`
	Aprovado         *lab.Spec          `json:"aprovado"`
	PorQue           string             `json:"por_que,omitempty"`
	Montagem         *lab.InfoSobMedida `json:"montagem,omitempty"`
	juizQuem         *Quem
}

// Item: uma hipótese e tudo que aconteceu com ela. É a linha do laudo, do banco e da memória.
type Item struct {
	N             int               `json:"n"`
	Parte         string            `json:"parte"`
	Tag           string            `json:"tag,omitempty"`
	Hipotese      Hipotese          `json:"hipotese"`
	Modelos       map[string]*Quem  `json:"modelos,omitempty"`
	Autoria       *llm.Alvo         `json:"autoria,omitempty"` // para a etapa 8/9 evitarem a mesma mão; nunca vai a prompt
	RetesteDe     string            `json:"reteste_de,omitempty"`
	Estado        string            `json:"estado"`
	Veredito      string            `json:"veredito,omitempty"`
	PorQue        string            `json:"por_que,omitempty"`
	Regra         string            `json:"regra,omitempty"`
	Pista         string            `json:"pista,omitempty"`
	Ancora        string            `json:"ancora,omitempty"`
	Como          string            `json:"como,omitempty"`
	Revisor       Revisao           `json:"revisor,omitempty"`
	Refutador     *nucleo.Refutacao `json:"refutador,omitempty"`
	Nonce         string            `json:"nonce,omitempty"`
	TentativasPoC []Tentativa       `json:"tentativas_poc,omitempty"`
	Execucao      *ExecucaoItem     `json:"execucao,omitempty"`
	PoC           *InfoPoC          `json:"poc,omitempty"`
	LabSobMedida  *PedidoLab        `json:"lab_sob_medida,omitempty"`
	Consertos     int               `json:"consertos,omitempty"`
	Comprovacao   *ItemEtapa8       `json:"comprovacao,omitempty"` // etapa 8 (fora do relógio)
	Reproducao    *ItemEtapa9       `json:"reproducao,omitempty"`  // etapa 9
	revAnterior   Revisao
}

// ItemEtapa8: o rótulo da etapa 8 no item (o detalhe dos portões fica em comprovacao.json).
type ItemEtapa8 struct {
	Veredito           string   `json:"veredito"`
	PorQue             string   `json:"por_que,omitempty"`
	DecididoEm         string   `json:"decidido_em,omitempty"`
	Incompleto         []string `json:"incompleto,omitempty"`
	Ressalvas          []string `json:"ressalvas,omitempty"`
	SeveridadeEstimada string   `json:"severidade_estimada,omitempty"`
}

// ItemEtapa9: o roteiro de reprodução no item (o roteiro inteiro fica em reproducao.json).
type ItemEtapa9 struct {
	Estado           string `json:"estado"`
	PorQue           string `json:"por_que,omitempty"`
	ProntoParaHumano bool   `json:"pronto_para_humano"`
	Resumo           string `json:"resumo,omitempty"`
}

// ResultadoCiclo: o que um ciclo devolveu. Um ciclo NUNCA levanta erro para cima: falha de
// chamada vira `indisponivel` e o ciclo termina (numa rodada de horas, uma chamada caída não
// derruba a rodada).
type ResultadoCiclo struct {
	Parte          string       `json:"parte"`
	Tag            string       `json:"tag"`
	Arquivos       []string     `json:"arquivos"`
	Caracteres     int          `json:"caracteres"`
	RestamArquivos *int         `json:"restam_arquivos"`
	Itens          []*Item      `json:"hipoteses"`
	Estado         string       `json:"estado"` // ok | parte_esgotada | indisponivel
	PorQue         string       `json:"por_que,omitempty"`
	ModeloHipotese *Quem        `json:"modelo_hipotese,omitempty"`
	Cadeia         *mapa.Cadeia `json:"cadeia,omitempty"`
	Pendentes      int          `json:"pendentes,omitempty"`
	Segundos       float64      `json:"segundos"`
}

type leitura struct {
	arquivos   []string
	codigo     string
	caracteres int
	restantes  int
}

func (c *Contexto) orcamento() int {
	if c.Man.Mapa.OrcamentoCodigo > 0 {
		return c.Man.Mapa.OrcamentoCodigo
	}
	return 38000
}

func (c *Contexto) lerArquivo(rel string) (string, bool) {
	if !acoplador.CaminhoRelativoSeguro(rel) {
		return "", false
	}
	b, err := os.ReadFile(filepath.Join(c.Pronto.App(), filepath.FromSlash(rel)))
	if err != nil {
		return "", false
	}
	return strings.ToValidUTF8(string(b), "\uFFFD"), true
}

// lerCodigo junta arquivos da parte até encher o orçamento, pulando o que ciclos anteriores já
// viram. Ordem: a nota do mapa; o tamanho desempata (sem mapa, o maior primeiro).
func (c *Contexto) lerCodigo(parte mapa.Parte, pular map[string]bool) leitura {
	arqs := append([]string(nil), c.ArquivosPorParte[parte.Parte]...)
	tam := map[string]int64{}
	for _, r := range arqs {
		if fi, err := os.Stat(filepath.Join(c.Pronto.App(), filepath.FromSlash(r))); err == nil {
			tam[r] = fi.Size()
		}
	}
	sort.SliceStable(arqs, func(i, j int) bool { return tam[arqs[i]] > tam[arqs[j]] })
	if c.Mapa != nil {
		nota := c.Mapa.Notas()
		sort.SliceStable(arqs, func(i, j int) bool { return nota[arqs[i]] > nota[arqs[j]] })
	}
	orc := c.orcamento()
	var l leitura
	var partes []string
	for _, rel := range arqs {
		if pular[rel] {
			continue
		}
		corpo, ok := c.lerArquivo(rel)
		if !ok {
			continue
		}
		n := utf8.RuneCountInString(corpo)
		if l.caracteres+n > orc && len(l.arquivos) > 0 {
			break
		}
		l.arquivos = append(l.arquivos, rel)
		partes = append(partes, "// ===== "+rel+"\n"+corpo)
		l.caracteres += n
	}
	l.codigo = strings.Join(partes, "\n\n")
	l.restantes = max(0, len(arqs)-len(pular)-len(l.arquivos))
	return l
}

// conhecidas: CVEs do corpus cujo componente contém a parte (repertório para NÃO repetir).
func (c *Contexto) conhecidas(parte string) string {
	var ls []string
	for _, i := range c.Corpus.Itens {
		if c.escondida(i) || !strings.Contains(strings.ToLower(i.Componente), strings.ToLower(parte)) {
			continue
		}
		arq := ""
		if i.Correcao != nil && len(i.Correcao.Correcoes) > 0 && i.Correcao.Correcoes[0].MaisProvavel.Arquivo != nil {
			arq = *i.Correcao.Correcoes[0].MaisProvavel.Arquivo
		}
		l := fmt.Sprintf("- %s: %s (classe: %s", i.CVE, i.Titulo, i.Classe)
		if arq != "" {
			l += "; remendo em " + arq
		}
		ls = append(ls, l+")")
	}
	if len(ls) == 0 {
		return "(nenhuma CVE conhecida neste componente no espelho)"
	}
	return strings.Join(ls, "\n")
}

func (c *Contexto) conhecidasDe(partes []string) string {
	visto := map[string]bool{}
	var ls []string
	for _, p := range partes {
		for _, l := range strings.Split(c.conhecidas(p), "\n") {
			if strings.HasPrefix(l, "- ") && !visto[l] {
				visto[l] = true
				ls = append(ls, l)
			}
		}
	}
	if len(ls) == 0 {
		return "(nenhuma CVE conhecida nestes componentes no espelho)"
	}
	return strings.Join(ls, "\n")
}

// linhasDoMapa: o trecho do mapa que vai ao papel `hipotese` — e só a ele.
func (c *Contexto) linhasDoMapa(arquivos []string) string {
	if c.Mapa == nil {
		return ""
	}
	var ls []string
	imp := map[string]bool{}
	for _, rel := range arquivos {
		a := c.Mapa.Arquivos[rel]
		if a == nil {
			continue
		}
		set := map[string]bool{}
		for _, x := range append(append([]string{}, a.Impactos...), a.Sinks...) {
			set[x] = true
			imp[x] = true
		}
		var pode []string
		for x := range set {
			pode = append(pode, x)
		}
		sort.Strings(pode)
		alc := a.Alcance
		if alc == "" {
			alc = "opt-in"
		}
		ent := strings.Join(a.Entrada, ", ")
		if ent == "" {
			ent = "—"
		}
		pd := strings.Join(pode, ", ")
		if pd == "" {
			pd = "—"
		}
		l := fmt.Sprintf("- %s · alcance: %s · entrada: %s · pode dar: %s", rel, alc, ent, pd)
		if a.Sensivel != nil && *a.Sensivel {
			l += " · SENSÍVEL"
		}
		ls = append(ls, l)
	}
	if len(ls) == 0 {
		return ""
	}
	var foco []string
	var is []string
	for i := range imp {
		if _, ok := c.Man.Mapa.Foco[i]; ok {
			is = append(is, i)
		}
	}
	peso := c.Man.Mapa.PesoImpacto
	sort.Slice(is, func(a, b int) bool {
		if peso[is[a]] != peso[is[b]] {
			return peso[is[a]] > peso[is[b]]
		}
		return is[a] < is[b]
	})
	for i, x := range is {
		if i >= 4 {
			break
		}
		foco = append(foco, "- "+x+": "+c.Man.Mapa.Foco[x])
	}
	out := "\nMAPA DESTE LOTE (rótulos para ORIENTAR — não limitam o que você pode achar; o alcance diz por onde o " +
		"código roda numa aplicação nova):\n" + strings.Join(ls, "\n")
	if len(foco) > 0 {
		out += "\n\nÂNGULOS QUE O MAPA SUGERE:\n" + strings.Join(foco, "\n")
	}
	return out + "\n"
}

// codigoDaCadeia: o corpo de cada método da cadeia, numerado, dividindo o orçamento entre os elos.
func (c *Contexto) codigoDaCadeia(cad mapa.Cadeia) string {
	porElo := max(2500, c.orcamento()/max(1, len(cad.Elos)))
	var ps []string
	for i, e := range cad.Elos {
		var t string
		linhas, err := mapa.LerLinhas(c.Pronto.App(), e.Arquivo)
		if err != nil {
			t = "(não li: " + err.Error() + ")"
		} else {
			t = mapa.CorpoDe(linhas, e.Linha, 160).Texto
		}
		if utf8.RuneCountInString(t) > porElo {
			t = string([]rune(t)[:porElo]) + "\n      | … (elo truncado no orçamento)"
		}
		ps = append(ps, fmt.Sprintf("// ===== elo %d: %s  (%s:%d)\n%s", i+1, e.FQN, e.Arquivo, e.Linha, t))
	}
	return strings.Join(ps, "\n\n")
}

func tentadoTxt(t []string, vazio string, passada int) string {
	if len(t) == 0 {
		return vazio
	}
	teto := 8
	if passada > 0 {
		teto = 24 // numa passada nova o modelo precisa ver mais do que já foi tentado
	}
	if len(t) > teto {
		t = t[len(t)-teto:]
	}
	return strings.Join(t, "\n")
}

func segundos(t0 time.Time) float64 { return float64(time.Since(t0).Milliseconds()/100) / 10 }

// CicloParte roda uma parte: lê o código, levanta hipóteses e avalia cada uma.
func (c *Contexto) CicloParte(ctx context.Context, n int, parte mapa.Parte, vistos map[string]bool, tentado []string) *ResultadoCiclo {
	t0 := time.Now()
	c.fase("ciclo %d · %s · lendo o código", n, parte.Parte)
	l := c.lerCodigo(parte, vistos)
	rest := l.restantes
	res := &ResultadoCiclo{Parte: parte.Parte, Tag: c.Tag, Arquivos: l.arquivos, Caracteres: l.caracteres, RestamArquivos: &rest, Estado: "ok"}
	if len(l.arquivos) == 0 {
		res.Estado = "parte_esgotada"
		return res
	}
	conh := c.conhecidas(parte.Parte)
	c.fase("ciclo %d · %s · agente A levantando hipóteses (%d arquivos, %d KB)", n, parte.Parte, len(l.arquivos), l.caracteres/1000)
	h, err := c.Papeis.Hipoteses(ctx, VarsHipotese{Versao: c.Versao, Tag: c.Tag, Parte: parte.Parte, Arquivos: parte.ArquivosFonte,
		Vocabulario: c.Vocabulario, Conhecidas: conh, Tentado: tentadoTxt(tentado, "(primeiro ciclo nesta parte)", c.Passada),
		Mapa: c.linhasDoMapa(l.arquivos), Codigo: l.codigo, Passada: c.Passada})
	if err != nil {
		res.Estado, res.PorQue = "indisponivel", "papel hipotese falhou: "+err.Error()
		res.Segundos = segundos(t0)
		return res
	}
	res.ModeloHipotese = quemDe(h.Resposta)
	c.avaliar(ctx, n, parte.Parte, h.Hipoteses, llm.Autoria(h.Resposta), l.codigo, conh, res)
	res.Segundos = segundos(t0)
	return res
}

// CicloCadeia: a mesma esteira, sobre uma CADEIA do grafo em vez de um componente.
func (c *Contexto) CicloCadeia(ctx context.Context, n int, cad mapa.Cadeia, tentado []string) *ResultadoCiclo {
	t0 := time.Now()
	chave := "cadeia:" + cad.ID
	codigo := c.codigoDaCadeia(cad)
	cc := cad
	res := &ResultadoCiclo{Parte: chave, Tag: c.Tag, Caracteres: utf8.RuneCountInString(codigo), Estado: "ok", Cadeia: &cc}
	conh := c.conhecidasDe(cad.Componentes)
	c.fase("ciclo %d · %s · agente A sobre a cadeia %s", n, chave, nucleo.Corte(cad.Resumo, 90))
	set := map[string]bool{}
	var arqs []string
	for _, e := range cad.Elos {
		if !set[e.Arquivo] {
			set[e.Arquivo] = true
			arqs = append(arqs, e.Arquivo)
		}
	}
	sort.Strings(arqs)
	h, err := c.Papeis.HipotesesCadeia(ctx, VarsCadeia{Versao: c.Versao, Tag: c.Tag, Conhecidas: conh,
		Tentado: tentadoTxt(tentado, "(primeira vez nesta cadeia)", 0), Mapa: c.linhasDoMapa(arqs), Codigo: codigo, Cadeia: cad})
	if err != nil {
		res.Estado, res.PorQue = "indisponivel", "papel hipotese (cadeia) falhou: "+err.Error()
		res.Segundos = segundos(t0)
		return res
	}
	res.ModeloHipotese = quemDe(h.Resposta)
	c.avaliar(ctx, n, chave, h.Hipoteses, llm.Autoria(h.Resposta), codigo, conh, res)
	res.Segundos = segundos(t0)
	return res
}

// CicloPendentes: hipóteses de rodada anterior que ficaram SEM MEDIR voltam direto à esteira
// (revisor pulado se já tinha aprovado). Não marca arquivo como lido.
func (c *Contexto) CicloPendentes(ctx context.Context, n int, parte string, pend []*MemoriaHip) *ResultadoCiclo {
	t0 := time.Now()
	var arqs []string
	set := map[string]bool{}
	for _, d := range pend {
		rel := arquivoDoOnde(d.Hipotese.Onde)
		if rel != "" && !set[rel] {
			set[rel] = true
			arqs = append(arqs, rel)
		}
	}
	var partes, lidos []string
	total := 0
	for _, rel := range arqs {
		corpo, ok := c.lerArquivo(rel)
		if !ok {
			continue
		}
		k := utf8.RuneCountInString(corpo)
		if total+k > c.orcamento() && len(lidos) > 0 {
			break
		}
		partes = append(partes, "// ===== "+rel+"\n"+corpo)
		lidos = append(lidos, rel)
		total += k
	}
	res := &ResultadoCiclo{Parte: parte, Tag: c.Tag, Caracteres: total, Estado: "ok", Pendentes: len(pend)}
	if len(lidos) == 0 {
		res.Estado = "indisponivel"
		res.PorQue = fmt.Sprintf("pendentes da memória: nenhum arquivo existe nesta tag (%v)", arqs[:min(3, len(arqs))])
		return res
	}
	var hs []Hipotese
	var autor *llm.Alvo
	ret := map[int]string{}
	rev := map[int]Revisao{}
	aut := map[int]*llm.Alvo{}
	for i, d := range pend {
		hs = append(hs, d.Hipotese)
		ret[i] = d.Execucao
		if ret[i] == "" {
			ret[i] = "?"
		}
		if d.Revisor != nil && d.Revisor.Segue() {
			rev[i] = d.Revisor
		}
		aut[i] = d.Autoria
		if autor == nil && d.Autoria != nil {
			autor = d.Autoria
		}
	}
	res.ModeloHipotese = &Quem{Origem: "memória (rodada anterior)"}
	if autor != nil {
		res.ModeloHipotese.Casa, res.ModeloHipotese.Modelo = autor.Casa, autor.Modelo
	}
	c.fase("ciclo %d · %s · %d hipótese(s) PENDENTE(S) da memória voltando ao lab", n, parte, len(hs))
	c.avaliarComo(ctx, n, parte, hs, autor, strings.Join(partes, "\n\n"), c.conhecidas(parte), res, ret, rev, aut)
	res.Segundos = segundos(t0)
	return res
}

// arquivoDoOnde: "src/X.php:42 (método)" → "src/X.php".
func arquivoDoOnde(onde string) string {
	s := strings.SplitN(onde, ":", 2)[0]
	return strings.TrimSpace(strings.SplitN(s, " ", 2)[0])
}

func (c *Contexto) avaliar(ctx context.Context, n int, rotulo string, hs []Hipotese, autor *llm.Alvo, codigo, conh string, res *ResultadoCiclo) {
	c.avaliarComo(ctx, n, rotulo, hs, autor, codigo, conh, res, nil, nil, nil)
}

type revisada struct {
	rev  Revisao
	resp *llm.Resposta
	err  error
}

// avaliarComo: revisor → comprovador ‖ refutador → lab (com conserto) → veredito por tabela.
//
// Regra 1.1 do dono (26/11/2026): quem faz a hipótese não é quem valida. A autoria vai como
// `evitar` para B, C e D; NUNCA entra no prompt.
func (c *Contexto) avaliarComo(ctx context.Context, n int, rotulo string, hs []Hipotese, autor *llm.Alvo, codigo, conh string,
	res *ResultadoCiclo, retestes map[int]string, revAnt map[int]Revisao, autores map[int]*llm.Alvo) {
	autorDe := func(i int) *llm.Alvo {
		if a := autores[i]; a != nil {
			return a
		}
		return autor
	}
	par := c.Paralelas
	if par <= 0 {
		par = 4
	}
	c.fase("ciclo %d · %s · agente B revisando %d hipótese(s), até %d em paralelo", n, rotulo, len(hs), par)
	revs := make([]revisada, len(hs))
	sem := make(chan struct{}, par)
	var wg sync.WaitGroup
	for i, h := range hs {
		if r, ok := revAnt[i]; ok {
			revs[i] = revisada{rev: r}
			continue
		}
		wg.Add(1)
		go func(i int, h Hipotese) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			r, resp, err := c.Papeis.Revisar(ctx, h, codigo, conh, autorDe(i))
			revs[i] = revisada{r, resp, err}
		}(i, h)
	}
	wg.Wait()

	type aprovada struct {
		h  Hipotese
		it *Item
	}
	var aprovadas []aprovada
	for i, h := range hs {
		it := &Item{Parte: rotulo, Tag: c.Tag, Hipotese: h, Modelos: map[string]*Quem{}, Autoria: autorDe(i), RetesteDe: retestes[i]}
		if res.ModeloHipotese != nil {
			it.Modelos["hipotese"] = res.ModeloHipotese
		}
		if ja := c.Memoria.JaDecidida(h); ja != nil {
			it.Estado, it.Veredito = nucleo.ItemJaDecidida, ja.Veredito
			it.PorQue = nucleo.Corte(fmt.Sprintf("decidida em %s (execução %s): %s", ja.Quando, ja.Execucao, ja.PorQue), 300)
			res.Itens = append(res.Itens, it)
			continue
		}
		rv := revs[i]
		if rv.err != nil {
			it.Estado, it.PorQue = nucleo.ItemIndisponivel, "revisor falhou: "+rv.err.Error()
			res.Itens = append(res.Itens, it)
			continue
		}
		it.Revisor = rv.rev
		if rv.resp != nil {
			it.Modelos["revisor"] = quemDe(rv.resp)
		} else {
			it.Modelos["revisor"] = &Quem{Reaproveitado: "revisor da rodada anterior"}
		}
		if !rv.rev.Segue() {
			it.Estado = nucleo.ItemCortadoNoRevisor
			res.Itens = append(res.Itens, it)
			continue
		}
		aprovadas = append(aprovadas, aprovada{h, it})
	}
	for _, a := range aprovadas {
		c.submeter(ctx, n, rotulo, a.h, a.it, codigo, conh)
		res.Itens = append(res.Itens, a.it)
	}
}

// submeter: comprovador ‖ refutador sobre a MESMA hipótese objetiva, lado a lado, sem ler o texto
// um do outro; depois o lab, e o conserto do PoC enquanto o experimento não mediu.
func (c *Contexto) submeter(ctx context.Context, n int, rotulo string, h Hipotese, it *Item, codigo, conh string) {
	autor := it.Autoria
	nonce := nucleo.NovoNonce()
	it.Nonce = nonce
	atual := &HipoteseAtual{Parte: rotulo, Onde: h.Onde, Classe: h.Classe, Mecanismo: h.Mecanismo, Efeito: h.Efeito,
		Entrada: h.Entrada, PorQueTestar: it.Revisor.PorQue(), Nonce: nonce, Desde: time.Now().Format("15:04:05")}
	if c.Atual != nil {
		c.Atual(atual)
	}
	c.fase("ciclo %d · %s · agentes C e D em paralelo (nonce %s)", n, rotulo, nonce[:8])
	var poc *PoC
	var errPoC error
	var ref nucleo.Refutacao
	var refResp *llm.Resposta
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		poc, errPoC = c.Papeis.Comprovar(ctx, h, codigo, nonce, autor, c.SobMedida, c.Tag)
	}()
	go func() {
		defer wg.Done()
		var err error
		ref, refResp, err = c.Papeis.Refutar(ctx, h, codigo, conh, autor)
		if err != nil {
			ref = nucleo.RefutadorIndisponivel(err.Error())
		}
	}()
	wg.Wait()
	refCopia := ref
	it.Refutador = &refCopia
	if refResp != nil {
		it.Modelos["refutador"] = quemDe(refResp)
	}
	if errPoC != nil {
		it.Estado, it.PorQue = nucleo.ItemIndisponivel, "comprovador falhou: "+errPoC.Error()
		return
	}
	it.Modelos["comprovador"] = quemDe(poc.Resposta)

	maxExec := 1 + max(0, c.MaxConsertos)
	var tents []Tentativa
	var ultimo *lab.ResultadoPoC
	var dec nucleo.Decisao
	for nt := 1; ; nt++ {
		r, saidaCompleta, labSM := c.rodarTentativa(ctx, n, rotulo, h, poc, nonce, it, nt)
		ultimo = r
		dec = nucleo.VereditoCiclo(r.Execucao, ref)
		t := Tentativa{Tentativa: nt, Nonce: nonce, Veredito: dec.Veredito, PorQue: nucleo.Corte(dec.PorQue, 300),
			CodigoDeSaida: r.CodigoDeSaida, Erro: nucleo.PrimeiraFalha(saidaCompleta, c.prefixosFalha()), Arquivo: r.Arquivo}
		if labSM != nil {
			t.LabSobMedida = labSM.PorQue
		}
		tents = append(tents, t)
		if !nucleo.PedeConserto(dec.Veredito, nt, c.MaxConsertos) || !c.Papeis.P.Grupos["conserto"] || nt >= maxExec {
			break
		}
		novo := nucleo.NovoNonce()
		c.fase("ciclo %d · %s · tentativa %d não mediu (%s); comprovador consertando o PoC (%d/%d)", n, rotulo, nt,
			nucleo.Corte(dec.PorQue, 90), nt+1, maxExec)
		p2, err := c.Papeis.Consertar(ctx, h, VarsConserto{Nonce: novo, PoCAnterior: poc.Codigo, Saida: saidaCompleta,
			Motivo: dec.PorQue, LabInfo: labInfo(labSM), Codigo: codigo, Tag: c.Tag, N: nt, SobMedida: c.SobMedida}, autor)
		if err != nil {
			tents[len(tents)-1].ConsertoFalhou = nucleo.Corte(err.Error(), 200)
			break
		}
		poc, nonce = p2, novo
		it.Nonce = nonce
		it.Modelos["comprovador"] = quemDe(poc.Resposta)
		atual.Nonce = nonce
		if c.Atual != nil {
			c.Atual(atual)
		}
	}
	it.TentativasPoC = tents
	it.Execucao = &ExecucaoItem{Execucao: ultimo.Execucao, Saida: nucleo.Fim(ultimo.Saida, 1200)}
	it.PoC = &InfoPoC{OQueObservar: poc.OQueObservar, ControlePositivo: poc.ControlePositivo, ControleNegativo: poc.ControleNegativo, Arquivo: ultimo.Arquivo}
	it.Veredito, it.PorQue, it.Regra, it.Pista, it.Ancora, it.Como = dec.Veredito, dec.PorQue, dec.Regra, dec.Pista, dec.Ancora, dec.Como
	if len(tents) > 1 {
		it.Consertos = len(tents) - 1
	}
	it.Estado = nucleo.ItemAvaliado
}

func (c *Contexto) prefixosFalha() []string {
	if l := c.Man.Lab; l != nil && len(l.FalhasPoC) > 0 {
		return l.FalhasPoC
	}
	return []string{nucleo.MarcaErroHarness}
}

func labInfo(p *PedidoLab) string {
	if p == nil {
		return ""
	}
	b, _ := json.Marshal(p.Pedido)
	ps := []string{"pedido: " + nucleo.Corte(string(b), 600), "resultado: " + p.PorQue}
	if p.Juiz != nil && p.Juiz.PorQue != "" {
		ps = append(ps, "juiz: "+p.Juiz.PorQue)
	}
	if p.Validacao != nil && len(p.Validacao.Recusado) > 0 {
		r, _ := json.Marshal(p.Validacao.Recusado)
		ps = append(ps, "recusado pelo código: "+nucleo.Corte(string(r), 500))
	}
	if p.Montagem != nil {
		m, _ := json.Marshal(p.Montagem)
		ps = append(ps, "montagem: "+nucleo.Corte(string(m), 500))
	}
	return strings.Join(ps, " · ")
}

// pedidoDeLab: o código filtra, OUTRO modelo julga, e só então há especificação aprovada.
// Juiz que falha ou recusa = lab padrão, e fica escrito por quê.
func (c *Contexto) pedidoDeLab(ctx context.Context, h Hipotese, poc *PoC) *PedidoLab {
	out := &PedidoLab{Pedido: poc.Lab}
	norm := lab.Normalizar(poc.Lab, c.Man, c.Pronto.Instalados(), poc.Servidor != "")
	out.Validacao = &norm
	if norm.Aceito == nil || norm.Aceito.Vazia() {
		out.PorQue = "nada do pedido passou na validação do código"
		return out
	}
	quemPediu := llm.Autoria(poc.Resposta)
	j, r, err := c.Papeis.JulgarLab(ctx, h, norm.Aceito, poc.PorQueLab, poc.Codigo, poc.Servidor, quemPediu)
	if err != nil {
		out.JuizIndisponivel = nucleo.Corte(err.Error(), 200)
		out.PorQue = "o juiz do lab não respondeu: o PoC roda no lab padrão"
		return out
	}
	out.juizQuem = quemDe(r)
	out.Juiz = j
	if !j.Aprova {
		out.PorQue = "o juiz do lab recusou: o PoC roda no lab padrão"
		return out
	}
	out.Aprovado = lab.Cortar(norm.Aceito, j.Cortar)
	if out.Aprovado != nil {
		out.PorQue = "aprovado pelo juiz"
	} else {
		out.PorQue = "o juiz cortou todos os itens: o PoC roda no lab padrão"
	}
	return out
}

// rodarTentativa: pedido de lab sob medida (código + juiz) → lab → marcadores. Devolve o
// resultado, a saída COMPLETA (os marcadores são lidos dela) e o pedido de lab.
func (c *Contexto) rodarTentativa(ctx context.Context, n int, rotulo string, h Hipotese, poc *PoC, nonce string, it *Item, nt int) (*lab.ResultadoPoC, string, *PedidoLab) {
	dir := filepath.Join(c.DirExec, "pocs", strings.ReplaceAll(rotulo, ":", "-")+"-"+nonce)
	var sm *PedidoLab
	if poc.Lab != nil && c.SobMedida && c.Papeis.P.Grupos["sob_medida"] {
		c.fase("ciclo %d · %s · o PoC pediu LAB SOB MEDIDA: código e juiz_lab conferem o pedido", n, rotulo)
		sm = c.pedidoDeLab(ctx, h, poc)
		it.LabSobMedida = sm
		if sm.juizQuem != nil {
			it.Modelos["juiz_lab"] = sm.juizQuem
		}
	}
	var spec *lab.Spec
	if sm != nil {
		spec = sm.Aprovado
	}
	suf := ""
	if nt > 1 {
		suf = fmt.Sprintf(" (tentativa %d)", nt)
	}
	servidor := ""
	if spec != nil {
		c.fase("ciclo %d · %s · montando o lab sob medida (%s) numa rede interna, sem saída%s", n, rotulo, spec.Resumo(), suf)
		if spec.HTTP != nil {
			servidor = poc.Servidor
		}
	} else {
		c.fase("ciclo %d · %s · rodando o PoC no lab, sem rede%s", n, rotulo, suf)
	}
	r, err := c.Lab.RodarPoC(ctx, c.Pronto, lab.PedidoPoC{Dir: dir, Codigo: poc.Codigo, Nonce: nonce, Spec: spec,
		Servidor: servidor, Rodada: c.Rotulo + "-" + nonce[:12]})
	if err != nil {
		r = &lab.ResultadoPoC{Execucao: nucleo.Execucao{Estado: nucleo.ExecSemLab, PorQue: "o lab não rodou o PoC: " + err.Error()}}
	}
	if spec != nil && sm != nil {
		sm.Montagem = r.SobMedida
	}
	completa := r.Saida
	if b, err := os.ReadFile(filepath.Join(dir, "saida.txt")); err == nil {
		completa = string(b)
	}
	return r, completa, sm
}
