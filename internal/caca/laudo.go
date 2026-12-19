package caca

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"batedor/internal/acoplador"
	"batedor/internal/nucleo"
)

// Capitulo: quem sabe se descrever no laudo (a etapa 8 e a 9 implementam).
type Capitulo interface{ Markdown() string }

func esc(t string) string { return strings.ReplaceAll(t, "|", `\|`) }

func rotuloQuem(q *Quem) string {
	if q == nil {
		return "—"
	}
	t := q.Modelo
	if q.Casa != "" {
		t = q.Casa + "/" + q.Modelo
	}
	if t == "" {
		t = "—"
	}
	if q.Reaproveitado != "" {
		t = q.Reaproveitado
	}
	if q.Origem != "" {
		t += " (" + q.Origem + ")"
	}
	switch q.Separacao {
	case "mesma_casa":
		t += " (MESMA casa do autor: a outra estava sem limite)"
	case "mesmo_modelo":
		t += " (MESMO modelo do autor: política de um modelo só)"
	}
	if len(q.Trocas) > 0 {
		t += " [depois de " + strings.Join(q.Trocas, ", ") + "]"
	}
	return t
}

func quemFez(it *Item) string {
	var ps []string
	for _, p := range []string{"hipotese", "revisor", "comprovador", "juiz_lab", "refutador"} {
		if q := it.Modelos[p]; q != nil {
			ps = append(ps, p+" "+rotuloQuem(q))
		}
	}
	if len(ps) == 0 {
		return "—"
	}
	return strings.Join(ps, " · ")
}

// SeveridadeDe aplica a régua do núcleo a um item.
func SeveridadeDe(it *Item, m *acoplador.Manifesto) nucleo.Severidade {
	e8 := ""
	if it.Comprovacao != nil {
		e8 = it.Comprovacao.SeveridadeEstimada
	}
	return nucleo.ClassificarSeveridade(nucleo.EntradaSeveridade{Classe: it.Hipotese.Classe, Efeito: it.Hipotese.Efeito,
		Mecanismo: it.Hipotese.Mecanismo, Precondicao: it.Hipotese.Precondicao, Parte: it.Parte,
		SeveridadeEtapa8: e8, PartesRebaixadas: m.Severidade.PartesRebaixadas})
}

func capituloModelos(e *Estado) []string {
	sep := map[string]int{}
	for _, it := range e.Itens {
		for _, p := range []string{"revisor", "comprovador", "refutador"} {
			if q := it.Modelos[p]; q != nil && q.Separacao != "" {
				sep[q.Separacao]++
			}
		}
	}
	L := []string{"\n## Modelos — quem fez o quê\n",
		fmt.Sprintf("* chamadas que responderam nesta rodada: %d", e.Contagem.Chamadas),
		fmt.Sprintf("* separação autor ≠ validador: **%d** validações na outra casa · **%d** na mesma casa com outro modelo (a outra sem limite) · **%d** no MESMO modelo do autor",
			sep["outra_casa"], sep["mesma_casa"], sep["mesmo_modelo"]),
		fmt.Sprintf("* espera com as casas sem limite: %.0f min (fora do relógio da caça)", e.Relogio.EmEsperaH*60)}
	return L
}

func capituloMapa(e *Estado) []string {
	if e.Mapa == nil && e.Cadeias == nil {
		return nil
	}
	L := []string{"\n## Mapa do alvo e cadeias\n"}
	if mp := e.Mapa; mp != nil {
		if mp.Estado == "pronto" {
			L = append(L, fmt.Sprintf("* mapa: %d arquivos · %d com alcance padrão · %d classificados pelo modelo (só estático quando 0)",
				mp.Arquivos, mp.ComAlcancePadrao, mp.Classificados))
			if mp.Formula != "" {
				L = append(L, "* fórmula da ordem: "+mp.Formula+". **Ordena, nunca exclui.**")
			}
			var top []string
			for i, t := range mp.Top {
				if i >= 8 {
					break
				}
				top = append(top, fmt.Sprintf("`%s` (%.1f)", t.Arquivo, t.Nota))
			}
			if len(top) > 0 {
				L = append(L, "* topo da fila: "+strings.Join(top, "; "))
			}
		} else {
			L = append(L, fmt.Sprintf("* mapa **%s** (%s) — a caça seguiu na ordem de reincidência", mp.Estado, mp.PorQue))
		}
	}
	if cd := e.Cadeias; cd != nil {
		if cd.Estado == "pronto" {
			L = append(L, fmt.Sprintf("* cadeias do grafo: %d de %d visitadas (1 ciclo de cadeia a cada %d). O grafo é aproximado", len(cd.Feitas), cd.Total, cd.ACada))
			var ks []string
			for k, pp := range e.PorParte {
				if strings.HasPrefix(k, "cadeia:") && pp.Cadeia != nil {
					ks = append(ks, k)
				}
			}
			sort.Strings(ks)
			if len(ks) > 12 {
				ks = ks[len(ks)-12:]
			}
			for _, k := range ks {
				c := e.PorParte[k].Cadeia
				L = append(L, fmt.Sprintf("  * `%s` %s", c.ID, nucleo.Corte(c.Resumo, 160)))
			}
		} else {
			L = append(L, fmt.Sprintf("* cadeias **indisponíveis** (%s)", cd.PorQue))
		}
	}
	return L
}

func capituloSobMedida(e *Estado) []string {
	var its []*Item
	for _, it := range e.Itens {
		if it.LabSobMedida != nil {
			its = append(its, it)
		}
	}
	L := []string{"\n## Labs sob medida — pedidos do comprovador\n"}
	if len(its) == 0 {
		return append(L, "(nenhum pedido nesta rodada)\n")
	}
	L = append(L, "Quem pede é o comprovador; o código recusa o que está fora do catálogo ou mexe no runtime/alvo; o `juiz_lab` "+
		"(outro modelo) decide se faz sentido. Tudo é apagado no fim.\n",
		"| parte | onde | pedido aceito pelo código | juiz | montado | veredito |", "|---|---|---|---|---|---|")
	if len(its) > 30 {
		its = its[len(its)-30:]
	}
	for _, it := range its {
		sm := it.LabSobMedida
		aceito, rec := "—", 0
		if sm.Validacao != nil {
			if sm.Validacao.Aceito != nil && !sm.Validacao.Aceito.Vazia() {
				aceito = sm.Validacao.Aceito.Resumo()
			}
			rec = len(sm.Validacao.Recusado)
		}
		if rec > 0 {
			aceito += fmt.Sprintf(" (%d recusado(s))", rec)
		}
		jt := "—"
		switch {
		case sm.JuizIndisponivel != "":
			jt = "indisponível"
		case sm.Juiz != nil && sm.Juiz.Aprova:
			jt = "aprovou"
		case sm.Juiz != nil:
			jt = "recusou"
		}
		if sm.Juiz != nil && len(sm.Juiz.Cortar) > 0 {
			jt += " (cortou " + strings.Join(sm.Juiz.Cortar, ", ") + ")"
		}
		mt := "não"
		if m := sm.Montagem; m != nil {
			mt = "falhou"
			for _, x := range m.Etapas {
				if x.Etapa == "poc" {
					mt = fmt.Sprintf("sim, %.0f s", m.Segundos)
				}
			}
			if mt == "falhou" {
				for _, x := range m.Etapas {
					if !x.OK {
						mt = "falhou: " + x.Etapa
						break
					}
				}
			}
		}
		v := it.Veredito
		if v == "" {
			v = it.Estado
		}
		L = append(L, fmt.Sprintf("| %s | `%s` | %s | %s | %s | %s |", esc(it.Parte), esc(nucleo.Corte(it.Hipotese.Onde, 40)), esc(aceito), esc(jt), mt, v))
	}
	return append(L, "")
}

// Laudo — ETAPA 7: reescrito a cada ciclo; existe mesmo quando não há achado.
func Laudo(e *Estado, m *acoplador.Manifesto) string {
	rel := e.Relogio
	tag := e.TagAtual
	if tag == "" {
		tag = "—"
	}
	ordem := strings.Join(e.OrdemDeCaca, ", ")
	if ordem == "" {
		ordem = "—"
	}
	total := "?"
	if e.PartesNoTotal > 0 {
		total = fmt.Sprint(e.PartesNoTotal)
	}
	L := []string{fmt.Sprintf("# Caça — %s · rodada %d (%s)\n", e.Alvo, e.Rodada, e.Execucao),
		fmt.Sprintf("> Rodada iniciada em %s. **Pedido: %g h** · corrido: %.2f h · restante: %.2f h · estado: **%s**\n",
			e.Inicio, rel.HorasPedidas, rel.CorridoH, rel.RestanteH, e.Estado),
		"\n## O que esta rodada já cobriu\n",
		fmt.Sprintf("* versão atual: **%s** (ordem de caça: %s) — %s", tag, ordem, e.EscolhaDaVersao),
		fmt.Sprintf("* ciclos concluídos: **%d** · partes tocadas: **%d** de %s", e.Ciclos, len(e.PartesTocadas), total),
		fmt.Sprintf("* hipóteses levantadas: **%d** · cortadas no revisor: %d · submetidas ao lab: %d",
			e.Contagem.Hipoteses, e.Contagem.CortadasNoRevisor, e.Contagem.Submetidas),
		fmt.Sprintf("* chamadas de LLM: %d · indisponíveis: %d\n", e.Contagem.Chamadas, e.Contagem.Indisponiveis)}
	if e.Lab != nil && e.Lab.Aviso != "" {
		L = append(L, "> **Ressalva do lab**: "+e.Lab.Aviso+"\n")
	}
	if len(e.Partes) > 0 {
		L = append(L, fmt.Sprintf("> **Foco pedido**: só as partes %s.\n", strings.Join(e.Partes, ", ")))
	}
	if e.Reencontro != nil {
		L = append(L, fmt.Sprintf("> **Modo reencontro** (prova de método): %d CVE(s) conhecida(s) que afetam %s foram escondidas do ciclo: %s. Se o ciclo reencontrar alguma, a etapa 8 a rotula `CONHECIDA`.\n",
			len(e.Reencontro.Escondidas), e.Reencontro.Tag, strings.Join(e.Reencontro.Escondidas, ", ")))
	}
	if e.Versoes != nil && e.Versoes.Envelhecida {
		L = append(L, fmt.Sprintf("> **Aviso**: a tabela de suporte foi capturada há %d dias (%s) — refaça a captura antes de uma rodada longa.\n",
			e.Versoes.IdadeDias, e.Versoes.CapturadoEm))
	}
	L = append(L, capituloModelos(e)...)
	L = append(L, capituloMapa(e)...)
	L = append(L, capituloSobMedida(e)...)

	var comp []*Item
	for _, it := range e.Itens {
		if it.Veredito == nucleo.Comprovado && it.Estado == nucleo.ItemAvaliado {
			comp = append(comp, it)
		}
	}
	L = append(L, "\n## Achados comprovados\n")
	if len(comp) == 0 {
		L = append(L, "**Nenhum até aqui.** Isto não é atestado de que o alvo não tem falha: é o que esta rodada cobriu até agora, e a cobertura está logo acima.\n")
	} else {
		sev := map[*Item]nucleo.Severidade{}
		cont := map[string]int{}
		for _, it := range comp {
			sev[it] = SeveridadeDe(it, m)
			cont[sev[it].Nivel]++
		}
		ordemNivel := map[string]int{}
		for i, n := range nucleo.NiveisSeveridade {
			ordemNivel[n] = i
		}
		sort.SliceStable(comp, func(i, j int) bool { return ordemNivel[sev[comp[i]].Nivel] < ordemNivel[sev[comp[j]].Nivel] })
		var cs []string
		for _, n := range nucleo.NiveisSeveridade {
			cs = append(cs, fmt.Sprintf("%s %d", strings.ToLower(nucleo.RotuloSeveridade[n]), cont[n]))
		}
		L = append(L, "**Por severidade:** "+strings.Join(cs, " · ")+" — estimativa de triagem pela régua fixa (CWE + efeito), não é CVSS. Mais graves primeiro.\n")
		for _, it := range comp {
			h := it.Hipotese
			s := sev[it]
			refPQ := ""
			if it.Refutador != nil {
				refPQ = it.Refutador.PorQue
			}
			arq := ""
			if it.PoC != nil {
				arq = it.PoC.Arquivo
			}
			L = append(L, fmt.Sprintf("### [%s] %s em `%s` — parte %s\n", s.Rotulo, h.Classe, h.Onde, it.Parte),
				fmt.Sprintf("* **severidade**: %s (%s: %s)", s.Rotulo, s.Origem, s.Motivo),
				"* **entrada**: "+h.Entrada, "* **mecanismo**: "+h.Mecanismo, "* **efeito**: "+h.Efeito,
				"* **pré-condição**: "+h.Precondicao,
				fmt.Sprintf("* **nonce da execução**: `%s` · PoC: `%s`", it.Nonce, arq),
				"* **o refutador tentou e não derrubou**: "+refPQ,
				"* **quem fez o quê**: "+quemFez(it))
			if it.LabSobMedida != nil && it.LabSobMedida.Aprovado != nil {
				L = append(L, "* **lab sob medida**: "+it.LabSobMedida.Aprovado.Resumo()+" (rede interna, apagado no fim)")
			}
			if c := it.Comprovacao; c != nil {
				em := ""
				if c.DecididoEm != "" {
					em = " (decidido no portão " + c.DecididoEm + ")"
				}
				L = append(L, fmt.Sprintf("* **etapa 8**: `%s`%s — %s", c.Veredito, em, c.PorQue))
				if r := it.Reproducao; r != nil {
					pronto := "não"
					if r.ProntoParaHumano {
						pronto = "**sim**"
					}
					L = append(L, fmt.Sprintf("* **etapa 9 (roteiro)**: `%s` · pronto para humano: %s", r.Estado, pronto))
				}
				L = append(L, "")
			} else {
				L = append(L, "* **ineditismo e modelo de ameaça**: ver o capítulo 'Comprovação'. `COMPROVADO` diz que o PoC rodou no lab e o efeito "+
					"apareceu com o nonce; não diz que é inédito nem que o fornecedor chamaria isto de falha dele. Quem responde isso é a etapa 8.\n")
			}
			saida := ""
			if it.Execucao != nil {
				saida = nucleo.Fim(it.Execucao.Saida, 700)
			}
			L = append(L, "```\n"+saida+"\n```\n")
		}
	}

	L = append(L, "\n## Refutados — e por quem\n")
	var ref []*Item
	for _, it := range e.Itens {
		if strings.HasPrefix(it.Veredito, nucleo.Refutado) && it.Estado == nucleo.ItemAvaliado {
			ref = append(ref, it)
		}
	}
	if len(ref) == 0 {
		L = append(L, "(nenhum ainda)\n")
	} else {
		L = append(L, "| parte | onde | veredito | âncora / motivo |", "|---|---|---|---|")
		if len(ref) > 40 {
			ref = ref[len(ref)-40:]
		}
		for _, it := range ref {
			mot := it.Ancora
			if mot == "" {
				mot = it.PorQue
			}
			L = append(L, fmt.Sprintf("| %s | `%s` | %s | %s |", esc(it.Parte), esc(nucleo.Corte(it.Hipotese.Onde, 46)), it.Veredito, esc(nucleo.Corte(mot, 90))))
		}
	}

	L = append(L, "\n## Indisponíveis — ausência de avaliação, não resultado\n")
	var ind []*Item
	for _, it := range e.Itens {
		if it.Veredito == nucleo.Indisponivel || it.Veredito == nucleo.Invalido || it.Estado == nucleo.ItemIndisponivel {
			ind = append(ind, it)
		}
	}
	if len(ind) == 0 {
		L = append(L, "(nenhum)\n")
	} else {
		L = append(L, "| parte | o que faltou |", "|---|---|")
		if len(ind) > 30 {
			ind = ind[len(ind)-30:]
		}
		for _, it := range ind {
			pq := it.PorQue
			if pq == "" {
				pq = it.Veredito
			}
			L = append(L, fmt.Sprintf("| %s | %s |", esc(it.Parte), esc(nucleo.Corte(pq, 110))))
		}
	}

	L = append(L, "\n## O que foi tentado em cada parte\n", "Serve para a próxima rodada não repetir a pergunta.\n",
		"| parte | ciclos | hipóteses | arquivos vistos | restam |", "|---|---|---|---|---|")
	var ks []string
	for k := range e.PorParte {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	for _, k := range ks {
		pp := e.PorParte[k]
		rest := "?"
		if pp.Restam != nil {
			rest = fmt.Sprint(*pp.Restam)
		}
		L = append(L, fmt.Sprintf("| %s | %d | %d | %d | %s |", esc(k), pp.Ciclos, pp.Hipoteses, pp.ArquivosVistos, rest))
	}
	for i, x := range []any{e.Comprovacao, e.Reproducao} {
		titulo := []string{"Comprovação (etapa 8)", "Roteiro de reprodução (etapa 9)"}[i]
		switch c := x.(type) {
		case Capitulo:
			L = append(L, c.Markdown())
		case map[string]string:
			L = append(L, fmt.Sprintf("\n## %s\n\n* estado: **%s** — %s\n", titulo, c["estado"], c["por_que"]))
		}
	}
	L = append(L, fmt.Sprintf("\n---\n\n*Atualizado em %s. O laudo é reescrito a cada ciclo, e o silêncio de um capítulo nunca significa 'não há'.*\n",
		time.Now().Format("2006-01-02T15:04:05")))
	return strings.Join(L, "\n")
}
