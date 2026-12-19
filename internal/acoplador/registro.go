package acoplador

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
	Inspecionado      = "inspecionado"
	AutotestePassou   = "autoteste_passou"
	AutotesteReprovou = "autoteste_reprovou"
	Aprovado          = "aprovado"
	Desativado        = "desativado"
)

// Registro é uma linha da tabela acoplador.
type Registro struct {
	ID           int64           `json:"id"`
	Nome         string          `json:"nome"`
	Versao       string          `json:"versao"`
	Tipo         string          `json:"tipo"`
	Imagem       string          `json:"imagem"`
	Digest       string          `json:"digest"`
	Estado       string          `json:"estado"`
	ManifestoRaw json.RawMessage `json:"manifesto"`
	Autoteste    json.RawMessage `json:"autoteste,omitempty"`
	AdicionadoEm time.Time       `json:"adicionado_em"`
	TestadoEm    *time.Time      `json:"testado_em,omitempty"`
	AprovadoEm   *time.Time      `json:"aprovado_em,omitempty"`
	DesativadoEm *time.Time      `json:"desativado_em,omitempty"`
}

// Manifesto decodifica o manifesto guardado.
func (r *Registro) Manifesto() (*Manifesto, error) { return LerManifesto(r.ManifestoRaw) }

const colunas = `id, nome, versao, tipo, imagem, digest, estado, manifesto_json, autoteste_json, adicionado_em, testado_em, aprovado_em, desativado_em`

type varredor interface{ Scan(...any) error }

func lerRegistro(v varredor) (*Registro, error) {
	var r Registro
	var man string
	var auto, adic, testado, aprov, desat sql.NullString
	if err := v.Scan(&r.ID, &r.Nome, &r.Versao, &r.Tipo, &r.Imagem, &r.Digest, &r.Estado, &man, &auto, &adic, &testado, &aprov, &desat); err != nil {
		return nil, err
	}
	r.ManifestoRaw = json.RawMessage(man)
	if auto.Valid {
		r.Autoteste = json.RawMessage(auto.String)
	}
	r.AdicionadoEm = store.Ler(adic.String)
	for _, x := range []struct {
		s sql.NullString
		d **time.Time
	}{{testado, &r.TestadoEm}, {aprov, &r.AprovadoEm}, {desat, &r.DesativadoEm}} {
		if x.s.Valid {
			t := store.Ler(x.s.String)
			*x.d = &t
		}
	}
	return &r, nil
}

var ErrNaoEncontrado = errors.New("acoplador não encontrado")

// Registrar grava (ou reencontra, pelo digest) um acoplador inspecionado. Imagem já aprovada com
// o mesmo digest continua aprovada; qualquer outro estado volta a "inspecionado" até o autoteste.
func Registrar(ctx context.Context, db *sql.DB, imagem, digest string, manifestoRaw []byte, m *Manifesto) (*Registro, error) {
	agora := store.Agora()
	_, err := db.ExecContext(ctx, `INSERT INTO acoplador (nome, versao, tipo, imagem, digest, manifesto_json, estado, adicionado_em)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (digest) DO UPDATE SET imagem = excluded.imagem, manifesto_json = excluded.manifesto_json,
			estado = CASE WHEN acoplador.estado = 'aprovado' THEN 'aprovado' ELSE 'inspecionado' END`,
		m.Nome, m.Versao, m.Tipo, imagem, digest, string(manifestoRaw), Inspecionado, agora)
	if err != nil {
		return nil, err
	}
	return PorDigest(ctx, db, digest)
}

func PorDigest(ctx context.Context, db *sql.DB, digest string) (*Registro, error) {
	r, err := lerRegistro(db.QueryRowContext(ctx, `SELECT `+colunas+` FROM acoplador WHERE digest = ?`, digest))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNaoEncontrado
	}
	return r, err
}

func Obter(ctx context.Context, db *sql.DB, id int64) (*Registro, error) {
	r, err := lerRegistro(db.QueryRowContext(ctx, `SELECT `+colunas+` FROM acoplador WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNaoEncontrado
	}
	return r, err
}

// AprovadoPorNome devolve o acoplador APROVADO com esse nome (no máximo um por nome).
func AprovadoPorNome(ctx context.Context, db *sql.DB, nome string) (*Registro, error) {
	r, err := lerRegistro(db.QueryRowContext(ctx, `SELECT `+colunas+` FROM acoplador WHERE nome = ? AND estado = ? ORDER BY id DESC LIMIT 1`, nome, Aprovado))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%w: nenhum acoplador %q aprovado", ErrNaoEncontrado, nome)
	}
	return r, err
}

func Listar(ctx context.Context, db *sql.DB) ([]*Registro, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+colunas+` FROM acoplador ORDER BY nome, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Registro
	for rows.Next() {
		r, err := lerRegistro(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// GravarAutoteste guarda o resultado. Autoteste reprovado tira a aprovação (a imagem não passou
// mais no contrato).
func GravarAutoteste(ctx context.Context, db *sql.DB, id int64, passou bool, resultado any) error {
	b, err := json.Marshal(resultado)
	if err != nil {
		return err
	}
	estado := AutotesteReprovou
	if passou {
		estado = AutotestePassou
	}
	_, err = db.ExecContext(ctx, `UPDATE acoplador SET autoteste_json = ?, testado_em = ?,
		estado = CASE WHEN estado = 'aprovado' AND ? = 'autoteste_passou' THEN 'aprovado' ELSE ? END
		WHERE id = ? AND estado != 'desativado'`, string(b), store.Agora(), estado, estado, id)
	return err
}

// Aprovar: só com autoteste passando. Aprovar uma imagem desativa as outras aprovadas do mesmo
// nome (trocar a imagem = novo digest = nova aprovação).
func Aprovar(ctx context.Context, db *sql.DB, id int64) (*Registro, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var nome, estado string
	if err := tx.QueryRowContext(ctx, `SELECT nome, estado FROM acoplador WHERE id = ?`, id).Scan(&nome, &estado); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNaoEncontrado
		}
		return nil, err
	}
	switch estado {
	case Aprovado:
	case AutotestePassou:
		agora := store.Agora()
		if _, err := tx.ExecContext(ctx, `UPDATE acoplador SET estado = 'desativado', desativado_em = ? WHERE nome = ? AND estado = 'aprovado' AND id != ?`, agora, nome, id); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE acoplador SET estado = 'aprovado', aprovado_em = ? WHERE id = ?`, agora, id); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("só se aprova acoplador com autoteste passando (estado atual: %s)", estado)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return Obter(ctx, db, id)
}

func Desativar(ctx context.Context, db *sql.DB, id int64) error {
	r, err := db.ExecContext(ctx, `UPDATE acoplador SET estado = 'desativado', desativado_em = ? WHERE id = ? AND estado != 'desativado'`, store.Agora(), id)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return fmt.Errorf("acoplador %d não existe ou já está desativado", id)
	}
	return nil
}
