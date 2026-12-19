// Package mapa é a parte GENÉRICA da etapa 2: partição, nota por arquivo, simulação de leitura,
// teste retroativo e cadeias do grafo. Tudo o que depende da linguagem chega pronto do acoplador
// (esqueleto, índice, marcas de alcance); tudo o que é peso ou vocabulário vem do manifesto.
package mapa

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
)

type Classe struct {
	Tipo       string   `json:"tipo"`
	FQN        string   `json:"fqn"`
	Extends    []string `json:"extends"`
	Implements []string `json:"implements"`
	Abstrata   bool     `json:"abstrata"`
}

// Ficha é o esqueleto estático de um arquivo, como o acoplador entrega.
type Ficha struct {
	Namespace       string   `json:"namespace"`
	Classes         []Classe `json:"classes"`
	Traits          []string `json:"traits"`
	MetodosPublicos []string `json:"metodos_publicos"`
	Sinais          []string `json:"sinais"`
	Sinks           []string `json:"sinks"`
	Foreach         int      `json:"foreach"`
	SoContrato      bool     `json:"so_contrato"`
	Bytes           int      `json:"bytes"`   // caracteres do texto decodificado
	Sha             string   `json:"sha"`     // sha1 do texto (chave do cache do classificador)
	Tamanho         int64    `json:"tamanho"` // bytes em disco
}

// Esqueleto guarda as fichas e a ORDEM dos arquivos (a do `sorted()` de Path do Python), que
// desempata o ranking.
type Esqueleto struct {
	Ordem  []string
	Fichas map[string]*Ficha
}

// MenorCaminho compara caminhos por partes, como o Python compara objetos Path.
func MenorCaminho(a, b string) bool {
	pa, pb := strings.Split(a, "/"), strings.Split(b, "/")
	for i := 0; i < len(pa) && i < len(pb); i++ {
		if pa[i] != pb[i] {
			return pa[i] < pb[i]
		}
	}
	return len(pa) < len(pb)
}

func OrdenarCaminhos(c []string) {
	sort.SliceStable(c, func(i, j int) bool { return MenorCaminho(c[i], c[j]) })
}

// LerEsqueleto lê o esqueleto.json do acoplador e confere o formato.
func LerEsqueleto(arquivo string) (*Esqueleto, error) {
	b, err := os.ReadFile(arquivo)
	if err != nil {
		return nil, err
	}
	return DecodificarEsqueleto(b)
}

func DecodificarEsqueleto(b []byte) (*Esqueleto, error) {
	var bruto struct {
		Contrato int               `json:"contrato"`
		Arquivos map[string]*Ficha `json:"arquivos"`
	}
	if err := json.Unmarshal(b, &bruto); err != nil {
		return nil, fmt.Errorf("esqueleto.json ilegível: %w", err)
	}
	if bruto.Contrato != 1 {
		return nil, fmt.Errorf("esqueleto.json com contrato %d (esperado 1)", bruto.Contrato)
	}
	e := &Esqueleto{Fichas: bruto.Arquivos}
	for rel, f := range bruto.Arquivos {
		if f == nil {
			return nil, fmt.Errorf("esqueleto.json: ficha nula em %q", rel)
		}
		if !caminhoOk(rel) {
			return nil, fmt.Errorf("esqueleto.json: caminho inseguro %q", rel)
		}
		if f.Bytes < 0 || f.Tamanho < 0 || f.Foreach < 0 {
			return nil, fmt.Errorf("esqueleto.json: números negativos em %q", rel)
		}
		for _, c := range f.Classes {
			if c.FQN == "" || c.Tipo == "" {
				return nil, fmt.Errorf("esqueleto.json: classe sem fqn/tipo em %q", rel)
			}
		}
		e.Ordem = append(e.Ordem, rel)
	}
	OrdenarCaminhos(e.Ordem)
	return e, nil
}

func caminhoOk(p string) bool {
	if p == "" || strings.HasPrefix(p, "/") || strings.ContainsRune(p, 0) {
		return false
	}
	for _, s := range strings.Split(p, "/") {
		if s == ".." || s == "." || s == "" {
			return false
		}
	}
	return true
}

// ComponenteNa: como Componente, mas uma pasta avulsa (fora da raiz) é uma parte inteira com o
// nome do último segmento (Zend/zend_hash.c → Zend; sapi/cli/php_cli.c → cli).
func ComponenteNa(raiz string, avulsas []string, rel string) string {
	for _, a := range avulsas {
		if a != "" && strings.HasPrefix(rel, a+"/") {
			return a[strings.LastIndex(a, "/")+1:]
		}
	}
	return Componente(raiz, rel)
}

// Componente de um arquivo: o primeiro diretório abaixo da raiz da partição, se o arquivo estiver
// pelo menos um nível abaixo dele (src/Illuminate/Foundation/X.php → Foundation).
func Componente(raiz, rel string) string {
	resto := rel
	if raiz != "" {
		if !strings.HasPrefix(rel, raiz+"/") {
			return ""
		}
		resto = rel[len(raiz)+1:]
	}
	if i := strings.IndexByte(resto, '/'); i > 0 {
		return resto[:i]
	}
	if raiz != "" && resto != "" {
		return raiz[strings.LastIndex(raiz, "/")+1:] // arquivo solto na raiz: a parte "Soltos"
	}
	return ""
}
