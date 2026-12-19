// Package nucleo é o núcleo de decisão do Batedor: veredito do ciclo, portões da etapa 8,
// reprodução, severidade e pronto_para_humano. Tudo por TABELA em código, nunca pelo LLM, e
// sem saber que linguagem está sendo caçada — o que é da linguagem chega por parâmetro (do
// manifesto do acoplador).
//
// Paridade com o antigo: os casos dourados em testdata/dourado vêm das rodadas reais do
// cve-php. Onde o Python tinha comportamento que muda o resultado (splitlines, \w Unicode,
// cortes por caractere), ele é reproduzido aqui de propósito.
package nucleo

import (
	"crypto/rand"
	"encoding/hex"
	"strings"
	"unicode"
)

// Marcadores que todo PoC imprime (protocolo do contrato, igual para qualquer linguagem).
const (
	MarcaNonce          = "EXECUCAO_NONCE:"
	MarcaControleOK     = "CONTROLE_POSITIVO_OK:"
	MarcaEfeito         = "EFEITO_OBSERVADO:"
	MarcaNegativoQuieto = "CONTROLE_NEGATIVO_QUIETO:"
	MarcaErroHarness    = "ERRO_HARNESS:"
	MarcaAntesGatilho   = "ANTES_DO_GATILHO:"
)

// NovoNonce: 8 bytes aleatórios em 16 hex minúsculos, novo a cada execução.
func NovoNonce() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		panic("sem aleatoriedade: " + err.Error())
	}
	return hex.EncodeToString(b)
}

// Marcadores lidos da saída COMPLETA de uma execução.
type Marcadores struct {
	TemNonce           bool   `json:"tem_nonce"`
	ControlePositivoOK bool   `json:"controle_positivo_ok"`
	Disparou           bool   `json:"disparou"`
	NegativoQuieto     bool   `json:"negativo_quieto"`
	ErroHarness        string `json:"erro_harness,omitempty"`
	LinhaDoEfeito      string `json:"linha_do_efeito,omitempty"`
}

// Linhas quebra como o splitlines() do Python: \n, \r, \r\n, \v, \f, \x1c-\x1e, \x85, U+2028, U+2029.
func Linhas(s string) []string {
	var linhas []string
	inicio := 0
	r := []rune(s)
	for i := 0; i < len(r); i++ {
		switch r[i] {
		case '\n', '\v', '\f', 0x1c, 0x1d, 0x1e, 0x85, 0x2028, 0x2029:
			linhas = append(linhas, string(r[inicio:i]))
			inicio = i + 1
		case '\r':
			linhas = append(linhas, string(r[inicio:i]))
			if i+1 < len(r) && r[i+1] == '\n' {
				i++
			}
			inicio = i + 1
		}
	}
	if inicio < len(r) {
		linhas = append(linhas, string(r[inicio:]))
	}
	return linhas
}

// Corte em caracteres (code points), como s[:n] do Python.
func Corte(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// Fim devolve os últimos n caracteres, como s[-n:] do Python.
func Fim(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[len(r)-n:])
	}
	return s
}

// Strip remove espaço em volta como str.strip() do Python (espaço Unicode).
func Strip(s string) string { return strings.TrimFunc(s, unicode.IsSpace) }

// LerMarcadores: marcador e nonce na MESMA linha, em qualquer posição; ERRO_HARNESS é a
// primeira linha que começa com ele (sem exigir nonce); EXECUCAO_NONCE não é conferido como
// marcador, só "o nonce aparece".
func LerMarcadores(saida, nonce string) Marcadores {
	linhas := Linhas(saida)
	tem := func(m string) bool {
		for _, l := range linhas {
			if strings.Contains(l, m) && strings.Contains(l, nonce) {
				return true
			}
		}
		return false
	}
	var m Marcadores
	for _, l := range linhas {
		if strings.Contains(l, nonce) {
			m.TemNonce = true
			break
		}
	}
	m.ControlePositivoOK = tem(MarcaControleOK)
	m.Disparou = tem(MarcaEfeito)
	m.NegativoQuieto = tem(MarcaNegativoQuieto)
	for _, l := range linhas {
		if strings.HasPrefix(Strip(l), MarcaErroHarness) {
			m.ErroHarness = Corte(Strip(l), 300)
			break
		}
	}
	for _, l := range linhas {
		if strings.Contains(l, MarcaEfeito) {
			m.LinhaDoEfeito = Corte(Strip(l), 200)
			break
		}
	}
	return m
}

// EstadoPorCodigo traduz o código de saída do PoC: 0 e 255 (erro fatal do runtime) = rodou;
// 124 = estourou o tempo; o resto = erro. Códigos aceitos como "rodou" vêm do acoplador.
func EstadoPorCodigo(codigo int, rodou []int) string {
	for _, c := range rodou {
		if c == codigo {
			return ExecRodou
		}
	}
	if codigo == 124 {
		return ExecEstourouTempo
	}
	return ExecErro
}

// Estados de uma execução de PoC.
const (
	ExecRodou         = "rodou"
	ExecEstourouTempo = "estourou_tempo"
	ExecErro          = "erro"
	ExecSemLab        = "sem_lab"
)
