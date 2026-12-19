package mapa

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
)

// Simbolo e Chamada seguem o formato padrão do índice (JSONL do contrato v1).
type Simbolo struct {
	Tipo         string  `json:"tipo"`
	FQN          string  `json:"fqn"`
	Arquivo      string  `json:"arquivo"`
	Linha        int     `json:"linha"`
	LinhaFim     int     `json:"linha_fim,omitempty"`
	Visibilidade *string `json:"visibilidade"`
	Estatico     int     `json:"estatico"`
	Magico       int     `json:"magico"`
}

type Chamada struct {
	DeFQN       string  `json:"de_fqn"`
	NomeChamado string  `json:"nome_chamado"`
	Sobre       string  `json:"sobre"`
	Propriedade *string `json:"propriedade"`
	Arquivo     string  `json:"arquivo"`
	Linha       int     `json:"linha"`
}

type ResumoIndice struct {
	Arquivos int `json:"arquivos"`
	Linhas   int `json:"linhas"`
	Simbolos int `json:"simbolos"`
	Chamadas int `json:"chamadas"`
	Erros    int `json:"erros"`
}

type ErroIndice struct {
	Arquivo string `json:"arquivo"`
	Erro    string `json:"erro"`
}

type Indice struct {
	Simbolos []Simbolo
	Chamadas []Chamada
	Erros    []ErroIndice
	Resumo   ResumoIndice
}

var sobresValidos = map[string]bool{"propriedade": true, "variavel": true, "expressao": true, "estatico": true, "global": true}
var tiposSimbolo = map[string]bool{"classe": true, "interface": true, "trait": true, "enum": true, "metodo": true, "funcao": true}

// LerIndice lê e VALIDA o JSONL: discriminador conhecido, campos obrigatórios, caminhos seguros,
// resumo na última linha batendo com as contagens. `prefixo` é acrescentado ao caminho dos
// registros (o índice antigo saía relativo a src/).
func LerIndice(r io.Reader, prefixo string) (*Indice, error) {
	idx := &Indice{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	n, temResumo := 0, false
	for sc.Scan() {
		n++
		linha := sc.Bytes()
		if len(linha) == 0 {
			continue
		}
		if temResumo {
			return nil, fmt.Errorf("índice: linha %d depois do resumo", n)
		}
		var cab struct {
			T string `json:"t"`
		}
		if err := json.Unmarshal(linha, &cab); err != nil {
			return nil, fmt.Errorf("índice: linha %d não é JSON: %w", n, err)
		}
		switch cab.T {
		case "simbolo":
			var s Simbolo
			if err := json.Unmarshal(linha, &s); err != nil {
				return nil, fmt.Errorf("índice: linha %d: %w", n, err)
			}
			s.Arquivo = prefixo + s.Arquivo
			if !tiposSimbolo[s.Tipo] || s.FQN == "" || !caminhoOk(s.Arquivo) || s.Linha < 0 {
				return nil, fmt.Errorf("índice: símbolo inválido na linha %d", n)
			}
			idx.Simbolos = append(idx.Simbolos, s)
		case "chamada":
			var c Chamada
			if err := json.Unmarshal(linha, &c); err != nil {
				return nil, fmt.Errorf("índice: linha %d: %w", n, err)
			}
			c.Arquivo = prefixo + c.Arquivo
			if c.DeFQN == "" || c.NomeChamado == "" || !sobresValidos[c.Sobre] || !caminhoOk(c.Arquivo) {
				return nil, fmt.Errorf("índice: chamada inválida na linha %d", n)
			}
			idx.Chamadas = append(idx.Chamadas, c)
		case "erro":
			var e ErroIndice
			if err := json.Unmarshal(linha, &e); err != nil {
				return nil, fmt.Errorf("índice: linha %d: %w", n, err)
			}
			idx.Erros = append(idx.Erros, e)
		case "resumo":
			if err := json.Unmarshal(linha, &idx.Resumo); err != nil {
				return nil, fmt.Errorf("índice: resumo ilegível: %w", err)
			}
			temResumo = true
		default:
			return nil, fmt.Errorf("índice: linha %d com t=%q desconhecido", n, cab.T)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if !temResumo {
		return nil, fmt.Errorf("índice sem a linha de resumo (saída cortada?)")
	}
	if idx.Resumo.Simbolos != len(idx.Simbolos) || idx.Resumo.Chamadas != len(idx.Chamadas) || idx.Resumo.Erros != len(idx.Erros) {
		return nil, fmt.Errorf("índice: resumo (%d símbolos, %d chamadas, %d erros) não bate com as linhas (%d, %d, %d)",
			idx.Resumo.Simbolos, idx.Resumo.Chamadas, idx.Resumo.Erros, len(idx.Simbolos), len(idx.Chamadas), len(idx.Erros))
	}
	return idx, nil
}

func LerIndiceArquivo(arquivo, prefixo string) (*Indice, error) {
	f, err := os.Open(arquivo)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return LerIndice(f, prefixo)
}
