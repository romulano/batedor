// Package fila é a fila de jobs no SQLite. É o único canal entre a web (que não tem Docker) e o
// worker (que tem, pelo proxy): a web enfileira, o worker pega, executa e grava o resultado.
package fila

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"batedor/internal/store"
)

const (
	Pendente     = "pendente"
	Rodando      = "rodando"
	Concluido    = "concluido"
	Erro         = "erro"
	Interrompido = "interrompido"
)

type Job struct {
	ID          int64           `json:"id"`
	Tipo        string          `json:"tipo"`
	Parametros  json.RawMessage `json:"parametros"`
	Estado      string          `json:"estado"`
	Resultado   json.RawMessage `json:"resultado,omitempty"`
	Erro        string          `json:"erro,omitempty"`
	Worker      string          `json:"worker,omitempty"`
	CriadoEm    time.Time       `json:"criado_em"`
	IniciadoEm  *time.Time      `json:"iniciado_em,omitempty"`
	TerminadoEm *time.Time      `json:"terminado_em,omitempty"`
}

type Evento struct {
	ID       int64           `json:"id"`
	JobID    *int64          `json:"job_id,omitempty"`
	Nivel    string          `json:"nivel"`
	Mensagem string          `json:"mensagem"`
	Dados    json.RawMessage `json:"dados,omitempty"`
	CriadoEm time.Time       `json:"criado_em"`
}

const colunas = `id, tipo, parametros_json, estado, resultado_json, erro, worker, criado_em, iniciado_em, terminado_em`

type varredor interface{ Scan(...any) error }

func lerJob(v varredor) (*Job, error) {
	var j Job
	var params, criado string
	var resultado, erro, worker, iniciado, terminado sql.NullString
	if err := v.Scan(&j.ID, &j.Tipo, &params, &j.Estado, &resultado, &erro, &worker, &criado, &iniciado, &terminado); err != nil {
		return nil, err
	}
	j.Parametros = json.RawMessage(params)
	if resultado.Valid {
		j.Resultado = json.RawMessage(resultado.String)
	}
	j.Erro, j.Worker = erro.String, worker.String
	j.CriadoEm = store.Ler(criado)
	if iniciado.Valid {
		t := store.Ler(iniciado.String)
		j.IniciadoEm = &t
	}
	if terminado.Valid {
		t := store.Ler(terminado.String)
		j.TerminadoEm = &t
	}
	return &j, nil
}

func Enfileirar(ctx context.Context, db *sql.DB, tipo string, parametros any) (int64, error) {
	if parametros == nil {
		parametros = map[string]any{}
	}
	b, err := json.Marshal(parametros)
	if err != nil {
		return 0, err
	}
	res, err := db.ExecContext(ctx, `INSERT INTO job (tipo, parametros_json, estado, criado_em) VALUES (?, ?, ?, ?)`,
		tipo, string(b), Pendente, store.Agora())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// Pegar reserva atomicamente o job pendente mais antigo para este worker. Sem job: nil, nil.
func Pegar(ctx context.Context, db *sql.DB, worker string) (*Job, error) {
	linha := db.QueryRowContext(ctx, `UPDATE job SET estado = ?, worker = ?, iniciado_em = ?
		WHERE id = (SELECT id FROM job WHERE estado = ? ORDER BY id LIMIT 1) AND estado = ?
		RETURNING `+colunas, Rodando, worker, store.Agora(), Pendente, Pendente)
	j, err := lerJob(linha)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return j, err
}

func terminar(ctx context.Context, db *sql.DB, id int64, estado string, resultado any, msgErro string) error {
	var res sql.NullString
	if resultado != nil {
		b, err := json.Marshal(resultado)
		if err != nil {
			return err
		}
		res = sql.NullString{String: string(b), Valid: true}
	}
	r, err := db.ExecContext(ctx, `UPDATE job SET estado = ?, resultado_json = ?, erro = NULLIF(?, ''), terminado_em = ?
		WHERE id = ? AND estado = ?`, estado, res, msgErro, store.Agora(), id, Rodando)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return fmt.Errorf("job %d não está rodando", id)
	}
	return nil
}

func Concluir(ctx context.Context, db *sql.DB, id int64, resultado any) error {
	return terminar(ctx, db, id, Concluido, resultado, "")
}

func Falhar(ctx context.Context, db *sql.DB, id int64, motivo string) error {
	return terminar(ctx, db, id, Erro, nil, motivo)
}

// Interromper marca como interrompido o que este worker deixou rodando (ele caiu no meio). Não
// volta a pendente de propósito: um job pode ter efeito no lab, e repetir sozinho seria esconder
// a interrupção.
func Interromper(ctx context.Context, db *sql.DB, worker string) (int64, error) {
	r, err := db.ExecContext(ctx, `UPDATE job SET estado = ?, erro = 'worker reiniciado com o job em andamento', terminado_em = ?
		WHERE estado = ? AND worker = ?`, Interrompido, store.Agora(), Rodando, worker)
	if err != nil {
		return 0, err
	}
	return r.RowsAffected()
}

func Obter(ctx context.Context, db *sql.DB, id int64) (*Job, error) {
	j, err := lerJob(db.QueryRowContext(ctx, `SELECT `+colunas+` FROM job WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return j, err
}

func Listar(ctx context.Context, db *sql.DB, limite int) ([]Job, error) {
	linhas, err := db.QueryContext(ctx, `SELECT `+colunas+` FROM job ORDER BY id DESC LIMIT ?`, limite)
	if err != nil {
		return nil, err
	}
	defer linhas.Close()
	var lista []Job
	for linhas.Next() {
		j, err := lerJob(linhas)
		if err != nil {
			return nil, err
		}
		lista = append(lista, *j)
	}
	return lista, linhas.Err()
}

func RegistrarEvento(ctx context.Context, db *sql.DB, jobID *int64, nivel, mensagem string, dados any) error {
	var d sql.NullString
	if dados != nil {
		b, err := json.Marshal(dados)
		if err != nil {
			return err
		}
		d = sql.NullString{String: string(b), Valid: true}
	}
	_, err := db.ExecContext(ctx, `INSERT INTO evento (job_id, nivel, mensagem, dados_json, criado_em) VALUES (?, ?, ?, ?, ?)`,
		jobID, nivel, mensagem, d, store.Agora())
	return err
}

func Eventos(ctx context.Context, db *sql.DB, jobID int64, depoisDe int64, limite int) ([]Evento, error) {
	linhas, err := db.QueryContext(ctx, `SELECT id, job_id, nivel, mensagem, dados_json, criado_em FROM evento
		WHERE job_id = ? AND id > ? ORDER BY id LIMIT ?`, jobID, depoisDe, limite)
	if err != nil {
		return nil, err
	}
	defer linhas.Close()
	var lista []Evento
	for linhas.Next() {
		var e Evento
		var job sql.NullInt64
		var dados sql.NullString
		var criado string
		if err := linhas.Scan(&e.ID, &job, &e.Nivel, &e.Mensagem, &dados, &criado); err != nil {
			return nil, err
		}
		if job.Valid {
			e.JobID = &job.Int64
		}
		if dados.Valid {
			e.Dados = json.RawMessage(dados.String)
		}
		e.CriadoEm = store.Ler(criado)
		lista = append(lista, e)
	}
	return lista, linhas.Err()
}
