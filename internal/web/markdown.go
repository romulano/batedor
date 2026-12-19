package web

import (
	"html"
	"regexp"
	"strings"
)

// Markdown → HTML só para o laudo que o próprio Batedor escreve. Subconjunto fixo: títulos (#, ##,
// ###), citação (>), listas com * ou - (aninhadas por 2 espaços), tabela de barras, bloco ```,
// **negrito** e `código`. TODO texto passa por html.EscapeString antes de qualquer marcação:
// HTML cru do laudo (que carrega texto de modelo e saída de PoC) nunca vira HTML de verdade.
// Links não viram <a>: o laudo cita caminhos e URLs como texto.

var (
	rxNegrito = regexp.MustCompile(`\*\*([^*]+)\*\*`)
	rxTitulo  = regexp.MustCompile(`^(#{1,4})\s+(.*)$`)
	rxItem    = regexp.MustCompile(`^(\s*)[*-]\s+(.*)$`)
	rxSepTab  = regexp.MustCompile(`^\|?\s*:?-{3,}:?\s*(\|\s*:?-{3,}:?\s*)*\|?$`)
)

// emLinha: `código` primeiro (o conteúdo não recebe negrito), depois **negrito**, tudo escapado.
func emLinha(s string) string {
	var b strings.Builder
	partes := strings.Split(s, "`")
	for i, p := range partes {
		if i%2 == 1 && i < len(partes)-1 {
			b.WriteString("<code>" + html.EscapeString(p) + "</code>")
			continue
		}
		if i%2 == 1 { // crase sem par: volta como texto
			p = "`" + p
		}
		b.WriteString(rxNegrito.ReplaceAllString(html.EscapeString(p), "<strong>$1</strong>"))
	}
	return b.String()
}

func celulas(l string) []string {
	l = strings.TrimSpace(l)
	l = strings.TrimPrefix(l, "|")
	l = strings.TrimSuffix(l, "|")
	cs := strings.Split(l, "|")
	for i := range cs {
		cs[i] = strings.TrimSpace(cs[i])
	}
	return cs
}

// MarkdownParaHTML converte o laudo. Saída segura para pôr numa página (escapada).
func MarkdownParaHTML(md string) string {
	var b strings.Builder
	linhas := strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n")
	nivelLista := -1 // profundidade da lista aberta (-1 = nenhuma)
	fecharListas := func(ate int) {
		for nivelLista > ate {
			b.WriteString("</li></ul>")
			nivelLista--
		}
	}
	paragrafo := []string{}
	fecharPar := func() {
		if len(paragrafo) > 0 {
			b.WriteString("<p>" + emLinha(strings.Join(paragrafo, " ")) + "</p>")
			paragrafo = paragrafo[:0]
		}
	}
	for i := 0; i < len(linhas); i++ {
		l := linhas[i]
		t := strings.TrimSpace(l)
		switch {
		case strings.HasPrefix(t, "```"):
			fecharPar()
			fecharListas(-1)
			var bloco []string
			for i++; i < len(linhas) && !strings.HasPrefix(strings.TrimSpace(linhas[i]), "```"); i++ {
				bloco = append(bloco, linhas[i])
			}
			b.WriteString("<pre><code>" + html.EscapeString(strings.Join(bloco, "\n")) + "</code></pre>")
		case t == "":
			fecharPar()
			fecharListas(-1)
		case rxTitulo.MatchString(t):
			fecharPar()
			fecharListas(-1)
			m := rxTitulo.FindStringSubmatch(t)
			n := len(m[1])
			tag := []string{"", "h1", "h2", "h3", "h4"}[n]
			b.WriteString("<" + tag + ">" + emLinha(m[2]) + "</" + tag + ">")
		case strings.HasPrefix(t, ">"):
			fecharPar()
			fecharListas(-1)
			var cit []string
			for ; i < len(linhas) && strings.HasPrefix(strings.TrimSpace(linhas[i]), ">"); i++ {
				cit = append(cit, strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(linhas[i]), ">")))
			}
			i--
			b.WriteString("<blockquote>" + emLinha(strings.Join(cit, " ")) + "</blockquote>")
		case strings.HasPrefix(t, "|") && i+1 < len(linhas) && rxSepTab.MatchString(strings.TrimSpace(linhas[i+1])):
			fecharPar()
			fecharListas(-1)
			b.WriteString("<table><thead><tr>")
			for _, c := range celulas(t) {
				b.WriteString("<th>" + emLinha(c) + "</th>")
			}
			b.WriteString("</tr></thead><tbody>")
			for i += 2; i < len(linhas) && strings.HasPrefix(strings.TrimSpace(linhas[i]), "|"); i++ {
				b.WriteString("<tr>")
				for _, c := range celulas(linhas[i]) {
					b.WriteString("<td>" + emLinha(c) + "</td>")
				}
				b.WriteString("</tr>")
			}
			i--
			b.WriteString("</tbody></table>")
		case rxItem.MatchString(l):
			fecharPar()
			m := rxItem.FindStringSubmatch(l)
			prof := len(m[1]) / 2
			if prof > nivelLista+1 {
				prof = nivelLista + 1
			}
			switch {
			case prof > nivelLista:
				for nivelLista < prof {
					b.WriteString("<ul><li>")
					nivelLista++
				}
			case prof < nivelLista:
				fecharListas(prof)
				b.WriteString("</li><li>")
			default:
				b.WriteString("</li><li>")
			}
			b.WriteString(emLinha(m[2]))
		default:
			if nivelLista >= 0 && strings.HasPrefix(l, "  ") { // continuação do item
				b.WriteString(" " + emLinha(t))
				continue
			}
			fecharListas(-1)
			paragrafo = append(paragrafo, t)
		}
	}
	fecharPar()
	fecharListas(-1)
	return b.String()
}
