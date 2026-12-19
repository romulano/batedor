package mapa

import (
	"regexp"
	"sort"
	"strings"
)

// Parte é um componente da partição (etapa 2).
type Parte struct {
	Parte            string   `json:"parte"`
	Caminho          string   `json:"caminho"`
	ArquivosFonte    int      `json:"arquivos_fonte"`
	CVENoHistorico   int      `json:"cve_no_historico"`
	EntradasPublicas []string `json:"entradas_publicas"`
	Ordem            int      `json:"ordem"`
	// Soltos: a parte dos arquivos que ficam DIRETO na raiz da partição (sem subpasta); o nome é
	// o último segmento da raiz e só os arquivos sem "/" depois do caminho pertencem a ela.
	Soltos bool `json:"soltos,omitempty"`
}

// ArvoreDaParte é o que a listagem da tag dá para um componente: nome e arquivos (relativos à
// pasta do componente, como o `git ls-tree -r --name-only`).
type ArvoreDaParte struct {
	Nome     string
	Arquivos []string
	Caminho  string // pasta da parte; vazio = raiz/Nome (as avulsas trazem o próprio)
	Soltos   bool   // arquivos direto na raiz (Caminho = raiz), não uma subpasta
}

// FiltrarArvores deixa em cada árvore só os arquivos que `fica` aceita, recebendo o caminho
// relativo à tag. Serve para a partição contar só o que é fonte (fonte.caminhos, sem
// indice.ignorar): pastas de dependências, testes e benchmarks não viram parte nem pesam na ordem.
func FiltrarArvores(raiz string, arvores []ArvoreDaParte, fica func(rel string) bool) []ArvoreDaParte {
	out := make([]ArvoreDaParte, 0, len(arvores))
	for _, a := range arvores {
		base := a.Caminho
		if base == "" {
			base = a.Nome
			if raiz != "" {
				base = raiz + "/" + a.Nome
			}
		}
		b := a
		b.Arquivos = nil
		for _, f := range a.Arquivos {
			if fica(base + "/" + f) {
				b.Arquivos = append(b.Arquivos, f)
			}
		}
		out = append(out, b)
	}
	return out
}

// Particionar monta a lista de partes na ordem de caça (porte de `persistente.partes`):
// componente com CVE no histórico primeiro, empate pelo número de arquivos; parte sem arquivo com
// as extensões da partição é descartada; nenhuma parte é excluída por ser "utilitário".
func Particionar(raiz string, arvores []ArvoreDaParte, extensoes []string, reinc map[string]int, entradas *regexp.Regexp, maxEntradas int) []Parte {
	var saida []Parte
	for _, a := range arvores {
		var arqs []string
		for _, f := range a.Arquivos {
			if temExtensao(f, extensoes) {
				arqs = append(arqs, f)
			}
		}
		if len(arqs) == 0 {
			continue
		}
		caminho := a.Caminho
		if caminho == "" {
			caminho = a.Nome
			if raiz != "" {
				caminho = raiz + "/" + a.Nome
			}
		}
		p := Parte{Parte: a.Nome, Caminho: caminho, ArquivosFonte: len(arqs), CVENoHistorico: reinc[a.Nome], EntradasPublicas: []string{}, Soltos: a.Soltos}
		if entradas != nil {
			for _, f := range arqs {
				if len(p.EntradasPublicas) >= maxEntradas && maxEntradas > 0 {
					break
				}
				if entradas.MatchString(f) {
					p.EntradasPublicas = append(p.EntradasPublicas, f)
				}
			}
		}
		saida = append(saida, p)
	}
	sort.SliceStable(saida, func(i, j int) bool {
		if saida[i].CVENoHistorico != saida[j].CVENoHistorico {
			return saida[i].CVENoHistorico > saida[j].CVENoHistorico
		}
		return saida[i].ArquivosFonte > saida[j].ArquivosFonte
	})
	for i := range saida {
		saida[i].Ordem = i + 1
	}
	return saida
}

func temExtensao(f string, exts []string) bool {
	for _, e := range exts {
		if strings.HasSuffix(f, e) {
			return true
		}
	}
	return false
}

// ArquivosPorParte agrupa os arquivos do esqueleto pela parte cujo caminho os contém.
func ArquivosPorParte(partes []Parte, esq *Esqueleto) map[string][]string {
	por := map[string][]string{}
	for _, p := range partes {
		pref := p.Caminho + "/"
		for _, rel := range esq.Ordem {
			if strings.HasPrefix(rel, pref) && (!p.Soltos || !strings.Contains(rel[len(pref):], "/")) {
				por[p.Parte] = append(por[p.Parte], rel)
			}
		}
	}
	return por
}

// EscolherParte: a parte cujo MELHOR arquivo ainda não lido tem a maior nota; empate, a menos
// visitada, depois a ordem de reincidência (porte de `escolher_parte`).
func EscolherParte(partes []Parte, arquivos map[string][]string, vistos map[string]map[string]bool, ciclos map[string]int, nota map[string]float64) Parte {
	melhor := func(p Parte) float64 {
		m, achou := -99.0, false
		for _, r := range arquivos[p.Parte] {
			if vistos[p.Parte][r] {
				continue
			}
			if n := nota[r]; !achou || n > m {
				m, achou = n, true
			}
		}
		return m
	}
	ord := append([]Parte(nil), partes...)
	ms := map[string]float64{}
	for _, p := range ord {
		ms[p.Parte] = melhor(p)
	}
	sort.SliceStable(ord, func(i, j int) bool {
		a, b := ord[i], ord[j]
		if ms[a.Parte] != ms[b.Parte] {
			return ms[a.Parte] > ms[b.Parte]
		}
		if ciclos[a.Parte] != ciclos[b.Parte] {
			return ciclos[a.Parte] < ciclos[b.Parte]
		}
		return a.Ordem < b.Ordem
	})
	return ord[0]
}

// SimularVisitas diz em que CICLO de componente cada arquivo seria lido (porte de
// `simular_visitas`). nota == nil é a ordem antiga: parte menos visitada e, dentro dela, o maior
// arquivo primeiro. O orçamento por ciclo é medido em bytes de disco, como no antigo.
func SimularVisitas(partes []Parte, arquivos map[string][]string, tam map[string]int64, nota map[string]float64, orcamento int64, maxCiclos int) map[string]int {
	if maxCiclos <= 0 {
		maxCiclos = 5000
	}
	vistos := map[string]map[string]bool{}
	ciclos := map[string]int{}
	quando := map[string]int{}
	pendentes := func(p Parte) bool {
		for _, r := range arquivos[p.Parte] {
			if !vistos[p.Parte][r] {
				return true
			}
		}
		return false
	}
	for n := 1; n <= maxCiclos; n++ {
		var p Parte
		var ordem []string
		if nota == nil {
			var vivas []Parte
			for _, x := range partes {
				if pendentes(x) {
					vivas = append(vivas, x)
				}
			}
			if len(vivas) == 0 {
				break
			}
			sort.SliceStable(vivas, func(i, j int) bool {
				if ciclos[vivas[i].Parte] != ciclos[vivas[j].Parte] {
					return ciclos[vivas[i].Parte] < ciclos[vivas[j].Parte]
				}
				return vivas[i].Ordem < vivas[j].Ordem
			})
			p = vivas[0]
			ordem = append([]string(nil), arquivos[p.Parte]...)
			sort.SliceStable(ordem, func(i, j int) bool { return tam[ordem[i]] > tam[ordem[j]] })
		} else {
			p = EscolherParte(partes, arquivos, vistos, ciclos, nota)
			if !pendentes(p) {
				break
			}
			ordem = append([]string(nil), arquivos[p.Parte]...)
			sort.SliceStable(ordem, func(i, j int) bool {
				if nota[ordem[i]] != nota[ordem[j]] {
					return nota[ordem[i]] > nota[ordem[j]]
				}
				return tam[ordem[i]] > tam[ordem[j]]
			})
		}
		var total int64
		var lidos []string
		for _, r := range ordem {
			if vistos[p.Parte][r] {
				continue
			}
			if total+tam[r] > orcamento && len(lidos) > 0 {
				break
			}
			lidos = append(lidos, r)
			total += tam[r]
		}
		if vistos[p.Parte] == nil {
			vistos[p.Parte] = map[string]bool{}
		}
		for _, r := range lidos {
			if _, ok := quando[r]; !ok {
				quando[r] = n
			}
			vistos[p.Parte][r] = true
		}
		ciclos[p.Parte]++
	}
	return quando
}
