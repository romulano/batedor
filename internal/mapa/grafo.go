package mapa

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"batedor/internal/acoplador"
)

type aresta struct {
	para  string
	linha int
	amb   bool
}

// Grafo de chamadas aproximado (porte de `persistente_grafo.Grafo`). Aresta por NOME só quando o
// tipo do objeto é desconhecido e no máximo `max_ambiguo` classes definem o método.
type Grafo struct {
	cfg       acoplador.Grafo
	mp        acoplador.Mapa
	raizParte string
	avulsas   []string
	mapa      *Mapa
	raiz      string // fonte da tag, para ler o corpo dos métodos ("" = não lê)
	sinksRx   []sinkRx
	genericos map[string]bool
	utils     map[string]bool
	entradaOk map[string]bool

	ordemMetodos []string
	metodo       map[string]Simbolo
	porNome      map[string][]string
	pai          map[string]string
	traits       map[string][]string
	arestas      map[string][]aresta
	sinks        map[string]map[string]bool
	corpos       map[string]string
	linhasArq    map[string][]string
}

type sinkRx struct {
	rx      *regexp.Regexp
	impacto string
}

func cortarUltimo(s, sep string) (string, string) {
	if i := strings.LastIndex(s, sep); i >= 0 {
		return s[:i], s[i+len(sep):]
	}
	return "", s
}

// NovoGrafo monta o grafo. Herança e traits vêm do esqueleto do mapa (o índice não os traz).
func NovoGrafo(idx *Indice, m *Mapa, man *acoplador.Manifesto, raiz string) (*Grafo, error) {
	g := &Grafo{cfg: man.Grafo, mp: man.Mapa, raizParte: man.Particao.Raiz, avulsas: man.Particao.Avulsas, mapa: m, raiz: raiz,
		genericos: map[string]bool{}, utils: map[string]bool{}, entradaOk: map[string]bool{},
		metodo: map[string]Simbolo{}, porNome: map[string][]string{}, pai: map[string]string{},
		traits: map[string][]string{}, arestas: map[string][]aresta{}, sinks: map[string]map[string]bool{},
		corpos: map[string]string{}, linhasArq: map[string][]string{}}
	for _, s := range man.Mapa.Sinks {
		re, err := regexp.Compile(s.Regex)
		if err != nil {
			return nil, fmt.Errorf("sink %q não compila em RE2: %w", s.Regex, err)
		}
		g.sinksRx = append(g.sinksRx, sinkRx{re, s.Impacto})
	}
	for _, x := range g.cfg.Genericos {
		g.genericos[strings.ToLower(x)] = true
	}
	for _, x := range g.cfg.Utilitarios {
		g.utils[x] = true
	}
	for _, x := range g.cfg.AlcanceDeEntrada {
		g.entradaOk[x] = true
	}
	for _, s := range idx.Simbolos {
		if s.Tipo != "metodo" {
			continue
		}
		if _, ok := g.metodo[s.FQN]; !ok {
			g.ordemMetodos = append(g.ordemMetodos, s.FQN)
		}
		g.metodo[s.FQN] = s
		if s.Visibilidade != nil && *s.Visibilidade == "public" {
			_, nome := cortarUltimo(s.FQN, "::")
			k := strings.ToLower(nome)
			g.porNome[k] = append(g.porNome[k], s.FQN)
		}
	}
	rels := make([]string, 0, len(m.EsqueletoClasses))
	for rel := range m.EsqueletoClasses {
		rels = append(rels, rel)
	}
	OrdenarCaminhos(rels)
	for _, rel := range rels {
		for _, c := range m.EsqueletoClasses[rel] {
			if len(c.Extends) > 0 {
				g.pai[c.FQN] = c.Extends[0]
			}
			g.traits[c.FQN] = append(g.traits[c.FQN], m.EsqueletoTraits[rel]...)
		}
	}
	for _, c := range idx.Chamadas {
		de := c.DeFQN
		if !strings.Contains(de, "::") {
			continue
		}
		classe, _ := cortarUltimo(de, "::")
		if c.Sobre == "global" {
			if !strings.HasPrefix(c.NomeChamado, "{") {
				_, curto := cortarUltimo(c.NomeChamado, man.Mapa.SeparadorNamespace)
				if g.sinks[de] == nil {
					g.sinks[de] = map[string]bool{}
				}
				g.sinks[de][strings.ToLower(curto)] = true
			}
			continue
		}
		for _, r := range g.resolver(classe, c) {
			if r.para != de {
				g.arestas[de] = append(g.arestas[de], aresta{r.para, c.Linha, r.amb})
			}
		}
	}
	return g, nil
}

func (g *Grafo) achar(classe, m string, prof int) string {
	for classe != "" && prof < 12 {
		f := classe + "::" + m
		if _, ok := g.metodo[f]; ok {
			return f
		}
		for _, t := range g.traits[classe] {
			if ft := g.achar(t, m, prof+1); ft != "" {
				return ft
			}
		}
		classe = g.pai[classe]
		prof++
	}
	return ""
}

type resolvida struct {
	para string
	amb  bool
}

func (g *Grafo) resolver(classe string, c Chamada) []resolvida {
	nome := c.NomeChamado
	if c.Sobre == "estatico" {
		if !strings.Contains(nome, "::") {
			return nil
		}
		cls, m := cortarUltimo(nome, "::")
		switch g.cfg.AutoReferencia[cls] {
		case "classe":
			cls = classe
		case "pai":
			cls = g.pai[classe]
		}
		if f := g.achar(cls, m, 0); f != "" {
			return []resolvida{{f, false}}
		}
		return nil
	}
	if strings.HasPrefix(nome, "{") {
		return nil
	}
	if c.Sobre == "variavel" && c.Propriedade != nil && *c.Propriedade == g.cfg.Este {
		if f := g.achar(classe, nome, 0); f != "" {
			return []resolvida{{f, false}}
		}
		return nil
	}
	if g.genericos[strings.ToLower(nome)] {
		return nil
	}
	var cand []string
	for _, f := range g.porNome[strings.ToLower(nome)] {
		if !strings.HasPrefix(f, classe+"::") {
			cand = append(cand, f)
		}
	}
	if len(cand) >= 1 && len(cand) <= g.cfg.MaxAmbiguo {
		out := make([]resolvida, len(cand))
		for i, f := range cand {
			out[i] = resolvida{f, len(cand) > 1}
		}
		return out
	}
	return nil
}

func (g *Grafo) arq(fqn string) string { return g.metodo[fqn].Arquivo }

func (g *Grafo) ficha(fqn string) *Arquivo {
	if a := g.mapa.Arquivos[g.arq(fqn)]; a != nil {
		return a
	}
	return &Arquivo{}
}

// Entradas: métodos públicos (não mágicos, salvo o método de entrada) de arquivo com alcance de
// entrada, ou que recebem a requisição como middleware. Ordem: nota do arquivo, depois o nome.
func (g *Grafo) Entradas() []string {
	var out []string
	sufixo := "::" + g.cfg.MetodoDeEntrada
	for _, fqn := range g.ordemMetodos {
		s := g.metodo[fqn]
		if s.Visibilidade == nil || *s.Visibilidade != "public" || (s.Magico != 0 && !strings.HasSuffix(fqn, sufixo)) {
			continue
		}
		f := g.ficha(fqn)
		externa := g.entradaOk[f.Alcance]
		if !externa && strings.HasSuffix(fqn, sufixo) {
			for _, x := range f.Sinais {
				if x == g.cfg.SinalDeEntrada {
					externa = true
				}
			}
		}
		if externa {
			out = append(out, fqn)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		ni, nj := g.ficha(out[i]).Nota, g.ficha(out[j]).Nota
		if ni != nj {
			return ni > nj
		}
		return out[i] < out[j]
	})
	if len(out) > g.cfg.MaxEntradas {
		out = out[:g.cfg.MaxEntradas]
	}
	return out
}

func (g *Grafo) corpo(fqn string) string {
	if c, ok := g.corpos[fqn]; ok {
		return c
	}
	texto := ""
	if g.raiz != "" {
		s := g.metodo[fqn]
		linhas, ok := g.linhasArq[s.Arquivo]
		if !ok {
			linhas, _ = LerLinhas(g.raiz, s.Arquivo)
			g.linhasArq[s.Arquivo] = linhas
		}
		if linhas != nil {
			texto = CorpoDe(linhas, s.Linha, g.cfg.TetoCorpo).Texto
		}
	}
	g.corpos[fqn] = texto
	return texto
}

func (g *Grafo) peso(imp string) float64 {
	if p, ok := g.mp.PesoImpacto[imp]; ok {
		return p
	}
	return 2
}

// PesoSink: (peso, rótulo) do ponto sensível; 0 se o método não é um. Só conta evidência no
// corpo do método: chamada a sink do índice, ou um dos regex de sink do manifesto.
func (g *Grafo) PesoSink(fqn string) (float64, string) {
	if s := g.sinks[fqn]; len(s) > 0 {
		var nomes []string
		for x := range s {
			nomes = append(nomes, x)
		}
		sort.Strings(nomes)
		melhor, p := "", -1.0
		for _, x := range nomes {
			rot, ok := g.cfg.SinkImpacto[x]
			if !ok {
				rot = g.cfg.SinkImpactoPadrao
			}
			if w := g.mp.PesoImpacto[rot]; w > p {
				melhor, p = rot, w
			}
		}
		return g.peso(melhor), "sink " + strings.Join(nomes, ", ")
	}
	corpo := g.corpo(fqn)
	melhor, p := "", -1.0
	for _, s := range g.sinksRx {
		if s.rx.MatchString(corpo) {
			if w := g.mp.PesoImpacto[s.impacto]; w > p {
				melhor, p = s.impacto, w
			}
		}
	}
	if melhor != "" {
		return g.peso(melhor), melhor + " no corpo"
	}
	return 0, ""
}

func (g *Grafo) componentes(fqns map[string]bool) []string {
	set := map[string]bool{}
	for f := range fqns {
		c := ComponenteNa(g.raizParte, g.avulsas, g.arq(f))
		if !g.utils[c] {
			set[c] = true
		}
	}
	out := make([]string, 0, len(set))
	for c := range set {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

type Elo struct {
	FQN       string  `json:"fqn"`
	Arquivo   string  `json:"arquivo"`
	Linha     int     `json:"linha"`
	ChamadoEm *string `json:"chamado_em"`
}

type Cadeia struct {
	ID          string   `json:"id"`
	Elos        []Elo    `json:"elos"`
	Pontos      float64  `json:"pontos"`
	Componentes []string `json:"componentes"`
	Ambigua     bool     `json:"ambigua"`
	Resumo      string   `json:"resumo"`
	PorQue      string   `json:"por_que"`
}

type passo struct {
	fqn  string
	onde *string
}

type noFila struct {
	atual   string
	caminho []passo
	amb     int
}

// Cadeias: BFS por entrada até `profundidade` arestas; cadeia = caminho que termina em ponto
// sensível (ou recursão) e atravessa pelo menos `componentes_minimos` componentes não utilitários.
func (g *Grafo) Cadeias() []Cadeia {
	type chave struct{ ent, atual string }
	var ordemAchadas []chave
	achadas := map[chave]Cadeia{}
	maxPor := g.cfg.MaxPorEntrada * 3
	minComp := g.cfg.ComponentesMinimos
	if minComp <= 0 {
		minComp = 2
	}
	for _, ent := range g.Entradas() {
		porEsta := 0
		fila := []noFila{{ent, []passo{{ent, nil}}, 0}}
		visit := map[string]bool{ent: true}
		for len(fila) > 0 && porEsta < maxPor {
			no := fila[0]
			fila = fila[1:]
			if len(no.caminho) > 1 {
				peso, rot := g.PesoSink(no.atual)
				noCaminho := map[string]bool{}
				for _, p := range no.caminho {
					noCaminho[p.fqn] = true
				}
				if peso == 0 {
					for _, a := range g.arestas[no.atual] {
						if noCaminho[a.para] {
							peso, rot = g.mp.PesoImpacto["DoS"], "recursão sobre a entrada (DoS)"
							break
						}
					}
				}
				comps := g.componentes(noCaminho)
				if peso != 0 && len(comps) >= minComp {
					alc := g.ficha(ent).Alcance
					pontos := g.mp.PesosAlcance[alc] + peso + 2*float64(len(comps)-1) - 0.5*float64(len(no.caminho))
					if no.amb > 0 {
						pontos--
					}
					k := chave{ent, no.atual}
					if atual, ok := achadas[k]; !ok || atual.Pontos < arred1(pontos) {
						if !ok {
							ordemAchadas = append(ordemAchadas, k)
						}
						achadas[k] = g.registro(no.caminho, pontos, rot, alc, comps, no.amb > 0)
						porEsta++
					}
				}
			}
			if len(no.caminho) > g.cfg.Profundidade {
				continue
			}
			for _, a := range g.arestas[no.atual] {
				if _, existe := g.metodo[a.para]; visit[a.para] || !existe || (a.amb && no.amb > 0) {
					continue
				}
				visit[a.para] = true
				onde := fmt.Sprintf("%s:%d", g.arq(no.atual), a.linha)
				cam := append(append([]passo(nil), no.caminho...), passo{a.para, &onde})
				amb := no.amb
				if a.amb {
					amb++
				}
				fila = append(fila, noFila{a.para, cam, amb})
			}
		}
	}
	lista := make([]Cadeia, 0, len(ordemAchadas))
	for _, k := range ordemAchadas {
		lista = append(lista, achadas[k])
	}
	sort.SliceStable(lista, func(i, j int) bool { return lista[i].Pontos > lista[j].Pontos })
	var ordemArqs []string
	porArqs := map[string]Cadeia{}
	for _, c := range lista {
		set := map[string]bool{}
		for _, e := range c.Elos {
			set[e.Arquivo] = true
		}
		var arqs []string
		for a := range set {
			arqs = append(arqs, a)
		}
		sort.Strings(arqs)
		k := strings.Join(arqs, "\x00")
		if _, ok := porArqs[k]; !ok {
			porArqs[k] = c
			ordemArqs = append(ordemArqs, k)
		}
	}
	out := make([]Cadeia, 0, len(ordemArqs))
	for _, k := range ordemArqs {
		out = append(out, porArqs[k])
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Pontos > out[j].Pontos })
	if len(out) > g.cfg.MaxCadeias {
		out = out[:g.cfg.MaxCadeias]
	}
	return out
}

func (g *Grafo) registro(caminho []passo, pontos float64, rot, alc string, comps []string, amb bool) Cadeia {
	var elos []Elo
	var fqns, curtos []string
	for _, p := range caminho {
		elos = append(elos, Elo{p.fqn, g.arq(p.fqn), g.metodo[p.fqn].Linha, p.onde})
		fqns = append(fqns, p.fqn)
		_, curto := cortarUltimo(p.fqn, g.mp.SeparadorNamespace)
		curtos = append(curtos, curto)
	}
	h := sha1.Sum([]byte(strings.Join(fqns, "|")))
	entrada := alc
	if entrada == "" {
		entrada = "externa"
	}
	pq := fmt.Sprintf("entrada %s; termina em %s; %d componentes; %d aresta(s)", entrada, rot, len(comps), len(elos)-1)
	if amb {
		pq += "; 1 aresta resolvida por nome (ambígua)"
	}
	return Cadeia{ID: hex.EncodeToString(h[:])[:8], Elos: elos, Pontos: arred1(pontos), Componentes: comps, Ambigua: amb,
		Resumo: fmt.Sprintf("%s: %s (%s)", strings.Join(comps, " → "), strings.Join(curtos, " → "), rot), PorQue: pq}
}

// Estatistica do grafo, para o laudo.
func (g *Grafo) Estatistica(cadeias int) map[string]int {
	n := 0
	for _, a := range g.arestas {
		n += len(a)
	}
	return map[string]int{"metodos": len(g.metodo), "arestas": n, "metodos_com_sink": len(g.sinks),
		"entradas": len(g.Entradas()), "cadeias": cadeias}
}
