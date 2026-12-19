package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"batedor/internal/store"
)

// relógio de teste: Dormir só avança o tempo e anota.
type relogioFalso struct {
	mu    sync.Mutex
	t     time.Time
	sonos []time.Duration
}

func novoRelogio() *relogioFalso {
	return &relogioFalso{t: time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)}
}

func (r *relogioFalso) Agora() time.Time { r.mu.Lock(); defer r.mu.Unlock(); return r.t }

func (r *relogioFalso) Dormir(ctx context.Context, d time.Duration) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sonos = append(r.sonos, d)
	r.t = r.t.Add(d)
	return ctx.Err()
}

const (
	msgLimite      = "502: You've hit your 5-hour limit · resets 4:30pm (America/Sao_Paulo)"
	msgRecusa      = "502: API Error: Mythos 5.2's safeguards flagged this message. Our intentionally broad safeguards ... Details: `[cyber]`"
	msgInexistente = "502: There's an issue with the selected model (mythos). It may not exist or you may not have access to it."
)

// dublê do Chamador: comportamento por modelo; "limite:N" = limite nas N primeiras chamadas.
type chamadorFalso struct {
	mu       sync.Mutex
	comp     map[string]string
	limiteN  map[string]int
	chamados []string
	rel      Relogio
}

func (c *chamadorFalso) Chamar(ctx context.Context, casa, papel string, p Pedido) (*Resposta, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.chamados = append(c.chamados, p.Modelo)
	agora := time.Now()
	if c.rel != nil {
		agora = c.rel.Agora()
	}
	if n, ok := c.limiteN[p.Modelo]; ok && n > 0 {
		c.limiteN[p.Modelo] = n - 1
		return nil, Classificar(msgLimite, agora)
	}
	switch c.comp[p.Modelo] {
	case "limite":
		return nil, Classificar(msgLimite, agora)
	case "recusa":
		return nil, Classificar(msgRecusa, agora)
	case "recusa_texto":
		return nil, &Erro{Classe: Recusa, Msg: "recusa no texto: I can't help with that request."}
	case "inexistente":
		return nil, Classificar(msgInexistente, agora)
	case "erro":
		return nil, &Erro{Classe: Fatal, Msg: "desisti após 3 tentativa(s): rede"}
	}
	return &Resposta{Texto: fmt.Sprintf(`{"ok": true, "modelo": %q}`, p.Modelo), ModeloUsado: p.Modelo}, nil
}

func roteadorDeTeste(t *testing.T, modo string, comp map[string]string, ajustar func(*Politica)) (*Roteador, *chamadorFalso, *relogioFalso) {
	t.Helper()
	pol := PoliticaMista()
	pol.Modo = modo
	pol.Semente = 7
	if ajustar != nil {
		ajustar(&pol)
	}
	rel := novoRelogio()
	ch := &chamadorFalso{comp: comp, limiteN: map[string]int{}, rel: rel}
	r, err := NovoRoteador(pol, ch, rel)
	if err != nil {
		t.Fatal(err)
	}
	return r, ch, rel
}

func igualOrdem(t *testing.T, nome string, got []Tentativa, want []Tentativa) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: ordem %v, queria %v", nome, got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("%s: ordem %v, queria %v", nome, got, want)
		}
	}
}

func TestOrdemVetoresDoAntigo(t *testing.T) {
	// papéis sem casa preferida no nível pedido, para isolar a ordem
	semPref := func(p *Politica) {
		p.Papeis["x_forte"] = PapelCfg{Nivel: NivelForte}
		p.Papeis["x_alt"] = PapelCfg{Nivel: NivelAlternativo}
		p.Papeis["x_alt_gpt"] = PapelCfg{Nivel: NivelAlternativo, CasaPreferida: "gpt"}
		p.Papeis["x_simples"] = PapelCfg{Nivel: NivelSimples}
		p.Papeis["x_simples_gpt"] = PapelCfg{Nivel: NivelSimples, CasaPreferida: "gpt"}
	}
	r, _, _ := roteadorDeTeste(t, "claude", nil, semPref)
	igualOrdem(t, "O1", r.Ordem("x_forte", nil), []Tentativa{{"claude", "opus", ""}, {"gpt", "gpt-6.2-astra", ""}, {"claude", "fable", ""}, {"gpt", "gpt-6.2-sol", ""}})
	igualOrdem(t, "O3", r.Ordem("x_simples", nil), []Tentativa{{"claude", "haiku", ""}, {"gpt", "gpt-6-luna", ""}})
	igualOrdem(t, "O4", r.Ordem("x_simples_gpt", nil), []Tentativa{{"gpt", "gpt-6-luna", ""}, {"claude", "haiku", ""}})
	opus := &Alvo{"claude", "opus"}
	igualOrdem(t, "O5", r.Ordem("x_forte", opus), []Tentativa{{"gpt", "gpt-6.2-astra", "outra_casa"}, {"gpt", "gpt-6.2-sol", "outra_casa"}, {"claude", "fable", "mesma_casa"}})
	igualOrdem(t, "O6", r.Ordem("x_alt_gpt", opus), []Tentativa{{"gpt", "gpt-6.2-sol", "outra_casa"}, {"gpt", "gpt-6.2-astra", "outra_casa"}, {"claude", "fable", "mesma_casa"}})
	igualOrdem(t, "O7", r.Ordem("x_alt_gpt", &Alvo{"gpt", "gpt-6.2-sol"}), []Tentativa{{"gpt", "gpt-6.2-astra", "mesma_casa"}, {"claude", "fable", "outra_casa"}, {"claude", "opus", "outra_casa"}})
	igualOrdem(t, "O8", r.Ordem("x_simples", &Alvo{"claude", "haiku"}), []Tentativa{{"gpt", "gpt-6-luna", "outra_casa"}, {"claude", "opus", "mesma_casa"}, {"claude", "fable", "mesma_casa"}})

	r2, _, _ := roteadorDeTeste(t, "gpt", nil, semPref)
	igualOrdem(t, "O2", r2.Ordem("x_forte", nil), []Tentativa{{"gpt", "gpt-6.2-astra", ""}, {"claude", "opus", ""}, {"gpt", "gpt-6.2-sol", ""}, {"claude", "fable", ""}})
}

func TestOrdemUmModeloSo(t *testing.T) {
	ds := "openrouter:deepseek/deepseek-v4.1-flash-1017"
	umSo := func(mesmo bool) func(*Politica) {
		return func(p *Politica) {
			p.Casas = []Casa{{Nome: "deepseek", Modelos: map[string]string{NivelForte: ds, NivelAlternativo: ds, NivelSimples: ds}}}
			p.Modo = "sorteio"
			p.MesmoModelo = mesmo
			for k, v := range p.Papeis {
				v.CasaPreferida = ""
				p.Papeis[k] = v
			}
		}
	}
	r, _, _ := roteadorDeTeste(t, "sorteio", nil, umSo(true))
	r.pol.Modo = "sorteio"
	igualOrdem(t, "O9", r.Ordem("revisor", &Alvo{"deepseek", ds}), []Tentativa{{"deepseek", ds, "mesmo_modelo"}})
	igualOrdem(t, "O10", r.Ordem("hipotese", nil), []Tentativa{{"deepseek", ds, ""}})

	// sem mesmo_modelo, um modelo só não tem quem valide: lista vazia → erro, nunca "sem falha"
	r2, _, _ := roteadorDeTeste(t, "sorteio", nil, umSo(false))
	if _, err := r2.Chat(context.Background(), "revisor", []Mensagem{{"user", "x"}}, &Alvo{"deepseek", ds}); err == nil {
		t.Fatal("mesmo modelo validou o próprio trabalho")
	}
}

func TestMesmoModeloRecusadoComVariosModelos(t *testing.T) {
	pol := PoliticaMista()
	pol.MesmoModelo = true
	if err := pol.Validar(); err == nil {
		t.Fatal("regra 1.1 caiu por configuração")
	}
}

func TestOrdemFixos(t *testing.T) {
	opus := &Alvo{"claude", "opus"}
	r, _, _ := roteadorDeTeste(t, "claude", nil, func(p *Politica) {
		c := p.Papeis["revisor"]
		c.Fixos = []string{"opus", "claude/fable"}
		p.Papeis["revisor"] = c
	})
	// O11: o autor sai da lista fixa; a ordem automática completa sem repetir
	igualOrdem(t, "O11", r.Ordem("revisor", opus), []Tentativa{{"claude", "fable", "mesma_casa"}, {"gpt", "gpt-6.2-astra", "outra_casa"}, {"gpt", "gpt-6.2-sol", "outra_casa"}})

	r2, _, _ := roteadorDeTeste(t, "claude", nil, func(p *Politica) {
		c := p.Papeis["revisor"]
		c.Fixos = []string{"opus"}
		p.Papeis["revisor"] = c
		p.ReservaAutomatica = false
	})
	// O12: lista fixa vazia depois da 1.1 → automático, mesmo sem reserva automática
	igualOrdem(t, "O12", r2.Ordem("revisor", opus), []Tentativa{{"gpt", "gpt-6.2-astra", "outra_casa"}, {"gpt", "gpt-6.2-sol", "outra_casa"}, {"claude", "fable", "mesma_casa"}})
}

var ctx = context.Background()
var msg = []Mensagem{{"user", "pergunta"}}

func TestT1T22SorteioUsaAsDuasCasas(t *testing.T) {
	r, _, _ := roteadorDeTeste(t, "sorteio", nil, nil)
	casas := map[string]int{}
	for i := 0; i < 40; i++ {
		resp, err := r.Chat(ctx, "hipotese", []Mensagem{{"user", fmt.Sprint(i)}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		casas[resp.Casa]++
	}
	if casas["claude"] == 0 || casas["gpt"] == 0 {
		t.Fatalf("sorteio não usou as duas casas: %v", casas)
	}
}

func TestT2ClassificadorUsaModeloSimples(t *testing.T) {
	r, _, _ := roteadorDeTeste(t, "sorteio", nil, nil)
	resp, err := r.Chat(ctx, "classificador", msg, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.ModeloPedido != "haiku" && resp.ModeloPedido != "gpt-6-luna" {
		t.Fatalf("classificador em %s", resp.ModeloPedido)
	}
}

func TestT3QuemFazAHipoteseNaoValida(t *testing.T) {
	r, _, _ := roteadorDeTeste(t, "sorteio", nil, nil)
	for i := 0; i < 10; i++ {
		h, err := r.Chat(ctx, "hipotese", []Mensagem{{"user", fmt.Sprint("h", i)}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		autor := Autoria(h)
		for _, papel := range []string{"revisor", "comprovador", "refutador", "ameaca"} {
			v, err := r.Chat(ctx, papel, []Mensagem{{"user", fmt.Sprint(papel, i)}}, autor)
			if err != nil {
				t.Fatal(err)
			}
			if v.Casa == autor.Casa || NivelDeSeparacao(autor, v) != "forte" {
				t.Fatalf("%s validado na casa do autor (%v → %s/%s)", papel, autor, v.Casa, v.ModeloPedido)
			}
		}
	}
}

func TestT4T5LimiteOutraCasaAssumeEBloqueia(t *testing.T) {
	r, ch, _ := roteadorDeTeste(t, "claude", map[string]string{"opus": "limite"}, nil)
	resp, err := r.Chat(ctx, "hipotese", msg, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Casa != "gpt" || resp.Rota[0].Falha != "limite" {
		t.Fatalf("T4: %+v", resp)
	}
	ch.chamados = nil
	if _, err := r.Chat(ctx, "hipotese", []Mensagem{{"user", "2"}}, nil); err != nil {
		t.Fatal(err)
	}
	for _, m := range ch.chamados {
		if m == "opus" || m == "fable" {
			t.Fatalf("T5: casa bloqueada foi chamada: %v", ch.chamados)
		}
	}
}

func TestT6LimiteNaOutraCasaCaiNaMesmaCasaOutroModelo(t *testing.T) {
	r, _, _ := roteadorDeTeste(t, "sorteio", map[string]string{"gpt-6.2-astra": "limite"}, nil)
	autor := &Alvo{"claude", "opus"}
	resp, err := r.Chat(ctx, "revisor", msg, autor)
	if err != nil {
		t.Fatal(err)
	}
	if resp.ModeloPedido != "fable" || resp.Separacao != "mesma_casa" || NivelDeSeparacao(autor, resp) != "fraco" {
		t.Fatalf("T6: %+v", resp)
	}
}

func TestT7T8RecusaChamaOOutro(t *testing.T) {
	r, _, _ := roteadorDeTeste(t, "claude", map[string]string{"opus": "recusa"}, nil)
	resp, err := r.Chat(ctx, "comprovador", msg, nil)
	if err != nil || resp.Casa != "gpt" || resp.Rota[0].Falha != "recusa" {
		t.Fatalf("T7: %+v %v", resp, err)
	}
	r2, _, _ := roteadorDeTeste(t, "gpt", map[string]string{"gpt-6.2-astra": "recusa_texto"}, nil)
	resp, err = r2.Chat(ctx, "comprovador", msg, nil)
	if err != nil || resp.Casa != "claude" {
		t.Fatalf("T8: %+v %v", resp, err)
	}
}

func TestT9T10ModeloInexistenteFicaFora(t *testing.T) {
	r, ch, _ := roteadorDeTeste(t, "claude", map[string]string{"opus": "inexistente"}, nil)
	resp, err := r.Chat(ctx, "hipotese", msg, nil)
	if err != nil || resp.ModeloPedido != "gpt-6.2-astra" {
		t.Fatalf("T9: %+v %v", resp, err)
	}
	ch.chamados = nil
	if _, err := r.Chat(ctx, "hipotese", []Mensagem{{"user", "2"}}, nil); err != nil {
		t.Fatal(err)
	}
	for _, m := range ch.chamados {
		if m == "opus" {
			t.Fatal("T10: modelo inexistente chamado de novo")
		}
	}
}

func TestT11TodosRecusamSemDormir(t *testing.T) {
	r, _, rel := roteadorDeTeste(t, "claude", map[string]string{"opus": "recusa", "fable": "recusa", "gpt-6.2-astra": "recusa", "gpt-6.2-sol": "recusa"}, nil)
	_, err := r.Chat(ctx, "hipotese", msg, nil)
	if ClasseDe(err) != Recusa {
		t.Fatalf("T11: %v", err)
	}
	if len(rel.sonos) != 0 {
		t.Fatalf("T11: dormiu %v", rel.sonos)
	}
}

func TestT12AsDuasSemCotaDormeEConta(t *testing.T) {
	r, ch, rel := roteadorDeTeste(t, "claude", map[string]string{"fable": "limite", "gpt-6.2-astra": "limite", "gpt-6.2-sol": "limite"}, nil)
	ch.limiteN["opus"] = 2
	resp, err := r.Chat(ctx, "hipotese", msg, nil)
	if err != nil || resp.ModeloPedido != "opus" {
		t.Fatalf("T12: %+v %v", resp, err)
	}
	if len(rel.sonos) != 2 {
		t.Fatalf("T12: dormiu %d vezes", len(rel.sonos))
	}
	var soma time.Duration
	for _, s := range rel.sonos {
		if s > time.Hour || s < time.Minute {
			t.Fatalf("T12: sono fora de [60s, 1h]: %v", s)
		}
		soma += s
	}
	if d := r.TempoEmEspera() - soma; d > 5*time.Second || d < -5*time.Second {
		t.Fatalf("T12: tempo em espera %v, sonos %v", r.TempoEmEspera(), soma)
	}
}

func TestT13TudoSemCotaDesisteDepoisDeSeisEsperas(t *testing.T) {
	r, _, rel := roteadorDeTeste(t, "claude", map[string]string{"opus": "limite", "fable": "limite", "gpt-6.2-astra": "limite", "gpt-6.2-sol": "limite"}, nil)
	_, err := r.Chat(ctx, "hipotese", msg, nil)
	if ClasseDe(err) != Limite {
		t.Fatalf("T13: %v", err)
	}
	if len(rel.sonos) != 6 {
		t.Fatalf("T13: %d sonos", len(rel.sonos))
	}
}

func TestT14aT21CasaPreferida(t *testing.T) {
	for _, modo := range []string{"sorteio", "alternado", "claude"} {
		r, _, _ := roteadorDeTeste(t, modo, nil, nil)
		for i := 0; i < 12; i++ {
			resp, err := r.Chat(ctx, "classificador", []Mensagem{{"user", fmt.Sprint(i)}}, nil)
			if err != nil || resp.Casa != "gpt" {
				t.Fatalf("T14 (%s): %+v %v", modo, resp, err)
			}
		}
	}
	r, _, _ := roteadorDeTeste(t, "sorteio", nil, nil)
	resp, _ := r.Chat(ctx, "juiz_lab", msg, &Alvo{"claude", "opus"})
	if resp.Casa != "gpt" || resp.Separacao != "outra_casa" {
		t.Fatalf("T16: %+v", resp)
	}
	resp, _ = r.Chat(ctx, "juiz_lab", msg, &Alvo{"gpt", "gpt-6.2-sol"})
	if resp.ModeloPedido != "gpt-6.2-astra" || resp.Separacao != "mesma_casa" {
		t.Fatalf("T17: %+v", resp)
	}
	r, _, _ = roteadorDeTeste(t, "sorteio", map[string]string{"gpt-6-luna": "recusa"}, nil)
	resp, _ = r.Chat(ctx, "classificador", msg, nil)
	if resp.Casa != "claude" || resp.ModeloPedido != "haiku" || resp.Rota[0].Falha != "recusa" {
		t.Fatalf("T18: %+v", resp)
	}
	r, _, _ = roteadorDeTeste(t, "sorteio", map[string]string{"gpt-6.2-sol": "recusa", "gpt-6.2-astra": "recusa"}, nil)
	resp, _ = r.Chat(ctx, "juiz_lab", msg, &Alvo{"claude", "opus"})
	if resp.Casa != "claude" || resp.ModeloPedido != "fable" {
		t.Fatalf("T20: %+v", resp)
	}
	r, _, _ = roteadorDeTeste(t, "sorteio", map[string]string{"gpt-6-luna": "limite"}, nil)
	resp, _ = r.Chat(ctx, "classificador", msg, nil)
	if resp.Casa != "claude" {
		t.Fatalf("T21: %+v", resp)
	}
}

func TestT24CasaPreferidaInexistente(t *testing.T) {
	pol := PoliticaMista()
	c := pol.Papeis["classificador"]
	c.CasaPreferida = "gemini"
	pol.Papeis["classificador"] = c
	if pol.Validar() == nil {
		t.Fatal("casa preferida inexistente aceita")
	}
}

func TestFixosDoAlfredConf(t *testing.T) {
	// C5/C6: lista fixa em ordem; limite no primeiro leva ao segundo
	r, ch, _ := roteadorDeTeste(t, "sorteio", nil, func(p *Politica) {
		c := p.Papeis["hipotese"]
		c.Fixos = []string{"gpt/gpt-6.2-sol", "opus"}
		p.Papeis["hipotese"] = c
	})
	resp, _ := r.Chat(ctx, "hipotese", msg, nil)
	if resp.Casa != "gpt" || resp.ModeloPedido != "gpt-6.2-sol" || len(ch.chamados) != 1 {
		t.Fatalf("C5: %+v %v", resp, ch.chamados)
	}
	r, ch, _ = roteadorDeTeste(t, "sorteio", map[string]string{"gpt-6.2-sol": "limite"}, func(p *Politica) {
		c := p.Papeis["hipotese"]
		c.Fixos = []string{"gpt/gpt-6.2-sol", "opus"}
		p.Papeis["hipotese"] = c
	})
	resp, _ = r.Chat(ctx, "hipotese", msg, nil)
	if resp.ModeloPedido != "opus" || fmt.Sprint(ch.chamados) != "[gpt-6.2-sol opus]" {
		t.Fatalf("C6: %+v %v", resp, ch.chamados)
	}
	// C9/C10: recusa no fixo → reserva automática; sem reserva → erro
	r, ch, _ = roteadorDeTeste(t, "sorteio", map[string]string{"gpt-6.2-astra": "recusa"}, func(p *Politica) {
		c := p.Papeis["comprovador"]
		c.Fixos = []string{"gpt/gpt-6.2-astra"}
		p.Papeis["comprovador"] = c
	})
	resp, _ = r.Chat(ctx, "comprovador", msg, nil)
	if ch.chamados[0] != "gpt-6.2-astra" || resp.Casa != "claude" {
		t.Fatalf("C9: %+v %v", resp, ch.chamados)
	}
	r, ch, _ = roteadorDeTeste(t, "sorteio", map[string]string{"gpt-6.2-astra": "recusa"}, func(p *Politica) {
		c := p.Papeis["comprovador"]
		c.Fixos = []string{"gpt/gpt-6.2-astra"}
		p.Papeis["comprovador"] = c
		p.ReservaAutomatica = false
	})
	if _, err := r.Chat(ctx, "comprovador", msg, nil); err == nil || fmt.Sprint(ch.chamados) != "[gpt-6.2-astra]" {
		t.Fatalf("C10: %v %v", err, ch.chamados)
	}
	// C4: modelo desconhecido sem casa = erro de configuração que cita casa/modelo
	pol := PoliticaMista()
	c := pol.Papeis["hipotese"]
	c.Fixos = []string{"gpt-9-inexistente"}
	pol.Papeis["hipotese"] = c
	if err := pol.Validar(); err == nil || !contemTexto(err.Error(), "casa/modelo") {
		t.Fatalf("C4: %v", err)
	}
	// "auto" em lista é erro
	c.Fixos = []string{"opus", "auto"}
	pol.Papeis["hipotese"] = c
	if pol.Validar() == nil {
		t.Fatal("auto em lista aceito")
	}
}

func contemTexto(s, sub string) bool { return strings.Contains(s, sub) }

func TestErroGenericoNaoBloqueiaNemDorme(t *testing.T) {
	r, ch, rel := roteadorDeTeste(t, "claude", map[string]string{"opus": "erro"}, nil)
	resp, err := r.Chat(ctx, "hipotese", msg, nil)
	if err != nil || resp.Casa != "gpt" || len(rel.sonos) != 0 {
		t.Fatalf("%+v %v %v", resp, err, rel.sonos)
	}
	ch.chamados = nil
	_, _ = r.Chat(ctx, "hipotese", []Mensagem{{"user", "2"}}, nil)
	if ch.chamados[0] != "opus" {
		t.Fatalf("erro genérico bloqueou a casa: %v", ch.chamados)
	}
}

func TestAutoriaNuncaVaiAoPedido(t *testing.T) {
	// o Pedido não tem campo para autoria; o cache não pode depender dela
	p := Pedido{Modelo: "opus", Mensagens: msg}
	if ChaveCache(p) != ChaveCache(p) {
		t.Fatal("chave instável")
	}
	var e *Erro
	if errors.As(fmt.Errorf("x"), &e) {
		t.Fatal()
	}
}

// A política padrão é a do dono: um modelo só (DeepSeek pelo OpenRouter, via alfred). Quem valida
// é o mesmo modelo, e isso aparece como "mesmo_modelo" (nunca como outra casa).
func TestPoliticaPadraoUmModeloSo(t *testing.T) {
	pol := PoliticaPadrao()
	if err := pol.Validar(); err != nil {
		t.Fatal(err)
	}
	if pol.modelosDistintos() != 1 || !pol.MesmoModelo || pol.Modo != "openrouter" {
		t.Fatalf("política padrão inesperada: %+v", pol)
	}
	for _, papel := range PapeisConhecidos {
		if pol.Papeis[papel].CasaPreferida != "" {
			t.Fatalf("papel %s aponta para casa que não existe", papel)
		}
	}
	r, err := NovoRoteador(pol, &chamadorFalso{comp: map[string]string{}, limiteN: map[string]int{}, rel: novoRelogio()}, novoRelogio())
	if err != nil {
		t.Fatal(err)
	}
	autor := Alvo{Casa: "openrouter", Modelo: ModeloPadrao}
	igualOrdem(t, "autor", r.Ordem("hipotese", nil), []Tentativa{{"openrouter", ModeloPadrao, ""}})
	igualOrdem(t, "validador", r.Ordem("refutador", &autor), []Tentativa{{"openrouter", ModeloPadrao, "mesmo_modelo"}})
	if b, err := json.Marshal(pol); err != nil {
		t.Fatal(err)
	} else if _, err := LerPolitica(b); err != nil {
		t.Fatalf("a política padrão não volta do JSON: %v", err)
	}
}

func TestSugestoesDeModelo(t *testing.T) {
	ctx := context.Background()
	db, err := store.Abrir(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrar(ctx, db); err != nil {
		t.Fatal(err)
	}
	p := PoliticaPadrao()
	p.Casas = append(p.Casas, Casa{Nome: "outra", Modelos: map[string]string{NivelForte: "modelo-salvo"}})
	p.MesmoModelo = false
	if _, err := SalvarPolitica(ctx, db, p, "teste"); err != nil {
		t.Fatal(err)
	}
	sug, err := SugestoesDeModelo(ctx, db, PoliticaMista())
	if err != nil {
		t.Fatal(err)
	}
	for _, quer := range []string{"opus", "modelo-salvo", ModeloPadrao} {
		if !slices.Contains(sug, quer) {
			t.Errorf("faltou %q em %v", quer, sug)
		}
	}
	if !slices.IsSorted(sug) {
		t.Errorf("fora de ordem: %v", sug)
	}
}
