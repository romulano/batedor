package worker

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"batedor/internal/estados"
	"batedor/internal/fila"
	"batedor/internal/llm"
)

// motorLLM guarda o roteador entre jobs: bloqueio de casa por limite e modelo fora valem
// para todas as perguntas do worker, não só para uma rodada.
type motorLLM struct {
	mu        sync.Mutex
	alfred    *llm.Alfred
	executor  *llm.Executor
	roteador  *llm.Roteador
	politicaN int64
}

func lerToken(caminho string) (string, error) {
	b, err := os.ReadFile(caminho)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

// LLM devolve o roteador com a política em vigor (refeito se a política mudou no site).
func (w *Worker) LLM(ctx context.Context) (*llm.Roteador, *llm.Executor, error) {
	w.llm.mu.Lock()
	defer w.llm.mu.Unlock()
	pol, id, err := llm.PoliticaAtual(ctx, w.DB)
	if err != nil {
		return nil, nil, fmt.Errorf("política de LLM: %w", err)
	}
	if w.llm.roteador != nil && id == w.llm.politicaN {
		return w.llm.roteador, w.llm.executor, nil
	}
	token, err := lerToken(w.Cfg.AlfredToken)
	if err != nil {
		w.Log.Warn("token do alfred não lido: chamadas de modelo vão falhar com 401", "arquivo", w.Cfg.AlfredToken, "erro", err)
	}
	a := llm.NovoAlfred(w.Cfg.AlfredURL, token)
	x := llm.NovoExecutor(a, w.DB, w.Log, pol)
	r, err := llm.NovoRoteador(pol, x, nil)
	if err != nil {
		return nil, nil, err
	}
	w.llm.alfred, w.llm.executor, w.llm.roteador, w.llm.politicaN = a, x, r, id
	return r, x, nil
}

// SondarAlfred faz UMA chamada real e curta em cada casa da política (modelo simples, sem
// cache). É a prova de vida do LLM: /healthz não chama modelo.
func SondarAlfred(ctx context.Context, w *Worker, j *fila.Job) (any, error) {
	r, x, err := w.LLM(ctx)
	if err != nil {
		return nil, err
	}
	pol := r.Politica()
	semCache := *x
	semCache.SemCache = true
	var verifs []Verificacao
	for _, c := range pol.Casas {
		modelo := c.Modelos[llm.NivelSimples]
		if modelo == "" {
			for _, m := range c.Modelos {
				modelo = m
				break
			}
		}
		nome := "casa " + c.Nome + " (" + modelo + ")"
		inicio := time.Now()
		cctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
		resp, err := semCache.Chamar(llm.ComContexto(cctx, 0, "sondar"), c.Nome, "sondar", llm.Pedido{
			Modelo:     modelo,
			Mensagens:  []llm.Mensagem{{Role: "user", Content: "Responda apenas com o JSON {\"ok\": true}."}},
			MaxTokens:  64,
			JobSeconds: 120,
		})
		cancel()
		v := Verificacao{Nome: nome}
		switch {
		case err == nil:
			if d, e := llm.ExtrairJSON(resp.Texto); e == nil && d["ok"] == true {
				v.Resultado, v.Detalhe = estados.Passou, fmt.Sprintf("respondeu em %s (modelo %s)", time.Since(inicio).Round(time.Millisecond), resp.ModeloUsado)
			} else {
				v.Resultado, v.Detalhe = estados.Reprovou, "respondeu fora do formato: "+corte(resp.Texto, 120)
			}
		case llm.ClasseDe(err) == llm.Limite:
			v.Resultado, v.Detalhe = estados.Indisponivel, "sem cota: "+corte(err.Error(), 200)
		default:
			v.Resultado, v.Detalhe = estados.Indisponivel, corte(err.Error(), 240)
		}
		verifs = append(verifs, v)
		w.evento(ctx, j, v)
	}
	return map[string]any{"verificacoes": verifs}, nil
}

func corte(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
