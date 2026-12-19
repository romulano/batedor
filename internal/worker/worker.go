// Package worker executa os jobs da fila. É o único processo do Batedor que cria containers, e
// só pelo proxy-docker.
package worker

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"

	"batedor/internal/config"
	"batedor/internal/docker"
	"batedor/internal/estados"
	"batedor/internal/fila"
	"batedor/internal/store"
	"batedor/internal/versao"
)

// Executor roda um tipo de job e devolve o resultado (gravado em job.resultado_json).
type Executor func(ctx context.Context, w *Worker, j *fila.Job) (any, error)

type Worker struct {
	Cfg      config.Worker
	DB       *sql.DB
	Docker   *docker.Cliente
	Log      *slog.Logger
	HTTP     *http.Client
	tipos    map[string]Executor
	jobAtual atomic.Int64
	llm      motorLLM
}

func Novo(cfg config.Worker, db *sql.DB, log *slog.Logger) (*Worker, error) {
	cli, err := docker.Novo(cfg.DockerURL)
	if err != nil {
		return nil, err
	}
	w := &Worker{Cfg: cfg, DB: db, Docker: cli, Log: log, HTTP: &http.Client{Timeout: 10 * time.Second}}
	w.tipos = map[string]Executor{
		"diagnostico":         Diagnostico,
		"sondar_alfred":       SondarAlfred,
		"acoplador_adicionar": AcopladorAdicionar,
		"acoplador_testar":    AcopladorTestar,
		"mapa":                Mapa,
		"mapa_retro_todas":    MapaRetroTodas,
		"lab_preparar":        LabPreparar,
		"lab_controle":        LabControle,
		"lab_estabilidade":    LabEstabilidade,
		"lab_poc":             LabPoC,
		"rodada":              RodadaCaca,
		"rodada_ensaio":       RodadaEnsaio,
		"rodada_comprovar":    RodadaComprovar,
	}
	return w, nil
}

// Verificacao segue a régua do projeto: indisponível não é reprovado.
type Verificacao struct {
	Nome      string            `json:"nome"`
	Resultado estados.Resultado `json:"resultado"`
	Detalhe   string            `json:"detalhe"`
}

func (w *Worker) checarDocker(ctx context.Context) Verificacao {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := w.Docker.Ping(ctx); err != nil {
		return Verificacao{"docker", estados.Indisponivel, err.Error()}
	}
	return Verificacao{"docker", estados.Passou, "proxy e Docker respondendo"}
}

func (w *Worker) checarAlfred(ctx context.Context) Verificacao {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, w.Cfg.AlfredURL+"/healthz", nil)
	if err != nil {
		return Verificacao{"alfred", estados.Indisponivel, err.Error()}
	}
	resp, err := w.HTTP.Do(req)
	if err != nil {
		return Verificacao{"alfred", estados.Indisponivel, err.Error()}
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Verificacao{"alfred", estados.Indisponivel, fmt.Sprintf("/healthz respondeu %d", resp.StatusCode)}
	}
	return Verificacao{"alfred", estados.Passou, "/healthz ok (a prova com chamada real é o job sondar_alfred)"}
}

func (w *Worker) pulso(ctx context.Context) {
	estado := map[string]any{
		"docker":    w.checarDocker(ctx),
		"alfred":    w.checarAlfred(ctx),
		"job_atual": w.jobAtual.Load(),
	}
	if err := store.RegistrarComponente(ctx, w.DB, w.Cfg.Nome, "worker", versao.Versao, estado); err != nil {
		w.Log.Error("registrar pulso", "erro", err)
	}
}

// Rodar processa a fila até o contexto acabar. Job em andamento recebe o cancelamento do
// contexto; o que ficou "rodando" de uma vida anterior deste worker vira "interrompido".
func (w *Worker) Rodar(ctx context.Context) error {
	if n, err := fila.Interromper(ctx, w.DB, w.Cfg.Nome); err != nil {
		return err
	} else if n > 0 {
		w.Log.Warn("jobs marcados como interrompidos", "quantos", n)
	}
	if n, err := interromperRodadas(ctx, w.DB); err == nil && n > 0 {
		w.Log.Warn("rodadas marcadas como interrompidas", "quantas", n)
	}
	w.Log.Info("worker no ar", "nome", w.Cfg.Nome, "docker", w.Cfg.DockerURL, "alfred", w.Cfg.AlfredURL)
	w.pulso(ctx)
	// O pulso bate à parte: um job (uma rodada) ocupa o worker por horas, e o site não pode
	// mostrá-lo como parado enquanto trabalha.
	go func() {
		t := time.NewTicker(w.Cfg.Pulso)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				w.pulso(ctx)
			}
		}
	}()
	tique := time.NewTicker(w.Cfg.Intervalo)
	defer tique.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tique.C:
		}
		for {
			j, err := fila.Pegar(ctx, w.DB, w.Cfg.Nome)
			if err != nil {
				w.Log.Error("pegar job", "erro", err)
				break
			}
			if j == nil {
				break
			}
			w.executar(ctx, j)
			if ctx.Err() != nil {
				return nil
			}
		}
	}
}

func (w *Worker) executar(ctx context.Context, j *fila.Job) {
	w.jobAtual.Store(j.ID)
	defer w.jobAtual.Store(0)
	log := w.Log.With("job", j.ID, "tipo", j.Tipo)
	exec, ok := w.tipos[j.Tipo]
	if !ok {
		log.Error("tipo de job desconhecido")
		_ = fila.Falhar(ctx, w.DB, j.ID, "tipo de job desconhecido: "+j.Tipo)
		return
	}
	log.Info("job iniciado")
	_ = fila.RegistrarEvento(ctx, w.DB, &j.ID, "info", "job iniciado por "+w.Cfg.Nome, nil)
	resultado, err := exec(ctx, w, j)
	fim := context.WithoutCancel(ctx)
	if err != nil {
		log.Error("job falhou", "erro", err)
		_ = fila.RegistrarEvento(fim, w.DB, &j.ID, "erro", err.Error(), nil)
		_ = fila.Falhar(fim, w.DB, j.ID, err.Error())
		return
	}
	if err := fila.Concluir(fim, w.DB, j.ID, resultado); err != nil {
		log.Error("gravar resultado", "erro", err)
		return
	}
	_ = fila.RegistrarEvento(fim, w.DB, &j.ID, "info", "job concluído", nil)
	log.Info("job concluído")
}

func (w *Worker) evento(ctx context.Context, j *fila.Job, v Verificacao) {
	nivel := "info"
	if v.Resultado != estados.Passou {
		nivel = "aviso"
	}
	b, _ := json.Marshal(v)
	_ = fila.RegistrarEvento(ctx, w.DB, &j.ID, nivel, v.Nome+": "+string(v.Resultado), json.RawMessage(b))
}
