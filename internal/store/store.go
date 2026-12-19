// Package store abre o SQLite do Batedor (WAL, compartilhado entre web e worker pelo volume de
// dados) e aplica as migrações embutidas no binário.
package store

import (
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed migracoes/*.sql
var migracoes embed.FS

const ArquivoBanco = "batedor.db"

// Abrir cria a pasta de dados se preciso, abre o banco e aplica as migrações pendentes.
func Abrir(ctx context.Context, dirDados string) (*sql.DB, error) {
	if err := os.MkdirAll(dirDados, 0o750); err != nil {
		return nil, fmt.Errorf("criar pasta de dados: %w", err)
	}
	dsn := "file:" + filepath.Join(dirDados, ArquivoBanco) +
		"?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)" +
		"&_pragma=synchronous(NORMAL)&_txlock=immediate"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("abrir banco: %w", err)
	}
	db.SetMaxOpenConns(4)
	// Web e worker sobem juntos: no banco novo, a troca para WAL pode responder SQLITE_BUSY na
	// hora (sem passar pelo busy_timeout). Repete com espera crescente, só para esse erro.
	inicio, espera := time.Now(), 50*time.Millisecond
	for {
		err = db.PingContext(ctx)
		if err == nil {
			err = Migrar(ctx, db)
		}
		if err == nil {
			return db, nil
		}
		if !ocupado(err) || time.Since(inicio) > 15*time.Second || ctx.Err() != nil {
			db.Close()
			return nil, fmt.Errorf("abrir banco: %w", err)
		}
		time.Sleep(espera)
		espera = min(espera*2, time.Second)
	}
}

func ocupado(err error) bool {
	s := err.Error()
	return strings.Contains(s, "SQLITE_BUSY") || strings.Contains(s, "database is locked")
}

type migracao struct {
	versao int
	nome   string
}

func listarMigracoes() ([]migracao, error) {
	entradas, err := fs.ReadDir(migracoes, "migracoes")
	if err != nil {
		return nil, err
	}
	var lista []migracao
	for _, e := range entradas {
		nome := e.Name()
		prefixo, _, ok := strings.Cut(nome, "_")
		v, err := strconv.Atoi(prefixo)
		if !ok || err != nil || !strings.HasSuffix(nome, ".sql") {
			return nil, fmt.Errorf("migração com nome inválido: %s (esperado NNNN_nome.sql)", nome)
		}
		lista = append(lista, migracao{versao: v, nome: nome})
	}
	sort.Slice(lista, func(i, j int) bool { return lista[i].versao < lista[j].versao })
	for i := 1; i < len(lista); i++ {
		if lista[i].versao == lista[i-1].versao {
			return nil, fmt.Errorf("duas migrações com a versão %d", lista[i].versao)
		}
	}
	return lista, nil
}

// Migrar aplica, em ordem, cada migração ainda não aplicada. Cada uma roda numa transação
// IMMEDIATE, então web e worker subindo juntos não aplicam a mesma duas vezes.
func Migrar(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migracao (
		versao INTEGER PRIMARY KEY, nome TEXT NOT NULL, aplicada_em TEXT NOT NULL)`); err != nil {
		return fmt.Errorf("criar controle de migrações: %w", err)
	}
	lista, err := listarMigracoes()
	if err != nil {
		return err
	}
	for _, m := range lista {
		if err := aplicar(ctx, db, m); err != nil {
			return fmt.Errorf("migração %s: %w", m.nome, err)
		}
	}
	return nil
}

func aplicar(ctx context.Context, db *sql.DB, m migracao) error {
	sqlTexto, err := migracoes.ReadFile("migracoes/" + m.nome)
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM schema_migracao WHERE versao = ?`, m.versao).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, string(sqlTexto)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migracao (versao, nome, aplicada_em) VALUES (?, ?, ?)`,
		m.versao, m.nome, Agora()); err != nil {
		return err
	}
	return tx.Commit()
}

// Agora devolve o instante atual em UTC no formato gravado no banco.
func Agora() string { return Formatar(time.Now()) }

func Formatar(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func Ler(s string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, s)
	return t
}

// Componente é o último estado publicado por um processo (worker, web, proxy).
type Componente struct {
	Nome         string          `json:"nome"`
	Papel        string          `json:"papel"`
	Versao       string          `json:"versao"`
	Estado       json.RawMessage `json:"estado"`
	AtualizadoEm time.Time       `json:"atualizado_em"`
}

func RegistrarComponente(ctx context.Context, db *sql.DB, nome, papel, versao string, estado any) error {
	b, err := json.Marshal(estado)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO componente (nome, papel, versao, estado_json, atualizado_em)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(nome) DO UPDATE SET papel = excluded.papel, versao = excluded.versao,
			estado_json = excluded.estado_json, atualizado_em = excluded.atualizado_em`,
		nome, papel, versao, string(b), Agora())
	return err
}

func ListarComponentes(ctx context.Context, db *sql.DB) ([]Componente, error) {
	linhas, err := db.QueryContext(ctx, `SELECT nome, papel, versao, estado_json, atualizado_em
		FROM componente ORDER BY papel, nome`)
	if err != nil {
		return nil, err
	}
	defer linhas.Close()
	var lista []Componente
	for linhas.Next() {
		var c Componente
		var estado, quando string
		if err := linhas.Scan(&c.Nome, &c.Papel, &c.Versao, &estado, &quando); err != nil {
			return nil, err
		}
		c.Estado = json.RawMessage(estado)
		c.AtualizadoEm = Ler(quando)
		lista = append(lista, c)
	}
	return lista, linhas.Err()
}
