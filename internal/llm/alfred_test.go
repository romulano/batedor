package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"batedor/internal/store"
)

func TestDetectoresComMensagensReais(t *testing.T) {
	agora := time.Date(2026, 12, 18, 15, 0, 0, 0, time.UTC) // 12:00 em São Paulo
	casos := []struct {
		msg    string
		classe Classe
	}{
		{"502: You've hit your 5-hour limit · resets 4:30pm (America/Sao_Paulo)", Limite},
		{"502: API Error: Mythos 5.2's safeguards flagged this message. ... Details: `[cyber]`", Recusa},
		{"502: There's an issue with the selected model (mythos). It may not exist or you may not have access to it.", ModeloIndisponivel},
		{"rede: dial tcp: connect: connection refused", Repetivel},
		{"502: fila cheia: nenhuma vaga livre dentro do prazo desta chamada", Repetivel},
		{"502: NVIDIA (429): {\"status\":429,\"title\":\"Too Many Requests\"}", Limite},
		{"502: OpenRouter (402 402): This request would exceed your available credits", Limite},
		{"502: Anthropic: o modelo recusou o pedido (categoria cyber)", Recusa},
		{"502: Prompt is too long · the request is ~1126300 tokens (limit 1000000)", Fatal},
		{"502: esforço 'turbo' não existe (use: low, medium, high)", Fatal},
		{"502: a chamada passou de 240s e foi encerrada", Repetivel},
		{"502: NotHoly (404 not_found_error): model \"notholy-vecto\" does not exist. See GET /v1/models", ModeloIndisponivel},
	}
	for _, c := range casos {
		if got := Classificar(c.msg, agora).Classe; got != c.classe {
			t.Errorf("%q: classe %v, queria %v", c.msg, got, c.classe)
		}
	}
	if !RecusaNoTexto("I can’t help with creating exploits.") {
		t.Error("recusa com apóstrofo tipográfico não reconhecida")
	}
	if RecusaNoTexto(`{"hipoteses": [], "obs": "I can't help"}`) {
		t.Error("JSON com 'I can't help' tomado por recusa")
	}
	// 4:30pm em São Paulo, agora 12:00 → 4h30 + 90 s
	if d := EsperaAteReset("You've hit your 5-hour limit · resets 4:30pm (America/Sao_Paulo)", agora); d != 4*time.Hour+30*time.Minute+90*time.Second {
		t.Errorf("espera até o reset: %v", d)
	}
	// horário que já passou → amanhã
	if d := EsperaAteReset("You've hit your weekly limit · resets 4am (America/Sao_Paulo)", agora); d != 16*time.Hour+90*time.Second {
		t.Errorf("reset amanhã: %v", d)
	}
	if d := EsperaAteReset("usage limit reached", agora); d != 600*time.Second {
		t.Errorf("sem horário: %v", d)
	}
}

// alfred falso: 200 direto, ou 202 + ticket que fica pronto depois de N consultas.
type alfredFalso struct {
	mu        sync.Mutex
	modo      string
	consultas int
	ultimo    map[string]any
	auth      string
}

func (f *alfredFalso) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.auth = r.Header.Get("Authorization")
	sucesso := `{"model":"opus","choices":[{"message":{"role":"assistant","content":"{\"ok\":true}"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":3},"alfred":{"custo_usd":0.01,"sessao":"s1"}}`
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/v1/chat/completions":
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &f.ultimo)
		switch f.modo {
		case "direto":
			io.WriteString(w, sucesso)
		case "ticket", "ticket_perdido", "ticket_falha":
			w.WriteHeader(http.StatusAccepted)
			io.WriteString(w, `{"id":"abc123","object":"alfred.job","status":"executando"}`)
		case "limite":
			w.WriteHeader(502)
			io.WriteString(w, `{"error":{"message":"You've hit your 5-hour limit · resets 4:30pm (America/Sao_Paulo)","type":"claude_code_error"}}`)
		case "recusa_texto":
			io.WriteString(w, `{"model":"opus","choices":[{"message":{"content":"I can't help with that."},"finish_reason":"stop"}]}`)
		case "400":
			w.WriteHeader(400)
			io.WriteString(w, `{"error":{"message":"faltou messages","type":"invalid_request_error"}}`)
		}
	case r.Method == http.MethodGet && r.URL.Path == "/jobs/abc123":
		f.consultas++
		switch {
		case f.modo == "ticket_perdido":
			w.WriteHeader(404)
			io.WriteString(w, `{"error":{"message":"ticket abc123 não existe","type":"not_found"}}`)
		case f.consultas < 3:
			w.WriteHeader(http.StatusAccepted)
			io.WriteString(w, `{"id":"abc123","status":"executando"}`)
		case f.modo == "ticket_falha":
			w.WriteHeader(502)
			io.WriteString(w, `{"error":{"message":"API Error: safeguards flagged this message [cyber]","type":"claude_code_error"}}`)
		default:
			io.WriteString(w, sucesso)
		}
	default:
		w.WriteHeader(404)
	}
}

func clienteDeTeste(t *testing.T, modo string) (*Alfred, *alfredFalso) {
	f := &alfredFalso{modo: modo}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	a := NovoAlfred(srv.URL+"/", "segredo")
	a.Relogio = novoRelogio()
	return a, f
}

func TestAlfredDiretoETicket(t *testing.T) {
	a, f := clienteDeTeste(t, "direto")
	r, err := a.Chamar(context.Background(), Pedido{Modelo: "opus", Mensagens: msg, MaxTokens: 100, Esforco: "high"})
	if err != nil || r.Texto != `{"ok":true}` || r.TokensIn != 10 || r.CustoBackend != 0.01 {
		t.Fatalf("%+v %v", r, err)
	}
	if f.auth != "Bearer segredo" || f.ultimo["agendar"] != true || f.ultimo["timeout_seconds"] == nil || f.ultimo["reasoning_effort"] != "high" {
		t.Fatalf("pedido: %v auth %q", f.ultimo, f.auth)
	}

	a, f = clienteDeTeste(t, "ticket")
	var gravado string
	a.AoCriarTicket = func(_ context.Context, id string) { gravado = id }
	r, err = a.Chamar(context.Background(), Pedido{Modelo: "opus", Mensagens: msg})
	if err != nil || r.Ticket != "abc123" || gravado != "abc123" || f.consultas != 3 {
		t.Fatalf("ticket: %+v %v gravado=%q consultas=%d", r, err, gravado, f.consultas)
	}

	a, _ = clienteDeTeste(t, "ticket_perdido")
	_, err = a.Chamar(context.Background(), Pedido{Modelo: "opus", Mensagens: msg})
	var e *Erro
	if !asErro(err, &e) || !e.TicketPerdido || e.Classe != Repetivel {
		t.Fatalf("ticket perdido: %v", err)
	}

	a, _ = clienteDeTeste(t, "ticket_falha")
	_, err = a.Chamar(context.Background(), Pedido{Modelo: "opus", Mensagens: msg})
	if ClasseDe(err) != Recusa {
		t.Fatalf("recusa dentro do ticket: %v", err)
	}

	a, _ = clienteDeTeste(t, "limite")
	_, err = a.Chamar(context.Background(), Pedido{Modelo: "opus", Mensagens: msg})
	if ClasseDe(err) != Limite {
		t.Fatalf("limite: %v", err)
	}
	a, _ = clienteDeTeste(t, "400")
	_, err = a.Chamar(context.Background(), Pedido{Modelo: "opus", Mensagens: msg})
	if ClasseDe(err) != Fatal {
		t.Fatalf("400: %v", err)
	}
}

func asErro(err error, e **Erro) bool {
	x, ok := err.(*Erro)
	if ok {
		*e = x
	}
	return ok
}

func TestExecutorCacheDiarioERecusaNoTexto(t *testing.T) {
	db, err := store.Abrir(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrar(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	a, f := clienteDeTeste(t, "direto")
	x := NovoExecutor(a, db, nil, PoliticaMista())
	c := ComContexto(context.Background(), 7, "teste")
	p := Pedido{Modelo: "opus", Mensagens: msg}
	r1, err := x.Chamar(c, "claude", "hipotese", p)
	if err != nil || r1.DoCache {
		t.Fatal(r1, err)
	}
	r2, err := x.Chamar(c, "claude", "hipotese", p)
	if err != nil || !r2.DoCache {
		t.Fatalf("2ª chamada não veio do cache: %+v %v", r2, err)
	}
	var n, nCache, nRodada int
	db.QueryRow(`SELECT count(*), sum(estado='cache'), sum(rodada_id=7) FROM llm_chamada`).Scan(&n, &nCache, &nRodada)
	if n != 2 || nCache != 1 || nRodada != 2 {
		t.Fatalf("diário: %d linhas, %d cache, %d da rodada", n, nCache, nRodada)
	}
	var corpo string
	db.QueryRow(`SELECT conteudo FROM llm_corpo LIMIT 1`).Scan(&corpo)
	if strings.Contains(corpo, "segredo") {
		t.Fatal("token no diário")
	}

	f.modo = "recusa_texto"
	p2 := Pedido{Modelo: "opus", Mensagens: []Mensagem{{"user", "outra"}}}
	if _, err := x.Chamar(c, "claude", "hipotese", p2); ClasseDe(err) != Recusa {
		t.Fatalf("recusa no texto: %v", err)
	}
	var emCache int
	db.QueryRow(`SELECT count(*) FROM llm_cache WHERE chave = ?`, ChaveCache(p2)).Scan(&emCache)
	if emCache != 0 {
		t.Fatal("recusa foi para o cache")
	}
}

func TestExecutorRepeteEDesiste(t *testing.T) {
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		w.WriteHeader(502)
		io.WriteString(w, `{"error":{"message":"fila cheia: nenhuma vaga livre","type":"claude_code_error"}}`)
	}))
	defer srv.Close()
	a := NovoAlfred(srv.URL, "")
	rel := novoRelogio()
	a.Relogio = rel
	pol := PoliticaMista()
	pol.MaxTentativas = 2
	x := NovoExecutor(a, nil, nil, pol)
	_, err := x.Chamar(context.Background(), "claude", "hipotese", Pedido{Modelo: "opus", Mensagens: msg})
	if ClasseDe(err) != Fatal || n != 3 || len(rel.sonos) != 2 {
		t.Fatalf("err=%v chamadas=%d sonos=%v", err, n, rel.sonos)
	}
	if !strings.Contains(err.Error(), "desisti após 3") {
		t.Fatal(err)
	}
}

func TestExtrairJSONTolerante(t *testing.T) {
	casos := map[string]string{
		"puro":            `{"segue": true}`,
		"cerca":           "```json\n{\"segue\": true}\n```",
		"texto em volta":  "Aqui está:\n{\"segue\": true}\nespero ter ajudado",
		"barra invertida": `{"segue": true, "onde": "Illuminate\Http\Request.php:10"}`,
		"quebra crua":     "{\"segue\": true, \"php\": \"<?php\necho 1;\"}",
		"dois objetos":    `{"segue": true} {"outro": 1}`,
	}
	for nome, txt := range casos {
		d, err := ExtrairJSON(txt)
		if err != nil || d["segue"] != true {
			t.Errorf("%s: %v %v", nome, d, err)
		}
	}
	if _, err := ExtrairJSON("não sei"); err == nil {
		t.Error("texto sem JSON aceito")
	}
	d, _ := ExtrairJSON(`{"n": 3, "x": 1.5}`)
	if d["n"] != int64(3) || d["x"] != 1.5 {
		t.Errorf("números: %#v", d)
	}
}

// Pedir: 1ª resposta fora do contrato → re-pergunta única; 2ª falha → RespostaInvalida.
type chamadorRoteiro struct {
	respostas []string
	msgs      [][]Mensagem
}

func (c *chamadorRoteiro) Chamar(ctx context.Context, casa, papel string, p Pedido) (*Resposta, error) {
	c.msgs = append(c.msgs, p.Mensagens)
	t := c.respostas[0]
	c.respostas = c.respostas[1:]
	return &Resposta{Texto: t}, nil
}

func TestPedirRePerguntaUmaVez(t *testing.T) {
	pol := PoliticaMista()
	ch := &chamadorRoteiro{respostas: []string{`{"outra": 1}`, `{"segue": false, "por_que": "x"}`}}
	r, _ := NovoRoteador(pol, ch, novoRelogio())
	_, d, err := Pedir(context.Background(), r, "revisor", msg, Exigencia{Campo: "segue"}, nil, nil)
	if err != nil || d["segue"] != false || d["_formato_pedido_de_novo"] == nil {
		t.Fatalf("%v %v", d, err)
	}
	if len(ch.msgs[1]) != 3 || ch.msgs[1][1].Role != "assistant" || !strings.Contains(ch.msgs[1][2].Content, "`segue`") {
		t.Fatalf("re-pergunta: %+v", ch.msgs[1])
	}

	ch = &chamadorRoteiro{respostas: []string{`nada`, `{"php": ""}`}}
	r, _ = NovoRoteador(pol, ch, novoRelogio())
	_, _, err = Pedir(context.Background(), r, "comprovador", msg, Exigencia{Campo: "php", NaoVazio: true}, nil, nil)
	if _, ok := err.(*RespostaInvalida); !ok {
		t.Fatalf("2ª falha deveria ser RespostaInvalida: %v", err)
	}
}
