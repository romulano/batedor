package comprovacao

import (
	"fmt"
	"sort"
	"strings"

	"batedor/internal/nucleo"
)

func esc(s string) string { return strings.ReplaceAll(strings.ReplaceAll(s, "|", "\\|"), "\n", " ") }

// Markdown: o capítulo "Comprovação" do laudo. Mostra o funil inteiro, não só quem sobrou.
func (r *Etapa8) Markdown() string {
	pv := r.PorVeredito
	rede := "ligada"
	if !r.ComRede {
		rede = "DESLIGADA"
	}
	L := []string{"\n## Comprovação (etapa 8) — isto é CVE?\n",
		fmt.Sprintf("> Rodou em %s sobre %d achado(s) `COMPROVADO` de %s. Rede: %s.\n", r.Quando, r.ComprovadosNaCaca, strings.Join(r.Tags, ", "), rede),
		"`COMPROVADO` diz que o PoC rodou no lab e o efeito apareceu com o nonce. É o piso. Esta etapa passa cada achado por três portões — " +
			"**integridade do experimento**, **ineditismo ao vivo** e **modelo de ameaça do fornecedor** — e cada portão só reprova. " +
			"O teto que a máquina alcança é `CVE_CANDIDATA`: **quem atribui CVE é o fornecedor**, depois de um humano reportar.\n",
		"| veredito | o que significa | nesta rodada |", "|---|---|---|",
		fmt.Sprintf("| `CVE_CANDIDATA` | passou pelos três portões; vale escrever o relatório ao fornecedor | **%d** |", pv[nucleo.CVECandidata]),
		fmt.Sprintf("| `NAO_E_CVE` | reproduz, mas o fornecedor trataria como responsabilidade da aplicação | %d |", pv[nucleo.NaoECVE]),
		fmt.Sprintf("| `CONHECIDA` | fonte viva já registra este ponto (advisory, CVE, commit, nota) | %d |", pv[nucleo.Conhecida]),
		fmt.Sprintf("| `NAO_MEDIDO` | o experimento não mediu o componente real — **ausência de medição, não resultado** | %d |", pv[nucleo.NaoMedido]),
		fmt.Sprintf("| `INDISPONIVEL` | algum portão não rodou | %d |\n", pv[nucleo.Indisponivel])}
	if r.Alcance != nil {
		if r.Alcance.Ressalva != "" {
			L = append(L, "> ⚠️ **Até onde o ineditismo enxerga.** "+r.Alcance.Ressalva+"\n")
		}
		if r.Alcance.ErroDaAtualizacao != "" {
			L = append(L, "> ⚠️ o espelho do alvo não atualizou: "+r.Alcance.ErroDaAtualizacao+"\n")
		}
	}
	por := map[string][]ItemEtapa8{}
	for _, it := range r.Itens {
		por[it.Veredito] = append(por[it.Veredito], it)
	}
	for _, v := range nucleo.RotulosEtapa8 {
		its := por[v]
		if len(its) == 0 {
			continue
		}
		L = append(L, fmt.Sprintf("\n### %s — %d\n", v, len(its)))
		for _, it := range its {
			L = append(L, fmt.Sprintf("**%s** em `%s` · parte %s · nonce `%s`", it.Classe, it.Onde, it.Parte, it.Nonce),
				"* **por quê**: "+it.PorQue)
			if it.DecididoEm != "" {
				L = append(L, "* **decidido no portão**: "+it.DecididoEm)
			}
			ma := it.Portoes[nucleo.PortaoModeloDeAmeaca]
			if u := textoDe(ma.Detalhe["uso_documentado"]); u != "" {
				L = append(L, "* **uso documentado que leva ao efeito**: "+u)
			}
			if s := textoDe(ma.Detalhe["severidade_estimada"]); s != "" {
				L = append(L, fmt.Sprintf("* **severidade estimada**: %s (portão %s)", s, textoDe(ma.Detalhe["nivel"])))
			}
			if f := textoDe(ma.Detalhe["o_que_falta_para_reportar"]); f != "" {
				L = append(L, "* **falta para reportar**: "+f)
			}
			if ch, ok := it.Portoes[nucleo.PortaoIneditismo].Detalhe["checagens"].(map[string]string); ok && len(ch) > 0 {
				var ks []string
				for k := range ch {
					ks = append(ks, k)
				}
				sort.Strings(ks)
				var ps []string
				for _, k := range ks {
					ps = append(ps, k+"="+ch[k])
				}
				L = append(L, "* **ineditismo**: "+strings.Join(ps, ", "))
			}
			for _, x := range it.Ressalvas {
				L = append(L, "* ⚠️ "+x)
			}
			if len(it.Incompleto) > 0 {
				L = append(L, "* ⚠️ portão(ões) que não rodaram: "+strings.Join(it.Incompleto, ", "))
			}
			L = append(L, "")
		}
	}
	L = append(L, "\n*"+r.Regra+"*\n")
	return strings.Join(L, "\n")
}

var legendaEtapa9 = map[string]string{
	nucleo.Conferido:    "o efeito reapareceu com nonce novo, em script independente",
	nucleo.Parcial:      "o roteiro roda e exercita o caminho, mas o efeito não apareceu",
	nucleo.NaoConferido: "o roteiro não reproduziu — não está pronto para um humano",
	nucleo.SemLab:       "o lab da versão não estava preparado",
	nucleo.Indisponivel: "o papel ou a conferência não pôde rodar",
}

// Markdown: capítulo da etapa 9. Vem depois do capítulo da etapa 8.
func (r *Etapa9) Markdown() string {
	L := []string{"", "## Etapa 9 — roteiro de reprodução, conferido por execução", "",
		fmt.Sprintf("Candidatas recebidas da etapa 8: **%d**. Prontas para ir a um humano: **%d**.", r.Candidatas, r.ProntosParaHumano), "",
		"O roteiro é escrito pelo papel `reprodutor` e volta ao lab selado como um script independente, com **nonce novo**. " +
			"`CONFERIDO` quer dizer que o efeito reapareceu numa segunda execução, escrita por outro papel que não o autor do PoC.", ""}
	if r.Candidatas == 0 {
		return strings.Join(append(L, "(nenhuma CVE_CANDIDATA nesta rodada: não há roteiro a escrever)", ""), "\n")
	}
	L = append(L, "| estado | itens | o que significa |", "|---|---:|---|")
	for _, e := range nucleo.EstadosReproducao {
		if n := r.PorEstado[e]; n > 0 {
			L = append(L, fmt.Sprintf("| `%s` | %d | %s |", e, n, legendaEtapa9[e]))
		}
	}
	L = append(L, "", "| item | onde | etapa 8 | roteiro | pronto p/ humano |", "|---|---|---|---|---|")
	for _, x := range r.Itens {
		p := "não"
		if x.ProntoParaHumano {
			p = "**sim**"
		}
		L = append(L, fmt.Sprintf("| %s | `%s` | `%s` | `%s` | %s |", esc(x.Parte), esc(x.Onde), x.VereditoEtapa8, x.Estado, p))
	}
	L = append(L, "", "Cada roteiro está em `reproducao/<parte>-<nonce>/ROTEIRO.md`, com o script e a saída da conferência ao lado.", "")
	var nao []ItemEtapa9
	for _, x := range r.Itens {
		if !x.ProntoParaHumano {
			nao = append(nao, x)
		}
	}
	if len(nao) > 0 {
		L = append(L, "### Os que não estão prontos, e por quê", "")
		for _, x := range nao {
			L = append(L, fmt.Sprintf("* `%s` — **%s**: %s", x.Onde, x.Estado, x.PorQue))
		}
		L = append(L, "")
	}
	L = append(L, "*"+r.Regra+"*", "")
	return strings.Join(L, "\n")
}
