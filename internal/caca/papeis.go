// Package caca é o ciclo de caça (F5): hipótese → revisor → comprovador ‖ refutador → lab →
// veredito por tabela, com consertos de PoC, memória entre rodadas, relógio e laudo vivo.
//
// A regra que estrutura os papéis (dono, 24/11/2026): "um cria a hipótese, outro diferente tenta
// comprovar para matar ou confirmar". Quem levanta sai de cena. Quem decide recebe os CAMPOS da
// hipótese e o código — nunca a narrativa do autor, nunca a confiança que ele declarou. Os textos
// dos prompts vêm do acoplador; o protocolo (campos, marcadores, separação) é do Batedor.
package caca

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"batedor/internal/acoplador"
	"batedor/internal/lab"
	"batedor/internal/llm"
	"batedor/internal/mapa"
	"batedor/internal/nucleo"
)

// Limites do motor (iguais aos do antigo).
const (
	MaxHipoteses       = 4
	MaxHipotesesCadeia = 3
)

// Hipotese: só os fatos verificáveis. É o que revisor, comprovador e refutador recebem.
type Hipotese struct {
	Onde        string `json:"onde,omitempty"`
	Classe      string `json:"classe,omitempty"`
	Entrada     string `json:"entrada,omitempty"`
	Mecanismo   string `json:"mecanismo,omitempty"`
	Efeito      string `json:"efeito,omitempty"`
	Precondicao string `json:"precondicao,omitempty"`
	ComoTestar  string `json:"como_testar,omitempty"`
}

// texto lê um campo do JSON do modelo como texto (número vira texto; lista e objeto, JSON).
func texto(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64, bool:
		return fmt.Sprint(x)
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// verdade: true do JSON, ou o texto "true" (o modelo às vezes devolve string).
func verdade(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		return strings.EqualFold(strings.TrimSpace(x), "true")
	}
	return false
}

func hipoteseDe(d map[string]any) Hipotese {
	return Hipotese{Onde: texto(d["onde"]), Classe: texto(d["classe"]), Entrada: texto(d["entrada"]),
		Mecanismo: texto(d["mecanismo"]), Efeito: texto(d["efeito"]), Precondicao: texto(d["precondicao"]),
		ComoTestar: texto(d["como_testar"])}
}

// JSON da hipótese como o antigo a mostrava (`json.dumps(..., ensure_ascii=False, indent=1)`).
func (h Hipotese) JSON() string { return jsonIndentado(h) }

func jsonIndentado(v any) string {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.SetIndent("", " ")
	_ = e.Encode(v)
	return strings.TrimRight(b.String(), "\n")
}

// Quem respondeu um papel — vai para o item e o laudo, NUNCA para outro prompt.
type Quem struct {
	Modelo        string   `json:"modelo,omitempty"`
	Casa          string   `json:"casa,omitempty"`
	Separacao     string   `json:"separacao,omitempty"`
	Trocas        []string `json:"trocas,omitempty"`
	Origem        string   `json:"origem,omitempty"`
	Reaproveitado string   `json:"reaproveitado,omitempty"`
}

func quemDe(r *llm.Resposta) *Quem {
	if r == nil {
		return nil
	}
	q := &Quem{Modelo: r.ModeloPedido, Casa: r.Casa, Separacao: r.Separacao}
	if q.Modelo == "" {
		q.Modelo = r.ModeloUsado
	}
	for _, f := range r.Rota {
		q.Trocas = append(q.Trocas, f.Casa+"/"+f.Modelo+":"+f.Falha)
	}
	return q
}

// Papeis faz as perguntas. Os textos vêm do acoplador; o formato da resposta, do Batedor.
type Papeis struct {
	RT  *llm.Roteador
	P   *acoplador.Prompts
	Man *acoplador.Manifesto
}

func (p *Papeis) msgs(chave string, sis map[string]string, ped map[string]string, extraSis ...string) ([]llm.Mensagem, error) {
	s, err := p.P.Montar(chave+".sistema", sis)
	if err != nil {
		return nil, err
	}
	for _, x := range extraSis {
		s += x
	}
	u, err := p.P.Montar(chave+".pedido", ped)
	if err != nil {
		return nil, err
	}
	return []llm.Mensagem{{Role: "system", Content: s}, {Role: "user", Content: u}}, nil
}

// ResultadoHipoteses: as hipóteses aproveitáveis e quem as escreveu.
type ResultadoHipoteses struct {
	Hipoteses []Hipotese
	Resposta  *llm.Resposta
}

func lerHipoteses(d map[string]any, max int) []Hipotese {
	lista, _ := d["hipoteses"].([]any)
	var out []Hipotese
	for i, x := range lista {
		if i >= max {
			break
		}
		m, ok := x.(map[string]any)
		if !ok {
			continue
		}
		h := hipoteseDe(m)
		if h.Entrada == "" || h.Onde == "" {
			continue // sem entrada pública ou sem lugar: não gasta papel caro
		}
		out = append(out, h)
	}
	return out
}

// VarsHipotese: o que o pedido do papel `hipotese` recebe.
type VarsHipotese struct {
	Versao, Tag, Parte, Vocabulario, Conhecidas, Tentado, Mapa, Codigo string
	Arquivos                                                           int
	Passada                                                            int // 0 = primeira leitura desta parte na rodada
}

// NotaDePassada vai ao fim do pedido quando a parte é lida de novo: sem ela a pergunta seria
// idêntica à da passada anterior (e o cache devolveria a mesma resposta).
const NotaDePassada = "\n\nPASSADA %d SOBRE ESTA PARTE: as passadas anteriores já leram este código e o que levantaram está em TENTADO. " +
	"Procure ângulos DIFERENTES (outra classe de falha, outro caminho de entrada, outra combinação de chamadas). " +
	"Se não houver nada novo e concreto, devolva a lista vazia."

// Hipoteses: o agente A sobre um componente (no máximo 4).
func (p *Papeis) Hipoteses(ctx context.Context, v VarsHipotese) (*ResultadoHipoteses, error) {
	ms, err := p.msgs("hipotese", nil, map[string]string{"versao": v.Versao, "tag": v.Tag, "parte": v.Parte,
		"arquivos": fmt.Sprint(v.Arquivos), "vocabulario": v.Vocabulario, "conhecidas": v.Conhecidas,
		"tentado": v.Tentado, "mapa": v.Mapa, "codigo": v.Codigo})
	if err != nil {
		return nil, err
	}
	if v.Passada > 0 && len(ms) > 0 {
		ms[len(ms)-1].Content += fmt.Sprintf(NotaDePassada, v.Passada+1)
	}
	r, d, err := llm.Pedir(ctx, p.RT, "hipotese", ms, llm.Exigencia{Campo: "hipoteses"}, nil, nil)
	if err != nil {
		return nil, err
	}
	return &ResultadoHipoteses{Hipoteses: lerHipoteses(d, MaxHipoteses), Resposta: r}, nil
}

// VarsCadeia: o que o pedido do papel `hipotese` recebe sobre uma cadeia.
type VarsCadeia struct {
	Versao, Tag, Conhecidas, Tentado, Mapa, Codigo string
	Cadeia                                         mapa.Cadeia
}

// HipotesesCadeia: o agente A sobre uma cadeia do grafo (no máximo 3).
func (p *Papeis) HipotesesCadeia(ctx context.Context, v VarsCadeia) (*ResultadoHipoteses, error) {
	var elos []string
	for i, e := range v.Cadeia.Elos {
		l := fmt.Sprintf("%d. %s  (%s:%d)", i+1, e.FQN, e.Arquivo, e.Linha)
		if e.ChamadoEm != nil && *e.ChamadoEm != "" {
			l += "  — chamado em " + *e.ChamadoEm
		}
		elos = append(elos, l)
	}
	ms, err := p.msgs("hipotese_cadeia", nil, map[string]string{"versao": v.Versao, "tag": v.Tag, "id": v.Cadeia.ID,
		"resumo": v.Cadeia.Resumo, "elos": strings.Join(elos, "\n"), "conhecidas": v.Conhecidas, "tentado": v.Tentado,
		"mapa": v.Mapa, "codigo": v.Codigo})
	if err != nil {
		return nil, err
	}
	r, d, err := llm.Pedir(ctx, p.RT, "hipotese", ms, llm.Exigencia{Campo: "hipoteses"}, nil, nil)
	if err != nil {
		return nil, err
	}
	return &ResultadoHipoteses{Hipoteses: lerHipoteses(d, MaxHipotesesCadeia), Resposta: r}, nil
}

// Revisao do agente B. Os campos além de `segue` e `por_que` são os que o prompt do acoplador
// pediu (concreta, do_framework, inedita…), guardados como vieram.
type Revisao map[string]any

func (r Revisao) Segue() bool    { return verdade(r["segue"]) }
func (r Revisao) PorQue() string { return texto(r["por_que"]) }
func revisaoDe(d map[string]any) Revisao {
	out := Revisao{}
	for k, v := range d {
		if strings.HasPrefix(k, "_") {
			continue
		}
		switch v.(type) {
		case bool, string, float64, nil:
			out[k] = v
		}
	}
	out["segue"] = verdade(d["segue"])
	return out
}

// Revisar: o agente B — sem saber quem escreveu, julga só pelos campos e pelo código.
func (p *Papeis) Revisar(ctx context.Context, h Hipotese, codigo, conhecidas string, evitar *llm.Alvo) (Revisao, *llm.Resposta, error) {
	ms, err := p.msgs("revisor", nil, map[string]string{"hipotese": h.JSON(), "conhecidas": conhecidas, "codigo": codigo})
	if err != nil {
		return nil, nil, err
	}
	r, d, err := llm.Pedir(ctx, p.RT, "revisor", ms, llm.Exigencia{Campo: "segue"}, evitar, nil)
	if err != nil {
		return nil, nil, err
	}
	return revisaoDe(d), r, nil
}

// PoC do agente C.
type PoC struct {
	Codigo           string `json:"-"`
	OQueObservar     string `json:"o_que_observar,omitempty"`
	ControlePositivo string `json:"controle_positivo,omitempty"`
	ControleNegativo string `json:"controle_negativo,omitempty"`
	Lab              any    `json:"-"`
	PorQueLab        string `json:"-"`
	Servidor         string `json:"-"`
	Resposta         *llm.Resposta
}

// recuperarCodigo: o código veio num bloco cercado À PARTE e o JSON sem o campo (medido no antigo
// em 17/12/2026). O código é o que o modelo escreveu para ESTE pedido; só vale bloco que começa
// como um PoC desta linguagem.
func recuperarCodigo(campo, linguagem, inicio string) llm.Recuperar {
	rx := regexp.MustCompile("(?s)```" + regexp.QuoteMeta(linguagem) + `\s*\n(.*?)` + "```")
	return func(t string, d map[string]any) map[string]any {
		if s, _ := d[campo].(string); strings.TrimSpace(s) != "" {
			return d
		}
		melhor := ""
		for _, m := range rx.FindAllStringSubmatch(t, -1) {
			if (inicio == "" || strings.Contains(m[1], inicio)) && len(m[1]) > len(melhor) {
				melhor = m[1]
			}
		}
		if melhor != "" {
			d[campo] = strings.TrimSpace(melhor) + "\n"
			d["_codigo_fora_do_json"] = true
		}
		return d
	}
}

func (p *Papeis) campoPoC() string { return p.Man.Lab.LinguagemPoC }

func (p *Papeis) lerPoC(r *llm.Resposta, d map[string]any) *PoC {
	c := &PoC{Codigo: texto(d[p.campoPoC()]), OQueObservar: strings.TrimSpace(texto(d["o_que_observar"])),
		ControlePositivo: strings.TrimSpace(texto(d["controle_positivo"])), ControleNegativo: texto(d["controle_negativo"]),
		Servidor: texto(d["servidor_"+p.campoPoC()]), Resposta: r}
	if l, ok := d["lab"].(map[string]any); ok && len(l) > 0 {
		c.Lab = l
		c.PorQueLab = texto(l["por_que"])
	}
	return c
}

// SistemaComprovador: o bloco de sistema do agente C, com o lab sob medida quando ligado.
func (p *Papeis) sistemaComprovador(nonce string, sobMedida bool, tag string) (string, error) {
	s, err := p.P.Montar("comprovador.sistema", map[string]string{"nonce": nonce})
	if err != nil {
		return "", err
	}
	if sobMedida && p.P.Grupos["sob_medida"] {
		if tag == "" {
			tag = "a tag sob caça"
		}
		x, err := p.P.Montar("comprovador.sob_medida", map[string]string{"catalogo": lab.CatalogoTexto(p.Man), "tag": tag})
		if err != nil {
			return "", err
		}
		s += x
	}
	return s, nil
}

// Comprovar: o agente C escreve o experimento que mata ou confirma a hipótese.
func (p *Papeis) Comprovar(ctx context.Context, h Hipotese, codigo, nonce string, evitar *llm.Alvo, sobMedida bool, tag string) (*PoC, error) {
	sis, err := p.sistemaComprovador(nonce, sobMedida, tag)
	if err != nil {
		return nil, err
	}
	u, err := p.P.Montar("comprovador.pedido", map[string]string{"hipotese": h.JSON(), "nonce": nonce, "codigo": codigo})
	if err != nil {
		return nil, err
	}
	ms := []llm.Mensagem{{Role: "system", Content: sis}, {Role: "user", Content: u}}
	r, d, err := llm.Pedir(ctx, p.RT, "comprovador", ms, llm.Exigencia{Campo: p.campoPoC(), NaoVazio: true}, evitar,
		recuperarCodigo(p.campoPoC(), p.Man.Lab.LinguagemPoC, p.Man.Lab.InicioPoC))
	if err != nil {
		return nil, err
	}
	return p.lerPoC(r, d), nil
}

// VarsConserto: o que o conserto do PoC recebe.
type VarsConserto struct {
	Nonce, PoCAnterior, Saida, Motivo, LabInfo, Codigo, Tag string
	N                                                       int
	SobMedida                                               bool
}

// Consertar: o PoC anterior NÃO MEDIU (INVALIDO/INDISPONIVEL); o agente C reescreve o
// experimento — sem mudar a hipótese, sem forçar o resultado, com nonce novo.
func (p *Papeis) Consertar(ctx context.Context, h Hipotese, v VarsConserto, evitar *llm.Alvo) (*PoC, error) {
	sis, err := p.sistemaComprovador(v.Nonce, v.SobMedida, v.Tag)
	if err != nil {
		return nil, err
	}
	tag := v.Tag
	if tag == "" {
		tag = "sob caça"
	}
	c, err := p.P.Montar("conserto.sistema", map[string]string{"tag": tag})
	if err != nil {
		return nil, err
	}
	labTxt := ""
	if v.LabInfo != "" {
		labTxt = fmt.Sprintf("\nLAB SOB MEDIDA DA TENTATIVA %d: %s\n", v.N, nucleo.Corte(v.LabInfo, 1500))
	}
	saida := v.Saida
	if saida == "" {
		saida = "(sem saída)"
	}
	motivo := v.Motivo
	if motivo == "" {
		motivo = "?"
	}
	u, err := p.P.Montar("conserto.pedido", map[string]string{"hipotese": h.JSON(), "nonce": v.Nonce, "n": fmt.Sprint(v.N),
		"motivo": nucleo.Corte(motivo, 600), "lab": labTxt, "poc": nucleo.Corte(v.PoCAnterior, 24000),
		"saida": nucleo.Fim(saida, 6000), "codigo": v.Codigo})
	if err != nil {
		return nil, err
	}
	ms := []llm.Mensagem{{Role: "system", Content: sis + c}, {Role: "user", Content: u}}
	r, d, err := llm.Pedir(ctx, p.RT, "comprovador", ms, llm.Exigencia{Campo: p.campoPoC(), NaoVazio: true}, evitar,
		recuperarCodigo(p.campoPoC(), p.Man.Lab.LinguagemPoC, p.Man.Lab.InicioPoC))
	if err != nil {
		return nil, err
	}
	return p.lerPoC(r, d), nil
}

// Juizo do juiz do lab sob medida.
type Juizo struct {
	Aprova bool     `json:"aprova"`
	Cortar []string `json:"cortar,omitempty"`
	PorQue string   `json:"por_que,omitempty"`
}

// JulgarLab: OUTRO modelo decide se o lab pedido é necessário para ESTA hipótese.
func (p *Papeis) JulgarLab(ctx context.Context, h Hipotese, spec *lab.Spec, porQue, poc, servidor string, evitar *llm.Alvo) (*Juizo, *llm.Resposta, error) {
	srv := ""
	if servidor != "" {
		srv = fmt.Sprintf("\nO SERVIDOR QUE O LAB VAI SERVIR:\n```%s\n%s\n```\n", p.Man.Lab.LinguagemPoC, nucleo.Corte(servidor, 4000))
	}
	if porQue == "" {
		porQue = "(não justificou)"
	}
	ms, err := p.msgs("juiz_lab", nil, map[string]string{"hipotese": h.JSON(), "pedido": jsonIndentado(spec),
		"por_que": nucleo.Corte(porQue, 1500), "poc": nucleo.Corte(poc, 8000), "servidor": srv})
	if err != nil {
		return nil, nil, err
	}
	r, d, err := llm.Pedir(ctx, p.RT, "juiz_lab", ms, llm.Exigencia{Campo: "aprova"}, evitar, nil)
	if err != nil {
		return nil, nil, err
	}
	j := &Juizo{Aprova: verdade(d["aprova"]), PorQue: texto(d["por_que"])}
	if l, ok := d["cortar"].([]any); ok {
		for _, x := range l {
			j.Cortar = append(j.Cortar, texto(x))
		}
	}
	return j, r, nil
}

// Refutar: o agente D procura no código o motivo de a hipótese estar errada.
func (p *Papeis) Refutar(ctx context.Context, h Hipotese, codigo, conhecidas string, evitar *llm.Alvo) (nucleo.Refutacao, *llm.Resposta, error) {
	ms, err := p.msgs("refutador", nil, map[string]string{"hipotese": h.JSON(), "conhecidas": conhecidas, "codigo": codigo})
	if err != nil {
		return nucleo.Refutacao{}, nil, err
	}
	r, d, err := llm.Pedir(ctx, p.RT, "refutador", ms, llm.Exigencia{Campo: "derrubou"}, evitar, nil)
	if err != nil {
		return nucleo.Refutacao{}, nil, err
	}
	return nucleo.Refutacao{Derrubou: verdade(d["derrubou"]), Como: texto(d["como"]), Ancora: texto(d["ancora"]), PorQue: texto(d["por_que"])}, r, nil
}
