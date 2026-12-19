package mapa

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"batedor/internal/nucleo"
)

// fimDaFuncao: índice (0-based, inclusivo) da última linha do corpo que começa em `ini`, casando
// chaves fora de string e comentário (porte de `contexto._fim_da_funcao`). Para no primeiro `;`
// antes de qualquer `{` (método abstrato); sem fechar dentro do teto, devolve ini+teto-1.
// Opera em bytes: os delimitadores são ASCII e nunca aparecem no meio de um caractere UTF-8.
func fimDaFuncao(linhas []string, ini, teto int) int {
	prof, abriu := 0, false
	var emStr byte
	emBloco := false
	limite := min(len(linhas), ini+teto)
	for i := ini; i < limite; i++ {
		s := linhas[i]
		for j := 0; j < len(s); {
			ch := s[j]
			if emBloco {
				if strings.HasPrefix(s[j:], "*/") {
					emBloco = false
					j += 2
					continue
				}
				j++
				continue
			}
			if emStr != 0 {
				if ch == '\\' {
					j += 2
					continue
				}
				if ch == emStr {
					emStr = 0
				}
				j++
				continue
			}
			if strings.HasPrefix(s[j:], "/*") {
				emBloco = true
				j += 2
				continue
			}
			if strings.HasPrefix(s[j:], "//") || (ch == '#' && !strings.HasPrefix(s[j:], "#[")) {
				break
			}
			switch ch {
			case '\'', '"':
				emStr = ch
			case '{':
				prof++
				abriu = true
			case '}':
				prof--
				if abriu && prof == 0 {
					return i
				}
			case ';':
				if !abriu {
					return i
				}
			}
			j++
		}
	}
	return limite - 1
}

// Corpo da função que começa em `linha` (1-based), numerado como o antigo (`%5d| texto`).
type Corpo struct {
	Texto    string
	Inicio   int
	Fim      int
	Truncado bool
}

// LerLinhas lê um arquivo do alvo como o Python (`errors="replace"` + splitlines).
func LerLinhas(raiz, rel string) ([]string, error) {
	if !caminhoOk(rel) {
		return nil, fmt.Errorf("caminho inseguro %q", rel)
	}
	b, err := os.ReadFile(filepath.Join(raiz, filepath.FromSlash(rel)))
	if err != nil {
		return nil, err
	}
	return nucleo.Linhas(strings.ToValidUTF8(string(b), "\uFFFD")), nil
}

func CorpoDe(linhas []string, linha, teto int) Corpo {
	ini := max(0, linha-1)
	if linha <= 0 {
		ini = 0
	}
	fim := fimDaFuncao(linhas, ini, teto)
	trunc := fim-ini+1 >= teto && fim < len(linhas)-1
	var b strings.Builder
	for n := ini; n <= fim && n < len(linhas); n++ {
		if n > ini {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "%5d| %s", n+1, linhas[n])
	}
	if trunc {
		b.WriteString("\n      | … (função continua; truncada)")
	}
	return Corpo{Texto: b.String(), Inicio: ini + 1, Fim: fim + 1, Truncado: trunc}
}
