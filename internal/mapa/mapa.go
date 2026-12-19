package mapa

import (
	"sort"
)

// Arquivo é a linha do mapa para um arquivo.
type Arquivo struct {
	Nota       float64  `json:"nota"`
	Motivos    []string `json:"motivos"`
	Alcance    string   `json:"alcance,omitempty"`
	Componente string   `json:"componente"`
	Bytes      int      `json:"bytes"`
	Tamanho    int64    `json:"tamanho"`
	Sinais     []string `json:"sinais"`
	Sinks      []string `json:"sinks"`
	Entrada    []string `json:"entrada,omitempty"`
	Impactos   []string `json:"impactos,omitempty"`
	Sensivel   *bool    `json:"sensivel,omitempty"`
	Porque     string   `json:"porque,omitempty"`
	FonteFicha string   `json:"fonte_ficha,omitempty"`
	Modelo     string   `json:"modelo,omitempty"`
	Posicao    int      `json:"posicao"`
}

type Top struct {
	Arquivo string   `json:"arquivo"`
	Nota    float64  `json:"nota"`
	Motivos []string `json:"motivos"`
}

type Resumo struct {
	Arquivos            int    `json:"arquivos"`
	ComAlcancePadrao    int    `json:"com_alcance_padrao"`
	ClassificadosModelo int    `json:"classificados_pelo_modelo"`
	Classificacao       any    `json:"classificacao"`
	Top                 []Top  `json:"top"`
	Formula             string `json:"formula"`
}

// Mapa da tag. `Ordem` é a ordem do esqueleto; `Ranking`, a ordem de leitura.
type Mapa struct {
	Tag              string              `json:"tag"`
	UsouModelo       bool                `json:"usou_modelo"`
	Arquivos         map[string]*Arquivo `json:"arquivos"`
	EsqueletoClasses map[string][]Classe `json:"esqueleto_classes"`
	EsqueletoTraits  map[string][]string `json:"esqueleto_traits"`
	Ranking          []string            `json:"ranking"`
	Resumo           Resumo              `json:"resumo"`
}

// Notas devolve nota por arquivo (o que a simulação e a escolha de parte usam).
func (m *Mapa) Notas() map[string]float64 {
	n := make(map[string]float64, len(m.Arquivos))
	for r, a := range m.Arquivos {
		n[r] = a.Nota
	}
	return n
}

// Construir monta o mapa (porte de `construir`). `fichas` é o rótulo do classificador por arquivo
// (nil = só estático); `reinc` é a reincidência por componente vinda do corpus.
func Construir(tag string, esq *Esqueleto, alc *Alcance, regras *Regras, reinc map[string]int, fichas map[string]*FichaLLM, usouLLM bool, classificacao any) *Mapa {
	m := &Mapa{Tag: tag, UsouModelo: usouLLM, Arquivos: map[string]*Arquivo{},
		EsqueletoClasses: map[string][]Classe{}, EsqueletoTraits: map[string][]string{}}
	for _, rel := range esq.Ordem {
		f := esq.Fichas[rel]
		comp := ComponenteNa(regras.raizPartes, regras.avulsas, rel)
		var llm *FichaLLM
		if fichas != nil {
			llm = fichas[rel]
		}
		nota, mot := regras.Pontuar(f, alc.De(rel), llm, reinc[comp], usouLLM)
		a := &Arquivo{Nota: nota, Motivos: mot, Alcance: alc.De(rel), Componente: comp, Bytes: f.Bytes,
			Tamanho: f.Tamanho, Sinais: nn(f.Sinais), Sinks: nn(f.Sinks)}
		if llm != nil {
			s := llm.Sensivel
			a.Entrada, a.Impactos, a.Sensivel, a.Porque, a.FonteFicha, a.Modelo = llm.Entrada, llm.Impactos, &s, llm.Porque, llm.Fonte, llm.Modelo
		}
		m.Arquivos[rel] = a
		m.EsqueletoClasses[rel] = f.Classes
		if len(f.Traits) > 0 {
			m.EsqueletoTraits[rel] = f.Traits
		}
	}
	m.Ranking = append([]string(nil), esq.Ordem...)
	sort.SliceStable(m.Ranking, func(i, j int) bool {
		a, b := m.Arquivos[m.Ranking[i]], m.Arquivos[m.Ranking[j]]
		if a.Nota != b.Nota {
			return a.Nota > b.Nota
		}
		return a.Bytes > b.Bytes
	})
	for i, rel := range m.Ranking {
		m.Arquivos[rel].Posicao = i + 1
	}
	m.Resumo = Resumo{Arquivos: len(m.Arquivos), Classificacao: classificacao, Formula: regras.FormulaTexto()}
	for _, a := range m.Arquivos {
		if a.Alcance != "" {
			m.Resumo.ComAlcancePadrao++
		}
		if a.FonteFicha != "" {
			m.Resumo.ClassificadosModelo++
		}
	}
	for _, rel := range m.Ranking[:min(15, len(m.Ranking))] {
		m.Resumo.Top = append(m.Resumo.Top, Top{rel, m.Arquivos[rel].Nota, m.Arquivos[rel].Motivos})
	}
	return m
}

func nn(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
