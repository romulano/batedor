// Package corpus é a etapa 0: o que o alvo já teve de CVE (espelho de advisories) e, com o clone,
// o diff que corrigiu cada uma. Zero LLM. Porte de `persistente.corpus`, com tudo o que era do
// Laravel (pacotes, componentes, classes, prefixos) vindo do manifesto do acoplador.
package corpus

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"

	"batedor/internal/acoplador"
	"batedor/internal/fonte"
)

// Advisory no formato do espelho (o da API de advisories do Packagist).
type Advisory struct {
	AdvisoryID       string  `json:"advisoryId"`
	PackageName      string  `json:"packageName"`
	RemoteID         string  `json:"remoteId"`
	Title            string  `json:"title"`
	Link             string  `json:"link"`
	CVE              string  `json:"cve"`
	AffectedVersions string  `json:"affectedVersions"`
	Source           string  `json:"source"`
	ReportedAt       string  `json:"reportedAt"`
	Severity         *string `json:"severity"`
}

// Espelho preserva a ordem dos pacotes do arquivo (o antigo iterava o dict nessa ordem).
type Espelho struct {
	Pacotes []string
	Por     map[string][]Advisory
}

func LerEspelho(b []byte) (*Espelho, error) {
	var topo map[string]json.RawMessage
	if err := json.Unmarshal(b, &topo); err != nil {
		return nil, fmt.Errorf("espelho ilegível: %w", err)
	}
	bruto := b
	if a, ok := topo["advisories"]; ok {
		bruto = a
	}
	dec := json.NewDecoder(strings.NewReader(string(bruto)))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, fmt.Errorf("espelho: esperava um objeto de pacotes")
	}
	e := &Espelho{Por: map[string][]Advisory{}}
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, err
		}
		nome, _ := t.(string)
		var lista []Advisory
		if err := dec.Decode(&lista); err != nil {
			return nil, fmt.Errorf("espelho, pacote %s: %w", nome, err)
		}
		if _, ok := e.Por[nome]; !ok {
			e.Pacotes = append(e.Pacotes, nome)
		}
		e.Por[nome] = lista
	}
	return e, nil
}

type MaisProvavel struct {
	Arquivo          *string  `json:"arquivo"`
	PalavrasEmComum  int      `json:"palavras_em_comum"`
	Commit           *string  `json:"commit"`
	Confianca        string   `json:"confianca"`
	Ressalva         *string  `json:"ressalva"`
	ArquivosDoCommit []string `json:"arquivos_do_commit,omitempty"`
	Sha              string   `json:"sha,omitempty"`
	soConfianca      bool
}

func (m MaisProvavel) MarshalJSON() ([]byte, error) {
	if m.soConfianca {
		return json.Marshal(map[string]string{"confianca": m.Confianca})
	}
	type semMetodo MaisProvavel
	return json.Marshal(semMetodo(m))
}

type Correcao struct {
	Tag                string       `json:"tag"`
	TagAnterior        string       `json:"tag_anterior"`
	MaisProvavel       MaisProvavel `json:"mais_provavel"`
	ComponentesTocados []string     `json:"componentes_tocados"`
	ArquivosDeFonte    []string     `json:"arquivos_de_fonte"`
	ArquivosDeTeste    []string     `json:"arquivos_de_teste"`
	Assuntos           []string     `json:"assuntos"`
	QuantosCommits     int          `json:"quantos_commits"`
}

type CorrecaoItem struct {
	Estado        string     `json:"estado"`
	VersoesAlvo   []string   `json:"versoes_alvo"`
	Correcoes     []Correcao `json:"correcoes"`
	OQueSignifica string     `json:"o_que_significa,omitempty"`
}

type Item struct {
	Pacote           string        `json:"pacote"`
	CVE              string        `json:"cve"`
	Titulo           string        `json:"titulo"`
	Componente       string        `json:"componente"`
	Classe           string        `json:"classe"`
	VersoesAfetadas  string        `json:"versoes_afetadas"`
	Severidade       *string       `json:"severidade"`
	Quando           string        `json:"quando"`
	Link             string        `json:"link"`
	Correcao         *CorrecaoItem `json:"correcao,omitempty"`
	ComponenteVeioDe string        `json:"componente_veio_de,omitempty"`
}

type Corpus struct {
	Etapa                     string         `json:"etapa"`
	FonteEspelho              string         `json:"fonte_espelho"`
	CloneLido                 string         `json:"clone_lido"`
	Total                     int            `json:"total"`
	ComCommitDeCorrecao       int            `json:"com_commit_de_correcao"`
	ReincidenciaPorComponente map[string]int `json:"reincidencia_por_componente"`
	VocabularioDeClasse       map[string]int `json:"vocabulario_de_classe"`
	Itens                     []Item         `json:"itens"`
	OQueIstoNaoDiz            string         `json:"o_que_isto_NAO_diz"`
}

type regras struct {
	m         *acoplador.Manifesto
	pacoteRx  *regexp.Regexp
	caminhoRx *regexp.Regexp
	classes   []*regexp.Regexp
	porTitulo []*regexp.Regexp
	parar     map[string]bool
}

func compilar(m *acoplador.Manifesto) (*regras, error) {
	c := m.Corpus
	r := &regras{m: m, parar: map[string]bool{}}
	var err error
	if c.PacoteComponente != "" {
		if r.pacoteRx, err = regexp.Compile(c.PacoteComponente); err != nil {
			return nil, err
		}
	}
	if c.CaminhoComponente != "" {
		if r.caminhoRx, err = regexp.Compile(c.CaminhoComponente); err != nil {
			return nil, err
		}
	}
	for _, x := range c.Classes {
		re, err := regexp.Compile(x.Regex)
		if err != nil {
			return nil, err
		}
		r.classes = append(r.classes, re)
	}
	for _, nome := range c.ComponentesPorTitulo {
		r.porTitulo = append(r.porTitulo, regexp.MustCompile(`(?i)\b`+regexp.QuoteMeta(nome)+`\b`))
	}
	for _, p := range c.PalavrasIgnoradas {
		r.parar[p] = true
	}
	return r, nil
}

func (r *regras) dele(pacote string) bool {
	if pacote == r.m.Repositorio.Nome {
		return true
	}
	for _, p := range r.m.Repositorio.Pacotes {
		if ok, _ := path.Match(p, pacote); ok {
			return true
		}
	}
	return false
}

func (r *regras) classe(titulo string) string {
	t := strings.ToLower(titulo)
	for i, re := range r.classes {
		if re.MatchString(t) {
			return r.m.Corpus.Classes[i].Nome
		}
	}
	return "não classificada"
}

func capitalizar(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + strings.ToLower(s[1:])
}

func (r *regras) componente(pacote, titulo string) string {
	if r.pacoteRx != nil {
		if m := r.pacoteRx.FindStringSubmatch(pacote); m != nil {
			return capitalizar(m[r.pacoteRx.SubexpIndex("c")])
		}
	}
	for i, re := range r.porTitulo {
		if re.MatchString(titulo) {
			return r.m.Corpus.ComponentesPorTitulo[i]
		}
	}
	return "indeterminado"
}

func (r *regras) compDoCaminho(a string) (string, bool) {
	if r.caminhoRx == nil {
		return "", false
	}
	m := r.caminhoRx.FindStringSubmatch(a)
	if m == nil {
		return "", false
	}
	return m[r.caminhoRx.SubexpIndex("c")], true
}

var (
	rxCamel   = regexp.MustCompile(`([a-z])([A-Z])`)
	rxPalavra = regexp.MustCompile(`[a-zA-Z]{3,}`)
	rxLimite  = regexp.MustCompile(`<\s*(\d+\.\d+\.\d+)`)
)

func (r *regras) fichas(texto string) map[string]bool {
	bruto := rxCamel.ReplaceAllString(texto, "${1} ${2}")
	out := map[string]bool{}
	for _, p := range rxPalavra.FindAllString(strings.ToLower(bruto), -1) {
		if !r.parar[p] {
			out[p] = true
		}
	}
	return out
}

type nota struct {
	n int
	s string
}

func (r *regras) maisProvavel(titulo string, arquivos, assuntos []string) MaisProvavel {
	alvo := r.fichas(titulo)
	if len(alvo) == 0 {
		return MaisProvavel{Confianca: "nenhuma", soConfianca: true}
	}
	pontuar := func(itens []string) []nota {
		var ns []nota
		for _, i := range itens {
			c := 0
			for p := range r.fichas(i) {
				if alvo[p] {
					c++
				}
			}
			ns = append(ns, nota{c, i})
		}
		// sort(reverse=True) de tuplas: pontos e, no empate, a string, ambos decrescentes
		sort.SliceStable(ns, func(i, j int) bool {
			if ns[i].n != ns[j].n {
				return ns[i].n > ns[j].n
			}
			return ns[i].s > ns[j].s
		})
		return ns
	}
	na, ns := pontuar(arquivos), pontuar(assuntos)
	var mp MaisProvavel
	temArq := len(na) > 0 && na[0].n > 0
	if temArq {
		mp.Arquivo, mp.PalavrasEmComum = &na[0].s, na[0].n
	}
	if len(ns) > 0 && ns[0].n > 0 {
		mp.Commit = &ns[0].s
	}
	empate := len(na) > 1 && na[0].n == na[1].n && na[0].n > 0
	switch {
	case temArq && na[0].n >= 2 && !empate:
		mp.Confianca = "alta"
	case temArq:
		mp.Confianca = "media"
	default:
		mp.Confianca = "nenhuma"
	}
	if empate {
		s := "mais de um arquivo com a mesma pontuação: a release corrigiu mais de uma coisa e o espelho não diz qual é qual"
		mp.Ressalva = &s
	}
	return mp
}

func versoesQueCorrigiram(afetadas string) []string {
	set := map[string]bool{}
	for _, m := range rxLimite.FindAllStringSubmatch(afetadas, -1) {
		set[m[1]] = true
	}
	var out []string
	for v := range set {
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}

func (r *regras) correcao(ctx context.Context, repo *fonte.Repo, a Advisory) *CorrecaoItem {
	c := r.m.Corpus
	pref := c.PrefixoDaTag()
	saida := &CorrecaoItem{Estado: "nao_encontrado", VersoesAlvo: nn(versoesQueCorrigiram(a.AffectedVersions)), Correcoes: []Correcao{}}
	for _, v := range saida.VersoesAlvo {
		tag := pref + v
		if !repo.Existe(ctx, tag) {
			continue
		}
		anterior, err := repo.TagAnterior(ctx, tag)
		if err != nil || anterior == "" {
			continue
		}
		arquivos, _ := repo.ArquivosDoDiff(ctx, anterior, tag)
		var fonteArqs, testes []string
		comps := map[string]bool{}
		for _, f := range arquivos {
			if strings.HasPrefix(f, c.PrefixoFonte) {
				fonteArqs = append(fonteArqs, f)
				if k, ok := r.compDoCaminho(f); ok {
					comps[k] = true
				}
			}
			if c.PrefixoTestes != "" && strings.HasPrefix(f, c.PrefixoTestes) {
				testes = append(testes, f)
			}
		}
		todos, _ := repo.Commits(ctx, anterior, tag)
		var commits []fonte.Commit
		for _, cm := range todos {
			ignora := false
			for _, p := range c.IgnorarCommits {
				if strings.HasPrefix(strings.ToLower(cm.Assunto), strings.ToLower(p)) {
					ignora = true
				}
			}
			if !ignora {
				commits = append(commits, cm)
			}
		}
		var assuntos []string
		for _, cm := range commits {
			assuntos = append(assuntos, cm.Assunto)
		}
		mp := r.maisProvavel(a.Title, fonteArqs, assuntos)
		if (mp.Confianca == "nenhuma" || mp.Confianca == "media") && mp.Commit != nil {
			for _, cm := range commits {
				if cm.Assunto != *mp.Commit {
					continue
				}
				arqs, _ := repo.ArquivosDoCommit(ctx, cm.Sha)
				var doCommit []string
				for _, f := range arqs {
					if strings.HasPrefix(f, c.PrefixoFonte) {
						doCommit = append(doCommit, f)
					}
				}
				if len(doCommit) > 0 {
					mp.Arquivo = &doCommit[0]
					mp.ArquivosDoCommit = corte(doCommit, 6)
					mp.Sha = cm.Sha
					mp.Confianca = "media (pelo commit, não pelo caminho)"
					mp.Ressalva = nil
				}
				break
			}
		}
		saida.Correcoes = append(saida.Correcoes, Correcao{Tag: tag, TagAnterior: anterior, MaisProvavel: mp,
			ComponentesTocados: ordenados(comps), ArquivosDeFonte: nn(corte(fonteArqs, 12)), ArquivosDeTeste: nn(corte(testes, 8)),
			Assuntos: nn(corte(assuntos, 8)), QuantosCommits: len(assuntos)})
		saida.Estado = "achado"
	}
	if saida.Estado != "achado" {
		saida.OQueSignifica = "a tag da correção não está neste clone; não quer dizer que a correção não exista"
	}
	return saida
}

func corte(s []string, n int) []string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func nn(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func ordenados(m map[string]bool) []string {
	out := []string{}
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Construir monta o corpus. repo == nil = sem clone (sem correções).
func Construir(ctx context.Context, m *acoplador.Manifesto, esp *Espelho, nomeEspelho string, repo *fonte.Repo) (*Corpus, error) {
	r, err := compilar(m)
	if err != nil {
		return nil, err
	}
	var itens []Item
	for _, pacote := range esp.Pacotes {
		if !r.dele(pacote) {
			continue
		}
		for _, a := range esp.Por[pacote] {
			cve := a.CVE
			if cve == "" {
				cve = a.AdvisoryID
			}
			it := Item{Pacote: pacote, CVE: cve, Titulo: a.Title, Componente: r.componente(pacote, a.Title),
				Classe: r.classe(a.Title), VersoesAfetadas: a.AffectedVersions, Severidade: a.Severity, Quando: a.ReportedAt, Link: a.Link}
			if repo != nil {
				it.Correcao = r.correcao(ctx, repo, a)
				comps := map[string]bool{}
				for _, c := range it.Correcao.Correcoes {
					if c.MaisProvavel.Arquivo != nil && (strings.HasPrefix(c.MaisProvavel.Confianca, "alta") || strings.HasPrefix(c.MaisProvavel.Confianca, "media")) {
						if k, ok := r.compDoCaminho(*c.MaisProvavel.Arquivo); ok {
							comps[k] = true
						}
					}
				}
				if lista := ordenados(comps); len(lista) > 0 {
					it.Componente = strings.Join(corte(lista, 2), "/")
					it.ComponenteVeioDe = "arquivo mais provável do diff"
				} else {
					tocados := map[string]bool{}
					for _, c := range it.Correcao.Correcoes {
						for _, t := range c.ComponentesTocados {
							tocados[t] = true
						}
					}
					if len(tocados) > 0 {
						it.Componente = fmt.Sprintf("indeterminado (release tocou %d)", len(tocados))
						it.ComponenteVeioDe = "release inteira, sem separar"
					}
				}
			}
			itens = append(itens, it)
		}
	}
	sort.SliceStable(itens, func(i, j int) bool { return itens[i].Quando > itens[j].Quando })
	c := &Corpus{Etapa: "0 — corpus de CVEs conhecidas", FonteEspelho: nomeEspelho, Total: len(itens), Itens: itens,
		ReincidenciaPorComponente: map[string]int{}, VocabularioDeClasse: map[string]int{},
		OQueIstoNaoDiz: "o espelho tem data de coleta e não é a lista oficial de CVEs do alvo; componente sem advisory aqui significa 'não consta neste espelho', nunca 'nunca teve falha'"}
	if repo != nil {
		c.CloneLido = repo.Dir
	}
	for _, it := range itens {
		c.ReincidenciaPorComponente[it.Componente]++
		c.VocabularioDeClasse[it.Classe]++
		if it.Correcao != nil && it.Correcao.Estado == "achado" {
			c.ComCommitDeCorrecao++
		}
	}
	return c, nil
}

// Reincidencia por componente: cada chave "A/B" soma em A e em B; "indeterminado…" não conta.
func Reincidencia(porComponente map[string]int) map[string]int {
	out := map[string]int{}
	for comp, n := range porComponente {
		for _, c := range strings.Split(comp, "/") {
			c = strings.TrimSpace(c)
			if c != "" && !strings.HasPrefix(c, "indeterminado") {
				out[c] += n
			}
		}
	}
	return out
}

// ItensRetro converte o corpus (+ extras do manifesto) no formato do teste retroativo.
func (c *Corpus) ItensRetro(extras []acoplador.ExtraRetro) []ItemRetroBruto {
	var out []ItemRetroBruto
	for _, it := range c.Itens {
		x := ItemRetroBruto{CVE: it.CVE, Titulo: it.Titulo, VersoesAfetadas: it.VersoesAfetadas, Fonte: "corpus (espelho de advisories)"}
		if it.Correcao != nil {
			for _, co := range it.Correcao.Correcoes {
				a := ""
				if co.MaisProvavel.Arquivo != nil {
					a = *co.MaisProvavel.Arquivo
				}
				x.Arquivos = append(x.Arquivos, a)
			}
		}
		out = append(out, x)
	}
	for _, e := range extras {
		out = append(out, ItemRetroBruto{CVE: e.CVE, Titulo: e.Titulo, VersoesAfetadas: e.VersoesAfetadas, Arquivos: []string{e.Arquivo}, Fonte: e.Fonte})
	}
	return out
}

// ItemRetroBruto espelha mapa.ItemRetro sem importar o pacote mapa (evita ciclo).
type ItemRetroBruto struct {
	CVE, Titulo, VersoesAfetadas, Fonte string
	Arquivos                            []string
}

// TagsRetro: as tags anteriores a uma correção com arquivo mais provável, ordenadas por versão
// pelo chamador.
func (c *Corpus) TagsRetro() []string {
	set := map[string]bool{}
	var out []string
	for _, it := range c.Itens {
		if it.Correcao == nil {
			continue
		}
		for _, co := range it.Correcao.Correcoes {
			if co.TagAnterior != "" && co.MaisProvavel.Arquivo != nil && *co.MaisProvavel.Arquivo != "" && !set[co.TagAnterior] {
				set[co.TagAnterior] = true
				out = append(out, co.TagAnterior)
			}
		}
	}
	return out
}

// Ler decodifica um corpus gravado (inclusive o do antigo).
func Ler(b []byte) (*Corpus, error) {
	var c Corpus
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("corpus ilegível: %w", err)
	}
	return &c, nil
}
