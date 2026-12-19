package mapa

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var rxDigitos = regexp.MustCompile(`\d+`)

// VersaoTupla: os três primeiros inteiros da tag, completados com zero (`_v` do antigo).
func VersaoTupla(t string) [3]int {
	var v [3]int
	for i, s := range rxDigitos.FindAllString(t, 3) {
		v[i], _ = strconv.Atoi(s)
	}
	return v
}

func compararVersao(a, b [3]int) int {
	for i := 0; i < 3; i++ {
		if a[i] != b[i] {
			if a[i] < b[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

// OrdenarTags por versão (estável).
func OrdenarTags(tags []string) {
	sort.SliceStable(tags, func(i, j int) bool { return compararVersao(VersaoTupla(tags[i]), VersaoTupla(tags[j])) < 0 })
}

var rxCondicao = regexp.MustCompile(`^(<=|>=|<|>|=)?\s*v?([\d.]+)`)

// Afetada responde se a tag cai na restrição (`<12.68.0|>=13.0.0,<13.29.0`). Restrição ilegível
// derruba a alternativa; nenhuma alternativa válida → false.
func Afetada(tag, restricao string) bool {
	v := VersaoTupla(tag)
	for _, alt := range strings.Split(restricao, "|") {
		var conds []string
		for _, c := range strings.Split(alt, ",") {
			if c = strings.TrimSpace(c); c != "" {
				conds = append(conds, c)
			}
		}
		if len(conds) == 0 {
			continue
		}
		ok := true
		for _, c := range conds {
			m := rxCondicao.FindStringSubmatch(c)
			if m == nil {
				ok = false
				break
			}
			op := m[1]
			if op == "" {
				op = "="
			}
			cmp := compararVersao(v, VersaoTupla(m[2]))
			switch op {
			case "<":
				ok = ok && cmp < 0
			case "<=":
				ok = ok && cmp <= 0
			case ">":
				ok = ok && cmp > 0
			case ">=":
				ok = ok && cmp >= 0
			case "=":
				ok = ok && cmp == 0
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// ItemRetro é uma CVE conhecida com os arquivos que a correção tocou.
type ItemRetro struct {
	CVE             string
	Titulo          string
	VersoesAfetadas string
	Arquivos        []string
	Fonte           string
}

type AlvoRetro struct {
	CVE     string `json:"cve"`
	Titulo  string `json:"titulo"`
	Arquivo string `json:"arquivo"`
	Fonte   string `json:"fonte"`
}

// AlvosRetro: pares (CVE, arquivo) que existem na tag e cuja CVE a afeta, sem repetição.
func AlvosRetro(itens []ItemRetro, tag string, existe func(string) bool, extensao string) []AlvoRetro {
	var saida []AlvoRetro
	vistos := map[[2]string]bool{}
	for _, it := range itens {
		if !Afetada(tag, it.VersoesAfetadas) {
			continue
		}
		for _, a := range it.Arquivos {
			k := [2]string{it.CVE, a}
			if a == "" || !strings.HasSuffix(a, extensao) || !existe(a) || vistos[k] {
				continue
			}
			vistos[k] = true
			saida = append(saida, AlvoRetro{it.CVE, it.Titulo, a, it.Fonte})
		}
	}
	return saida
}

type LinhaRetro struct {
	AlvoRetro
	CicloAntigo     *int     `json:"ciclo_antigo"`
	CicloNovo       *int     `json:"ciclo_novo"`
	CicloSoEstatico *int     `json:"ciclo_so_estatico"`
	Posicao         *int     `json:"posicao_no_ranking"`
	Nota            *float64 `json:"nota"`
	Motivos         []string `json:"motivos"`
}

type ResultadoRetro struct {
	Tag               string       `json:"tag"`
	UsouModelo        bool         `json:"usou_modelo"`
	Arquivos          int          `json:"arquivos"`
	CiclosParaLerTudo int          `json:"ciclos_para_ler_tudo"`
	Alvos             []LinhaRetro `json:"alvos"`
	MedianaAntigo     *int         `json:"mediana_ciclo_antigo"`
	MedianaNovo       *int         `json:"mediana_ciclo_novo"`
	MedianaSoEstatico *int         `json:"mediana_ciclo_so_estatico"`
	Ressalvas         []string     `json:"ressalvas"`
}

func ptr[T any](v T) *T { return &v }

func ciclo(q map[string]int, r string) *int {
	if q == nil {
		return nil
	}
	if v, ok := q[r]; ok {
		return &v
	}
	return nil
}

// medianaSuperior é a do `retro` de uma tag: xs[len//2] dos valores presentes e não nulos.
func medianaSuperior(linhas []LinhaRetro, campo func(LinhaRetro) *int) *int {
	var xs []int
	for _, l := range linhas {
		if v := campo(l); v != nil && *v != 0 {
			xs = append(xs, *v)
		}
	}
	if len(xs) == 0 {
		return nil
	}
	sort.Ints(xs)
	return &xs[len(xs)/2]
}

// Retro monta o teste retroativo de UMA tag a partir das simulações já feitas.
func Retro(m *Mapa, antigo, novo, soEstatico map[string]int, alvos []AlvoRetro) ResultadoRetro {
	r := ResultadoRetro{Tag: m.Tag, UsouModelo: m.UsouModelo, Arquivos: len(m.Arquivos),
		Ressalvas: []string{
			"ciclo = ciclo de COMPONENTE (orçamento de código do manifesto). Os ciclos de cadeia, intercalados na rodada, não entram na conta",
			"o modelo que classifica pode conhecer estas CVEs do treino; a coluna 'só estático' é a ordem sem modelo nenhum e não tem esse vazamento",
			"a reincidência por componente vem do corpus inteiro, inclusive de CVEs posteriores à tag — vale igual para a ordem antiga e a nova, então a comparação é justa, mas as duas ficam um pouco otimistas",
		}}
	for _, v := range antigo {
		if v > r.CiclosParaLerTudo {
			r.CiclosParaLerTudo = v
		}
	}
	for _, a := range alvos {
		l := LinhaRetro{AlvoRetro: a, CicloAntigo: ciclo(antigo, a.Arquivo), CicloNovo: ciclo(novo, a.Arquivo), CicloSoEstatico: ciclo(soEstatico, a.Arquivo)}
		if x := m.Arquivos[a.Arquivo]; x != nil {
			l.Posicao, l.Nota, l.Motivos = ptr(x.Posicao), ptr(x.Nota), x.Motivos
		}
		r.Alvos = append(r.Alvos, l)
	}
	r.MedianaAntigo = medianaSuperior(r.Alvos, func(l LinhaRetro) *int { return l.CicloAntigo })
	r.MedianaNovo = medianaSuperior(r.Alvos, func(l LinhaRetro) *int { return l.CicloNovo })
	r.MedianaSoEstatico = medianaSuperior(r.Alvos, func(l LinhaRetro) *int { return l.CicloSoEstatico })
	return r
}

type LinhaRetroTodas struct {
	Tag         string `json:"tag"`
	CVE         string `json:"cve"`
	Arquivo     string `json:"arquivo"`
	CicloAntigo *int   `json:"ciclo_antigo"`
	CicloNovo   *int   `json:"ciclo_novo"`
	Total       int    `json:"total"`
}

type FalhaRetro struct {
	Tag  string `json:"tag"`
	Erro string `json:"erro"`
}

type RetroTodas struct {
	Pares         int               `json:"pares"`
	Tags          []string          `json:"tags"`
	Falhas        []FalhaRetro      `json:"falhas"`
	Linhas        []LinhaRetroTodas `json:"linhas"`
	MedianaAntigo *float64          `json:"mediana_antigo"`
	MedianaMapa   *float64          `json:"mediana_mapa"`
	Melhorou      int               `json:"melhorou"`
	Piorou        int               `json:"piorou"`
	Empate        int               `json:"empate"`
}

func mediana(xs []int) *float64 {
	if len(xs) == 0 {
		return nil
	}
	s := append([]int(nil), xs...)
	sort.Ints(s)
	n := len(s)
	if n%2 == 1 {
		return ptr(float64(s[n/2]))
	}
	return ptr(float64(s[n/2-1]+s[n/2]) / 2)
}

// AgregarRetroTodas junta os retros por tag (na ordem das tags): cada par (CVE, arquivo) conta uma
// vez, na primeira tag em que aparece; a mediana é a estatística (média dos dois centrais).
func AgregarRetroTodas(tags []string, resultados map[string]ResultadoRetro, falhas []FalhaRetro) RetroTodas {
	out := RetroTodas{Tags: tags, Falhas: falhas}
	if out.Falhas == nil {
		out.Falhas = []FalhaRetro{}
	}
	vistos := map[[2]string]bool{}
	for _, t := range tags {
		d, ok := resultados[t]
		if !ok {
			continue
		}
		for _, x := range d.Alvos {
			k := [2]string{x.CVE, x.Arquivo}
			if vistos[k] {
				continue
			}
			vistos[k] = true
			out.Linhas = append(out.Linhas, LinhaRetroTodas{t, x.CVE, x.Arquivo, x.CicloAntigo, x.CicloNovo, d.CiclosParaLerTudo})
		}
	}
	var ant, nov []int
	for _, x := range out.Linhas {
		if x.CicloAntigo == nil || x.CicloNovo == nil || *x.CicloAntigo == 0 || *x.CicloNovo == 0 {
			continue
		}
		out.Pares++
		ant, nov = append(ant, *x.CicloAntigo), append(nov, *x.CicloNovo)
		switch {
		case *x.CicloNovo < *x.CicloAntigo:
			out.Melhorou++
		case *x.CicloNovo > *x.CicloAntigo:
			out.Piorou++
		default:
			out.Empate++
		}
	}
	out.MedianaAntigo, out.MedianaMapa = mediana(ant), mediana(nov)
	return out
}
