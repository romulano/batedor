package llm

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"math/rand"
	"strconv"
	"time"

	"batedor/internal/store"
)

type chaveCtx int

const (
	ctxRodada chaveCtx = iota
	ctxRotulo
)

// ComContexto marca as chamadas feitas com este contexto (vai para o diário).
func ComContexto(ctx context.Context, rodada int64, rotulo string) context.Context {
	ctx = context.WithValue(ctx, ctxRodada, rodada)
	return context.WithValue(ctx, ctxRotulo, rotulo)
}

func doContexto(ctx context.Context) (any, any) {
	var rod, rot any
	if v, ok := ctx.Value(ctxRodada).(int64); ok && v > 0 {
		rod = v
	}
	if v, ok := ctx.Value(ctxRotulo).(string); ok && v != "" {
		rot = v
	}
	return rod, rot
}

// Executor é o Chamador real: repete falhas passageiras com espera, usa o cache, grava o
// diário e reconhece recusa no texto. Uma instância por worker (o semáforo é dela).
type Executor struct {
	Arauto        *Arauto
	DB            *sql.DB // nil = sem cache nem diário (testes)
	Log           *slog.Logger
	Rel           Relogio
	MaxTentativas int
	BackoffBase   time.Duration
	BackoffMax    time.Duration
	SemCache      bool
	sem           chan struct{}
}

// NovoExecutor com os padrões do antigo (backoff 2 s → 90 s).
func NovoExecutor(a *Arauto, db *sql.DB, log *slog.Logger, pol Politica) *Executor {
	if log == nil {
		log = slog.Default()
	}
	conc := pol.Concorrencia
	if conc < 1 {
		conc = 1
	}
	return &Executor{
		Arauto: a, DB: db, Log: log, Rel: a.Relogio,
		MaxTentativas: pol.MaxTentativas,
		BackoffBase:   2 * time.Second,
		BackoffMax:    90 * time.Second,
		sem:           make(chan struct{}, conc),
	}
}

// ChaveCache: sha256 do que define a resposta. A autoria (evitar) nunca entra.
func ChaveCache(p Pedido) string {
	b, _ := json.Marshal(struct {
		Backend   string     `json:"backend"`
		Modelo    string     `json:"modelo"`
		Mensagens []Mensagem `json:"mensagens"`
		MaxTokens int        `json:"max_tokens"`
		Esforco   string     `json:"esforco"`
	}{"arauto", p.Modelo, p.Mensagens, p.MaxTokens, p.Esforco})
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// Chamar implementa Chamador.
func (x *Executor) Chamar(ctx context.Context, casa, papel string, p Pedido) (*Resposta, error) {
	chave := ChaveCache(p)
	if r := x.lerCache(ctx, chave); r != nil {
		x.diario(ctx, "cache", casa, papel, p, r, nil, 0, chave)
		return r, nil
	}
	if x.sem != nil {
		select {
		case x.sem <- struct{}{}:
			defer func() { <-x.sem }()
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	arauto := *x.Arauto
	arauto.AoCriarTicket = func(c context.Context, id string) { x.ticketCriado(c, id, casa, papel, p.Modelo) }

	tent, perdidos := 0, 0
	for {
		r, err := arauto.Chamar(ctx, p)
		if err == nil {
			r.Tentativas = tent
			if r.Ticket != "" {
				x.ticketFim(ctx, r.Ticket, "pronto")
			}
			if RecusaNoTexto(r.Texto) { // recusa que chegou como 200: nunca vai ao cache
				e := &Erro{Classe: Recusa, Msg: "recusa no texto: " + corte(r.Texto, 200)}
				x.diario(ctx, "recusa", casa, papel, p, r, e, tent, chave)
				return nil, e
			}
			if r.TokensIn == 0 {
				r.TokensIn = estimarTokens(p.Mensagens)
			}
			if r.TokensOut == 0 {
				r.TokensOut = max(1, int(float64(len(r.Texto))/3.6))
			}
			r.ChaveCache = chave
			x.gravarCache(ctx, chave, papel, p.Modelo, r)
			x.diario(ctx, "ok", casa, papel, p, r, nil, tent, chave)
			return r, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var e *Erro
		if !errors.As(err, &e) {
			e = &Erro{Classe: Fatal, Msg: err.Error()}
		}
		if e.Classe != Repetivel {
			x.diario(ctx, e.Classe.String(), casa, papel, p, nil, e, tent, chave)
			return nil, e
		}
		if e.TicketPerdido && perdidos < 3 { // não é culpa do modelo: refaz sem contar
			perdidos++
			x.Log.Warn("ticket perdido; refazendo a pergunta", "papel", papel, "modelo", p.Modelo, "erro", e.Msg)
			continue
		}
		tent++
		if tent > x.MaxTentativas {
			final := &Erro{Classe: Fatal, Msg: "desisti após " + strconv.Itoa(tent) + " tentativa(s): " + e.Msg}
			x.diario(ctx, "erro", casa, papel, p, nil, final, tent, chave)
			return nil, final
		}
		espera := x.BackoffBase << (tent - 1)
		if espera > x.BackoffMax || espera <= 0 {
			espera = x.BackoffMax
		}
		espera += time.Duration(rand.Int63n(int64(espera)/4 + 1))
		x.Log.Info("falha passageira; repetindo", "papel", papel, "modelo", p.Modelo, "tentativa", tent, "espera", espera.String(), "erro", corte(e.Msg, 200))
		if err := x.Rel.Dormir(ctx, espera); err != nil {
			return nil, err
		}
	}
}

func corte(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

func estimarTokens(m []Mensagem) int {
	t := 0
	for _, x := range m {
		t += len(x.Content)
	}
	return max(1, int(float64(t)/3.6))
}

func (x *Executor) lerCache(ctx context.Context, chave string) *Resposta {
	if x.DB == nil || x.SemCache {
		return nil
	}
	var bruto string
	if err := x.DB.QueryRowContext(ctx, `SELECT resposta FROM llm_cache WHERE chave = ?`, chave).Scan(&bruto); err != nil {
		return nil
	}
	var r Resposta
	if json.Unmarshal([]byte(bruto), &r) != nil {
		return nil
	}
	if RecusaNoTexto(r.Texto) { // recusa velha no cache é ignorada
		return nil
	}
	r.DoCache = true
	r.ChaveCache = chave
	return &r
}

func (x *Executor) gravarCache(ctx context.Context, chave, papel, modelo string, r *Resposta) {
	if x.DB == nil {
		return
	}
	b, _ := json.Marshal(r)
	if _, err := x.DB.ExecContext(ctx, `INSERT OR REPLACE INTO llm_cache (chave, papel, modelo, resposta, criado_em) VALUES (?, ?, ?, ?, ?)`,
		chave, papel, modelo, string(b), store.Agora()); err != nil {
		x.Log.Warn("cache do LLM não gravou", "erro", err)
	}
}

func (x *Executor) ticketCriado(ctx context.Context, id, casa, papel, modelo string) {
	if x.DB == nil {
		return
	}
	rod, _ := doContexto(ctx)
	if _, err := x.DB.ExecContext(context.WithoutCancel(ctx), `INSERT OR REPLACE INTO llm_ticket (id, papel, casa, modelo, rodada_id, estado, criado_em) VALUES (?, ?, ?, ?, ?, 'em_voo', ?)`,
		id, papel, casa, modelo, rod, store.Agora()); err != nil {
		x.Log.Warn("ticket não gravou", "erro", err)
	}
}

func (x *Executor) ticketFim(ctx context.Context, id, estado string) {
	if x.DB == nil {
		return
	}
	_, _ = x.DB.ExecContext(context.WithoutCancel(ctx), `UPDATE llm_ticket SET estado = ?, terminado_em = ? WHERE id = ?`, estado, store.Agora(), id)
}

// diario grava uma linha por chamada. Falha de registro nunca derruba a rodada.
// Nunca entram: token, cabeçalhos, configuração do arauto.
func (x *Executor) diario(ctx context.Context, estado, casa, papel string, p Pedido, r *Resposta, e *Erro, tent int, chave string) {
	if x.DB == nil {
		return
	}
	ctx = context.WithoutCancel(ctx)
	rod, rot := doContexto(ctx)
	corpo := map[string]any{"mensagens": p.Mensagens, "params": map[string]any{"modelo": p.Modelo, "max_tokens": p.MaxTokens, "esforco": p.Esforco}}
	var modeloUsado, motivo, ticket, erro any
	var tin, tout int
	var custo float64
	var dur int64
	if r != nil {
		corpo["resposta"] = r.Texto
		modeloUsado, motivo = r.ModeloUsado, r.MotivoFim
		if r.Ticket != "" {
			ticket = r.Ticket
		}
		tin, tout, dur = r.TokensIn, r.TokensOut, r.DuracaoMs
		if estado == "ok" {
			custo = r.CustoBackend
		}
	}
	if e != nil {
		erro = corte(e.Msg, 2000)
	}
	b, _ := json.Marshal(corpo)
	s := sha256.Sum256(b)
	sha := hex.EncodeToString(s[:])
	if _, err := x.DB.ExecContext(ctx, `INSERT OR IGNORE INTO llm_corpo (sha, conteudo) VALUES (?, ?)`, sha, string(b)); err != nil {
		x.Log.Warn("diário do LLM não gravou o corpo", "erro", err)
		return
	}
	if _, err := x.DB.ExecContext(ctx, `INSERT INTO llm_chamada
		(quando, estado, papel, casa, modelo_pedido, modelo_usado, tokens_in, tokens_out, custo_backend_usd,
		 duracao_ms, motivo_fim, ticket, tentativas, erro, chave_cache, corpo_sha, rodada_id, rotulo)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		store.Agora(), estado, papel, casa, p.Modelo, modeloUsado, tin, tout, custo, dur, motivo, ticket, tent, erro, chave, sha, rod, rot); err != nil {
		x.Log.Warn("diário do LLM não gravou", "erro", err)
	}
}
