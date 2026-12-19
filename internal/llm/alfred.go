package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Mensagem no formato OpenAI que o alfred aceita.
type Mensagem struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Pedido é uma chamada a um modelo específico. O alfred decide o provedor pelo nome do modelo.
type Pedido struct {
	Modelo     string
	Mensagens  []Mensagem
	MaxTokens  int
	Esforco    string
	JobSeconds int // teto do trabalho no ticket
}

// Resposta de sucesso.
type Resposta struct {
	Texto        string  `json:"texto"`
	ModeloUsado  string  `json:"modelo_usado"`
	MotivoFim    string  `json:"motivo_fim"`
	TokensIn     int     `json:"tokens_in"`
	TokensOut    int     `json:"tokens_out"`
	CustoBackend float64 `json:"custo_backend_usd"`
	Sessao       string  `json:"sessao,omitempty"`
	Ticket       string  `json:"ticket,omitempty"`
	DuracaoMs    int64   `json:"duracao_ms"`
	DoCache      bool    `json:"do_cache,omitempty"`
	Tentativas   int     `json:"tentativas,omitempty"`
	Casa         string  `json:"casa,omitempty"`
	ModeloPedido string  `json:"modelo_pedido,omitempty"`
	Separacao    string  `json:"separacao,omitempty"` // outra_casa | mesma_casa | mesmo_modelo
	Rota         []Falha `json:"rota,omitempty"`      // tentativas que falharam antes desta
	ChaveCache   string  `json:"-"`
}

// Falha de uma tentativa, para o laudo e o diário.
type Falha struct {
	Casa    string `json:"casa"`
	Modelo  string `json:"modelo"`
	Falha   string `json:"falha"`
	Detalhe string `json:"detalhe"`
}

// Alfred é o cliente HTTP. Sempre pede ticket: a chamada responde em até PrazoResposta e,
// se o modelo demorar mais, vira ticket consultado a cada Intervalo.
type Alfred struct {
	Base          string
	Token         string
	HTTP          *http.Client
	PrazoResposta time.Duration // timeout_seconds mandado ao alfred (evita a corrida do antigo)
	Intervalo     time.Duration // polling do ticket
	Relogio       Relogio
	// AoCriarTicket é chamado com o id ANTES do polling (o chamador grava no banco).
	AoCriarTicket func(ctx context.Context, id string)
}

// NovoAlfred com os padrões do Batedor.
func NovoAlfred(base, token string) *Alfred {
	return &Alfred{
		Base:          strings.TrimRight(base, "/"),
		Token:         token,
		HTTP:          &http.Client{},
		PrazoResposta: 45 * time.Second,
		Intervalo:     10 * time.Second,
		Relogio:       RelogioReal{},
	}
}

type corpoErro struct {
	Error struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error"`
}

type corpoTicket struct {
	ID     string `json:"id"`
	Object string `json:"object"`
	Status string `json:"status"`
}

type corpoSucesso struct {
	Model   string `json:"model"`
	Choices []struct {
		Message struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int     `json:"prompt_tokens"`
		CompletionTokens int     `json:"completion_tokens"`
		Cost             float64 `json:"cost"`
	} `json:"usage"`
	Alfred struct {
		CustoUSD float64 `json:"custo_usd"`
		Sessao   string  `json:"sessao"`
	} `json:"alfred"`
}

func (a *Alfred) cabecalhos(r *http.Request) {
	r.Header.Set("Content-Type", "application/json")
	if a.Token != "" {
		r.Header.Set("Authorization", "Bearer "+a.Token)
	}
}

// Chamar faz uma tentativa: POST e, se vier ticket, polling até o fim.
func (a *Alfred) Chamar(ctx context.Context, p Pedido) (*Resposta, error) {
	if len(p.Mensagens) == 0 {
		return nil, novoErro(Fatal, "pedido sem mensagens")
	}
	job := p.JobSeconds
	if job <= 0 {
		job = 1800
	}
	corpo := map[string]any{
		"model":           p.Modelo,
		"messages":        p.Mensagens,
		"agendar":         true,
		"job_seconds":     job,
		"timeout_seconds": int(a.PrazoResposta / time.Second),
		"historico":       false,
	}
	if p.MaxTokens > 0 {
		corpo["max_tokens"] = p.MaxTokens
	}
	if p.Esforco != "" {
		corpo["reasoning_effort"] = p.Esforco
	}
	b, _ := json.Marshal(corpo)
	inicio := a.Relogio.Agora()

	cctx, cancel := context.WithTimeout(ctx, a.PrazoResposta+60*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodPost, a.Base+"/v1/chat/completions", bytes.NewReader(b))
	if err != nil {
		return nil, novoErro(Fatal, "pedido: %v", err)
	}
	a.cabecalhos(req)
	status, dados, err := a.fazer(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, novoErro(Repetivel, "rede: %v", err)
	}
	switch status {
	case http.StatusOK:
		return a.lerSucesso(dados, "", inicio)
	case http.StatusAccepted:
		var t corpoTicket
		if json.Unmarshal(dados, &t) != nil || t.ID == "" {
			return nil, novoErro(Fatal, "alfred devolveu 202 sem id de ticket")
		}
		if a.AoCriarTicket != nil {
			a.AoCriarTicket(ctx, t.ID)
		}
		return a.esperarTicket(ctx, t.ID, time.Duration(job+60)*time.Second, inicio)
	default:
		return nil, a.erroDeStatus(status, dados)
	}
}

func (a *Alfred) fazer(req *http.Request) (int, []byte, error) {
	resp, err := a.HTTP.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	dados, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	return resp.StatusCode, dados, err
}

// erroDeStatus classifica pela mensagem inteira de error.message (o antigo cortava em 200
// caracteres do corpo bruto).
func (a *Alfred) erroDeStatus(status int, dados []byte) *Erro {
	msg := strings.TrimSpace(string(dados))
	var ce corpoErro
	if json.Unmarshal(dados, &ce) == nil && ce.Error.Message != "" {
		msg = ce.Error.Message
	}
	if len(msg) > 2000 {
		msg = msg[:2000]
	}
	completo := fmt.Sprintf("%d: %s", status, msg)
	switch status {
	case 400, 401, 403, 413, 422:
		return &Erro{Classe: Fatal, Msg: completo}
	case 404:
		e := Classificar(completo, a.Relogio.Agora())
		if e.Classe == Repetivel {
			e.Classe = Fatal
		}
		return e
	case 429:
		e := Classificar(completo, a.Relogio.Agora())
		e.Classe = Limite
		return e
	}
	return Classificar(completo, a.Relogio.Agora())
}

func (a *Alfred) esperarTicket(ctx context.Context, id string, teto time.Duration, inicio time.Time) (*Resposta, error) {
	fim := a.Relogio.Agora().Add(teto)
	for {
		if err := a.Relogio.Dormir(ctx, a.Intervalo); err != nil {
			return nil, err
		}
		if a.Relogio.Agora().After(fim) {
			return nil, novoErro(Repetivel, "ticket %s passou do teto de %s", id, teto)
		}
		cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		req, err := http.NewRequestWithContext(cctx, http.MethodGet, a.Base+"/jobs/"+id, nil)
		if err != nil {
			cancel()
			return nil, novoErro(Fatal, "pedido: %v", err)
		}
		a.cabecalhos(req)
		status, dados, err := a.fazer(req)
		cancel()
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			continue // rede oscilou: o ticket continua lá
		}
		switch status {
		case http.StatusAccepted:
			continue
		case http.StatusOK:
			return a.lerSucesso(dados, id, inicio)
		case http.StatusNotFound:
			return nil, &Erro{Classe: Repetivel, Msg: "ticket " + id + " sumiu (alfred reiniciou ou expulsou)", TicketPerdido: true}
		default:
			return nil, a.erroDeStatus(status, dados)
		}
	}
}

func (a *Alfred) lerSucesso(dados []byte, ticket string, inicio time.Time) (*Resposta, error) {
	var c corpoSucesso
	if err := json.Unmarshal(dados, &c); err != nil {
		return nil, novoErro(Repetivel, "resposta do alfred não é JSON: %v", err)
	}
	if len(c.Choices) == 0 {
		return nil, novoErro(Fatal, "resposta sem choices")
	}
	texto := textoDe(c.Choices[0].Message.Content)
	r := &Resposta{
		Texto:        texto,
		ModeloUsado:  c.Model,
		MotivoFim:    c.Choices[0].FinishReason,
		TokensIn:     c.Usage.PromptTokens,
		TokensOut:    c.Usage.CompletionTokens,
		CustoBackend: c.Alfred.CustoUSD,
		Sessao:       c.Alfred.Sessao,
		Ticket:       ticket,
		DuracaoMs:    a.Relogio.Agora().Sub(inicio).Milliseconds(),
	}
	if r.CustoBackend == 0 {
		r.CustoBackend = c.Usage.Cost
	}
	if strings.TrimSpace(texto) == "" {
		return nil, novoErro(Repetivel, "o modelo respondeu sem texto")
	}
	return r, nil
}

// textoDe aceita content como string ou lista de blocos {"type":"text","text":...}.
func textoDe(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocos []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocos) == nil {
		var b strings.Builder
		for _, x := range blocos {
			b.WriteString(x.Text)
		}
		return b.String()
	}
	return ""
}

// Saude consulta GET /healthz (não chama modelo).
func (a *Alfred) Saude(ctx context.Context) (map[string]any, error) {
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, a.Base+"/healthz", nil)
	if err != nil {
		return nil, err
	}
	status, dados, err := a.fazer(req)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("alfred /healthz respondeu %d", status)
	}
	var m map[string]any
	if err := json.Unmarshal(dados, &m); err != nil {
		return nil, err
	}
	return m, nil
}

// Relogio permite congelar o tempo nos testes (o sono por limite é medido para o relógio da caça).
type Relogio interface {
	Agora() time.Time
	Dormir(ctx context.Context, d time.Duration) error
}

// RelogioReal usa o tempo de parede.
type RelogioReal struct{}

func (RelogioReal) Agora() time.Time { return time.Now() }

func (RelogioReal) Dormir(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
