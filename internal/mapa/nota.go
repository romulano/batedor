package mapa

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"batedor/internal/acoplador"
)

// FichaLLM é o rótulo do classificador (opcional) para um arquivo.
type FichaLLM struct {
	Entrada  []string `json:"entrada"`
	Impactos []string `json:"impactos"`
	Sensivel bool     `json:"sensivel"`
	Porque   string   `json:"porque"`
	Fonte    string   `json:"fonte,omitempty"`
	Modelo   string   `json:"modelo,omitempty"`
}

// Regras da nota, compiladas a partir do manifesto.
type Regras struct {
	m          *acoplador.Manifesto
	sensivel   *regexp.Regexp
	externas   map[string]bool
	sinaisExt  map[string]bool
	raizPartes string
	avulsas    []string
}

func NovasRegras(m *acoplador.Manifesto) (*Regras, error) {
	r := &Regras{m: m, externas: map[string]bool{}, sinaisExt: map[string]bool{}, raizPartes: m.Particao.Raiz, avulsas: m.Particao.Avulsas}
	if m.Mapa.Sensivel != "" {
		re, err := regexp.Compile(m.Mapa.Sensivel)
		if err != nil {
			return nil, fmt.Errorf("mapa.sensivel: %w", err)
		}
		r.sensivel = re
	}
	for _, e := range m.Mapa.EntradasExternas {
		r.externas[e] = true
	}
	for _, s := range m.Mapa.SinaisExternos {
		r.sinaisExt[s] = true
	}
	return r, nil
}

func num(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

func arred1(v float64) float64 { return math.Round(v*10) / 10 }

// Pontuar é a fórmula da ordem (porte exato de `pontuar`). É código, não opinião: cada parcela vira
// um motivo legível que vai ao laudo.
func (r *Regras) Pontuar(f *Ficha, alcance string, llm *FichaLLM, cveComponente int, usouLLM bool) (float64, []string) {
	mp := r.m.Mapa
	pts := 0.0
	var mot []string
	if alcance != "" {
		p := mp.PesosAlcance[alcance]
		pts += p
		mot = append(mot, fmt.Sprintf("alcance %s +%s", alcance, num(p)))
	}
	externo := false
	if llm != nil {
		for _, e := range llm.Entrada {
			if r.externas[e] {
				externo = true
			}
		}
	}
	for _, s := range f.Sinais {
		if r.sinaisExt[s] {
			externo = true
		}
	}
	if externo {
		pts += mp.Nota.DadoExterno
		mot = append(mot, fmt.Sprintf("dado externo +%s", num(mp.Nota.DadoExterno)))
	}
	impactos := map[string]bool{}
	if llm != nil {
		for _, i := range llm.Impactos {
			impactos[i] = true
		}
	}
	for _, s := range f.Sinks {
		impactos[s] = true
	}
	if len(impactos) > 0 {
		var nomes []string
		for i := range impactos {
			nomes = append(nomes, i)
		}
		sort.Strings(nomes)
		melhor, p := "", 0.0
		for _, i := range nomes {
			if w := mp.PesoImpacto[i]; w > p {
				melhor, p = i, w
			}
		}
		if p > 0 {
			pts += p
			mot = append(mot, fmt.Sprintf("impacto %s +%s", melhor, num(p)))
		}
	}
	sens := llm != nil && llm.Sensivel
	if !sens && r.sensivel != nil {
		sep := mp.SeparadorNamespace
		partes := []string{""}
		for _, c := range f.Classes {
			fqn := c.FQN
			if sep != "" {
				fqn = strings.ReplaceAll(fqn, sep, "/")
			}
			partes = append(partes, fqn)
		}
		sens = r.sensivel.MatchString(strings.Join(partes, "/"))
	}
	if sens {
		pts += mp.Nota.Sensivel
		mot = append(mot, fmt.Sprintf("sensível +%s", num(mp.Nota.Sensivel)))
	}
	if cveComponente > 0 {
		k := cveComponente
		if mp.Nota.HistoricoMax > 0 && k > mp.Nota.HistoricoMax {
			k = mp.Nota.HistoricoMax
		}
		pts += float64(k)
		mot = append(mot, fmt.Sprintf("histórico +%d", k))
	}
	if f.SoContrato {
		pts += mp.Nota.SoContrato
		mot = append(mot, fmt.Sprintf("só interface %s", num(mp.Nota.SoContrato)))
	}
	if usouLLM && llm == nil && !f.SoContrato {
		pts += mp.Nota.NaoClassificado
		mot = append(mot, fmt.Sprintf("não classificado +%s (não fica no fim da fila)", num(mp.Nota.NaoClassificado)))
	}
	return arred1(pts), mot
}

// FormulaTexto é o texto da fórmula impresso no laudo, montado dos pesos do manifesto.
func (r *Regras) FormulaTexto() string {
	mp := r.m.Mapa
	var alc []string
	for _, n := range r.m.Niveis() {
		alc = append(alc, fmt.Sprintf("%s %s", n, num(mp.PesosAlcance[n])))
	}
	return fmt.Sprintf("alcance padrão (%s) + dado externo %s + maior impacto + sensível %s + histórico do componente até %d %s só interface; empate decide pelo tamanho",
		strings.Join(alc, " · "), num(mp.Nota.DadoExterno), num(mp.Nota.Sensivel), mp.Nota.HistoricoMax, num(mp.Nota.SoContrato))
}
