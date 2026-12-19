package llm

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sort"

	"batedor/internal/store"
)

// PoliticaAtual devolve a última política salva, ou a padrão (id 0) se nunca houve edição.
func PoliticaAtual(ctx context.Context, db *sql.DB) (Politica, int64, error) {
	var id int64
	var conteudo string
	err := db.QueryRowContext(ctx, `SELECT id, conteudo FROM politica_llm ORDER BY id DESC LIMIT 1`).Scan(&id, &conteudo)
	if errors.Is(err, sql.ErrNoRows) {
		return PoliticaPadrao(), 0, nil
	}
	if err != nil {
		return Politica{}, 0, err
	}
	p, err := LerPolitica([]byte(conteudo))
	return p, id, err
}

// SalvarPolitica valida e grava uma nova versão (a anterior fica guardada).
func SalvarPolitica(ctx context.Context, db *sql.DB, p Politica, autor string) (int64, error) {
	if err := p.Validar(); err != nil {
		return 0, err
	}
	b, err := json.Marshal(p)
	if err != nil {
		return 0, err
	}
	res, err := db.ExecContext(ctx, `INSERT INTO politica_llm (conteudo, autor, criada_em) VALUES (?, ?, ?)`, string(b), autor, store.Agora())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// VersaoPolitica é uma linha do histórico.
type VersaoPolitica struct {
	ID       int64  `json:"id"`
	Autor    string `json:"autor"`
	CriadaEm string `json:"criada_em"`
}

// HistoricoPolitica lista as versões salvas, da mais nova para a mais velha.
func HistoricoPolitica(ctx context.Context, db *sql.DB, limite int) ([]VersaoPolitica, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, autor, criada_em FROM politica_llm ORDER BY id DESC LIMIT ?`, limite)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []VersaoPolitica
	for rows.Next() {
		var v VersaoPolitica
		if err := rows.Scan(&v.ID, &v.Autor, &v.CriadaEm); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// MaxSugestoesModelo: teto da lista de sugestões do editor simplificado.
const MaxSugestoesModelo = 100

// SugestoesDeModelo junta os nomes de modelo que o editor simplificado oferece: os das políticas
// passadas (padrão, mista, atual), os de todas as versões salvas e os que o arauto já atendeu
// (diário, estado ok ou cache). É só sugestão: o campo aceita qualquer nome que o arauto conheça.
func SugestoesDeModelo(ctx context.Context, db *sql.DB, politicas ...Politica) ([]string, error) {
	vistos := map[string]bool{}
	add := func(p Politica) {
		for _, c := range p.Casas {
			for _, m := range c.Modelos {
				if m != "" {
					vistos[m] = true
				}
			}
		}
	}
	for _, p := range politicas {
		add(p)
	}
	rows, err := db.QueryContext(ctx, `SELECT conteudo FROM politica_llm ORDER BY id DESC LIMIT 200`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var conteudo string
		if err := rows.Scan(&conteudo); err != nil {
			rows.Close()
			return nil, err
		}
		if p, err := LerPolitica([]byte(conteudo)); err == nil {
			add(p)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = db.QueryContext(ctx, `SELECT DISTINCT modelo_pedido FROM llm_chamada WHERE estado IN ('ok', 'cache') LIMIT 500`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var m string
		if err := rows.Scan(&m); err != nil {
			return nil, err
		}
		if m != "" {
			vistos[m] = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(vistos))
	for m := range vistos {
		out = append(out, m)
	}
	sort.Strings(out)
	if len(out) > MaxSugestoesModelo {
		out = out[:MaxSugestoesModelo]
	}
	return out, nil
}
