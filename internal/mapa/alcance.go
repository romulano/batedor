package mapa

import (
	"encoding/json"
	"fmt"
	"os"
)

// Marca é uma linha do alcance.json do acoplador, na ordem em que se aplica.
type Marca struct {
	Arquivo string `json:"arquivo"`
	Nivel   string `json:"nivel"`
	Origem  string `json:"origem"`
}

type SaidaAlcance struct {
	Contrato    int              `json:"contrato"`
	Marcas      []Marca          `json:"marcas"`
	FontesLidas []map[string]any `json:"fontes_lidas"`
}

func LerAlcance(arquivo string) (*SaidaAlcance, error) {
	b, err := os.ReadFile(arquivo)
	if err != nil {
		return nil, err
	}
	var s SaidaAlcance
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, fmt.Errorf("alcance.json ilegível: %w", err)
	}
	if s.Contrato != 1 {
		return nil, fmt.Errorf("alcance.json com contrato %d (esperado 1)", s.Contrato)
	}
	for i, m := range s.Marcas {
		if m.Arquivo == "" || m.Nivel == "" {
			return nil, fmt.Errorf("alcance.json: marca %d sem arquivo/nível", i)
		}
	}
	return &s, nil
}

// Alcance final: nível por arquivo, guardando a ordem de inserção (o ponto fixo da herança
// percorre nessa ordem, como o dict do Python).
type Alcance struct {
	Ordem []string
	Nivel map[string]string
}

func (a *Alcance) De(rel string) string { return a.Nivel[rel] }

func (a *Alcance) pr(pesos map[string]float64, rel string) float64 {
	n, ok := a.Nivel[rel]
	if !ok {
		return -1
	}
	if p, ok := pesos[n]; ok {
		return p
	}
	return -1
}

func (a *Alcance) por(rel, nivel string) {
	if _, ok := a.Nivel[rel]; !ok {
		a.Ordem = append(a.Ordem, rel)
	}
	a.Nivel[rel] = nivel
}

// AplicarAlcance decide o nível de cada arquivo (porte de `alcance_padrao`): só marca arquivo que
// existe no esqueleto; o maior peso vence e o empate fica com o primeiro. Com `herda`, o pai e as
// traits herdam o nível do filho, em ponto fixo de no máximo 6 voltas (interfaces não propagam).
func AplicarAlcance(marcas []Marca, esq *Esqueleto, pesos map[string]float64, herda bool) *Alcance {
	a := &Alcance{Nivel: map[string]string{}}
	for _, m := range marcas {
		p, ok := pesos[m.Nivel]
		if !ok {
			continue
		}
		if _, existe := esq.Fichas[m.Arquivo]; existe && p > a.pr(pesos, m.Arquivo) {
			a.por(m.Arquivo, m.Nivel)
		}
	}
	if !herda {
		return a
	}
	porFQN := map[string]string{}
	for _, rel := range esq.Ordem {
		for _, c := range esq.Fichas[rel].Classes {
			porFQN[c.FQN] = rel
		}
	}
	for _, rel := range esq.Ordem {
		for _, c := range esq.Fichas[rel].Classes {
			if c.Tipo == "trait" {
				porFQN[c.FQN] = rel
			}
		}
	}
	for volta := 0; volta < 6; volta++ {
		mudou := false
		type par struct{ rel, nivel string }
		var instantaneo []par
		for _, rel := range a.Ordem {
			instantaneo = append(instantaneo, par{rel, a.Nivel[rel]})
		}
		for _, it := range instantaneo {
			f := esq.Fichas[it.rel]
			var pais []string
			if f != nil {
				for _, c := range f.Classes {
					pais = append(pais, c.Extends...)
				}
				pais = append(pais, f.Traits...)
			}
			for _, p := range pais {
				destino, ok := porFQN[p]
				if ok && destino != "" && pesos[it.nivel] > a.pr(pesos, destino) {
					a.por(destino, it.nivel)
					mudou = true
				}
			}
		}
		if !mudou {
			break
		}
	}
	return a
}
