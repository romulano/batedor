package caca

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"sync"

	"batedor/internal/llm"
)

// Duble é um "modelo" roteirizado: responde cada papel sem chamar arauto. Serve ao ENSAIO de
// ponta a ponta (rodada com o lab de verdade e nenhum modelo) e aos testes. Cada hipótese que
// ele levanta diz, em `como_testar`, que controle o comprovador vai escrever:
//
//	positivo → o lab dispara → COMPROVADO
//	negativo → o lab fica quieto → REFUTADO_POR_EXECUCAO
//	corte    → o revisor corta
//	conserto → 1ª tentativa é o controle de harness (INVALIDO), o conserto escreve o positivo
//	refutar  → o lab dispara, mas o refutador derruba com âncora → REFUTADO
//
// Os códigos dos controles são os do acoplador (com __NONCE__), então o lab mede de verdade.
type Duble struct {
	Controles map[string]string // positivo, negativo, harness
	CampoPoC  string            // lab.linguagem_poc
	// VaziasDepoisDe: a partir desta chamada de `hipotese`, não levanta mais nada (0 = nunca).
	VaziasDepoisDe int
	// PedidosComPassada: quantos pedidos de hipótese vieram marcados como passada nova.
	PedidosComPassada int

	mu        sync.Mutex
	chamadas  map[string]int
	tentativa map[string]int
	porArq    map[string]int
}

var (
	reNonceSis = regexp.MustCompile(`EXECUCAO_NONCE: ([0-9a-f]{16})`)
	reNonceAny = regexp.MustCompile(`\b([0-9a-f]{16})\b`)
	reArqCod   = regexp.MustCompile(`(?m)^// ===== (?:elo \d+: \S+\s+\()?([^\s():]+)`)
	reComo     = regexp.MustCompile(`"como_testar": "([a-z]+)"`)
	reOnde     = regexp.MustCompile(`"onde": "([^"]+)"`)
)

// Chamadas por papel (para o resumo do ensaio).
func (d *Duble) Chamadas() map[string]int {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := map[string]int{}
	for k, v := range d.chamadas {
		out[k] = v
	}
	return out
}

func (d *Duble) Chamar(ctx context.Context, casa, papel string, p llm.Pedido) (*llm.Resposta, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	d.mu.Lock()
	if d.chamadas == nil {
		d.chamadas, d.tentativa, d.porArq = map[string]int{}, map[string]int{}, map[string]int{}
	}
	d.chamadas[papel]++
	d.mu.Unlock()
	var sis, ped string
	for _, m := range p.Mensagens {
		if m.Role == "system" {
			sis += m.Content
		} else if m.Role == "user" {
			ped = m.Content
		}
	}
	var out any
	switch papel {
	case "hipotese":
		d.mu.Lock()
		vazia := d.VaziasDepoisDe > 0 && d.chamadas["hipotese"] > d.VaziasDepoisDe
		if strings.Contains(ped, "PASSADA ") {
			d.PedidosComPassada++
		}
		d.mu.Unlock()
		if vazia {
			out = map[string]any{"hipoteses": []any{}}
		} else {
			out = map[string]any{"hipoteses": d.hipoteses(ped)}
		}
	case "revisor":
		corte := strings.Contains(ped, `"como_testar": "corte"`)
		out = map[string]any{"concreta": !corte, "do_framework": true, "inedita": true, "segue": !corte,
			"por_que": "dublê: " + map[bool]string{true: "corta", false: "segue para o lab"}[corte]}
	case "refutador":
		if strings.Contains(ped, `"como_testar": "refutar"`) {
			out = map[string]any{"derrubou": true, "como": "guarda_existente", "ancora": "dublê:1", "por_que": "dublê: âncora inventada para o teste"}
		} else {
			out = map[string]any{"derrubou": false, "como": "nenhum", "ancora": "", "por_que": "dublê: não derrubou"}
		}
	case "comprovador":
		out = d.poc(sis, ped)
	case "juiz_lab":
		out = map[string]any{"aprova": true, "cortar": []string{}, "por_que": "dublê: aprova"}
	case "ameaca":
		// etapa 8, portão 2: positivo → o fornecedor aceitaria; conserto → responsabilidade da aplicação
		v := "cve_candidata"
		if strings.Contains(ped, `"como_testar": "conserto"`) {
			v = "nao_e_cve"
		}
		out = map[string]any{"experimento_mede_o_alegado": true, "por_que_experimento": "dublê: o PoC mede o alvo",
			"uso_documentado": "dublê: uso documentado", "precisa_de_uso_indevido": false, "veredito": v,
			"por_que": "dublê: " + v, "severidade_estimada": "alta", "o_que_falta_para_reportar": "dublê: nada"}
	case "reprodutor":
		out = d.roteiro(sis)
	default:
		out = map[string]any{"ok": true}
	}
	b, _ := json.Marshal(out)
	return &llm.Resposta{Texto: string(b), ModeloUsado: p.Modelo}, nil
}

// hipoteses: o conjunto depende de quantas vezes o MESMO arquivo abriu o lote (não da ordem
// global), para a memória reconhecer a hipótese numa rodada seguinte.
func (d *Duble) hipoteses(ped string) []map[string]string {
	arq := "?"
	if m := reArqCod.FindStringSubmatch(ped); m != nil {
		arq = m[1]
	}
	d.mu.Lock()
	d.porArq[arq]++
	n := d.porArq[arq]
	d.mu.Unlock()
	h := func(linha int, classe, como string) map[string]string {
		return map[string]string{"onde": fmt.Sprintf("%s:%d", arq, linha), "classe": classe,
			"entrada": "dublê: dado do atacante pela API pública", "mecanismo": "dublê: " + como,
			"efeito": "dublê: efeito do controle " + como, "precondicao": "nenhuma", "como_testar": como}
	}
	if n%2 == 1 {
		return []map[string]string{h(10*n+1, "CWE-502", "positivo"), h(10*n+2, "CWE-400", "negativo"),
			h(10*n+3, "CWE-20", "corte"), h(10*n+4, "CWE-502", "conserto")}
	}
	return []map[string]string{h(10*n+1, "CWE-79", "refutar"), h(10*n+2, "CWE-400", "negativo")}
}

// roteiro: etapa 9 — o script independente é o controle positivo com o nonce NOVO da conferência.
func (d *Duble) roteiro(sis string) map[string]any {
	nonce := ""
	if m := reNonceSis.FindStringSubmatch(sis); m != nil {
		nonce = m[1]
	}
	campo := d.CampoPoC
	if campo == "" {
		campo = "poc"
	}
	return map[string]any{"resumo": "dublê: o efeito aparece", "preparo": []string{"dublê: subir o ambiente"},
		"passos": []map[string]any{{"n": 1, "acao": "rodar o script", "comando": "dublê", "esperado": "EFEITO_OBSERVADO com o nonce"}},
		campo:    strings.ReplaceAll(d.Controles["positivo"], "__NONCE__", nonce), "observar": "dublê", "limpar": []string{}}
}

func (d *Duble) poc(sis, ped string) map[string]any {
	nonce := ""
	if m := reNonceSis.FindStringSubmatch(sis); m != nil {
		nonce = m[1]
	} else if m := reNonceAny.FindStringSubmatch(ped); m != nil {
		nonce = m[1]
	}
	como, onde := "negativo", ""
	if m := reComo.FindStringSubmatch(ped); m != nil {
		como = m[1]
	}
	if m := reOnde.FindStringSubmatch(ped); m != nil {
		onde = m[1]
	}
	d.mu.Lock()
	d.tentativa[onde]++
	t := d.tentativa[onde]
	d.mu.Unlock()
	ctl := "negativo"
	switch como {
	case "positivo", "refutar":
		ctl = "positivo"
	case "conserto":
		ctl = "harness"
		if t > 1 {
			ctl = "positivo"
		}
	}
	campo := d.CampoPoC
	if campo == "" {
		campo = "poc"
	}
	return map[string]any{campo: strings.ReplaceAll(d.Controles[ctl], "__NONCE__", nonce),
		"o_que_observar": "dublê: controle " + ctl, "controle_positivo": "dublê", "controle_negativo": "dublê"}
}
