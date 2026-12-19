package web

import (
	"strings"
	"testing"
)

func TestMarkdownEscapaTudo(t *testing.T) {
	md := "# Caça <script>alert(1)</script>\n\n" +
		"> **Ressalva**: <img src=x onerror=alert(1)>\n\n" +
		"* item `<b>` e **forte**\n  * filho\n* outro\n\n" +
		"| a | b |\n|---|---|\n| <i>x</i> | `y` |\n\n" +
		"```\n<?php echo '</pre><script>';\n```\n\n" +
		"texto [link](javascript:alert(1)) solto"
	h := MarkdownParaHTML(md)
	for _, ruim := range []string{"<script>", "<img", "<i>", "<b>", "href="} {
		if strings.Contains(h, ruim) {
			t.Fatalf("HTML cru passou (%s): %s", ruim, h)
		}
	}
	for _, bom := range []string{"<h1>Caça &lt;script&gt;", "<blockquote><strong>Ressalva</strong>", "<code>&lt;b&gt;</code>",
		"<strong>forte</strong>", "<ul><li>filho", "<th>a</th>", "<td>&lt;i&gt;x&lt;/i&gt;</td>", "<pre><code>&lt;?php",
		"</li></ul></li><li>outro"} {
		if !strings.Contains(h, bom) {
			t.Fatalf("faltou %q em %s", bom, h)
		}
	}
	if strings.Count(h, "<ul>") != strings.Count(h, "</ul>") {
		t.Fatalf("listas desbalanceadas: %s", h)
	}
}
