package web

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"batedor/internal/acoplador"
	"batedor/internal/caca"
	"batedor/internal/comprovacao"
	"batedor/internal/fonte"
	"batedor/internal/sentinela"
)

// Integração com o Sentinela: GET /api/integracao/laudos no formato `sentinela_integracao: "1"`
// (o mesmo do antigo). Aceita a sessão do site, o token da web ou o token SÓ DE LEITURA da
// integração ($DADOS/segredos/integracao.token), que não abre nenhuma outra rota.
//
//	?incluir_viva=1  inclui a rodada que está no ar     ?todos=1  inclui os reprovados na etapa 8
//	?sem_poc=1       omite o código do PoC              ?desde=ID  rodadas a partir desta
//	?execucao=ID     só essa rodada (id ou nome da pasta) ?acoplador=NOME  só esse acoplador

// CaminhoTokenIntegracao é o token só de leitura do Sentinela.
func CaminhoTokenIntegracao(dados string) string {
	return filepath.Join(dados, "segredos", "integracao.token")
}

func (s *Servidor) tokenIntegracao() string {
	b, err := os.ReadFile(CaminhoTokenIntegracao(s.cfg.Dados))
	if err != nil {
		return ""
	}
	if t := strings.TrimSpace(string(b)); len(t) >= 32 {
		return t
	}
	return ""
}

func (s *Servidor) exigirIntegracao(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.autenticar(r) == nenhuma {
			hd := r.Header.Get("Authorization")
			t := s.tokenIntegracao()
			if !strings.HasPrefix(hd, "Bearer ") || t == "" || !igual(strings.TrimPrefix(hd, "Bearer "), t) {
				escreverJSON(w, http.StatusUnauthorized, map[string]string{"erro": "não autenticado"})
				return
			}
		}
		h(w, r)
	}
}

var (
	rxExecucao     = regexp.MustCompile(`^\d{1,12}(-\d{8}-\d{6})?$`)
	rxNomeAcop     = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,40}$`)
	tetoArquivo    = int64(64 << 20)
	situacoesVivas = map[string]bool{"rodando": true, "encerrando": true}
)

func sim(r *http.Request, k string) bool {
	v := strings.ToLower(r.URL.Query().Get(k))
	return v == "1" || v == "sim" || v == "true"
}

func lerJSONLimitado(p string, v any) error {
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	return json.NewDecoder(io.LimitReader(f, tetoArquivo)).Decode(v)
}

func idDeExecucao(v string) int64 {
	n, _ := strconv.ParseInt(strings.SplitN(v, "-", 2)[0], 10, 64)
	return n
}

func (s *Servidor) apiIntegracaoLaudos(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	for _, k := range []string{"desde", "execucao"} {
		if v := q.Get(k); v != "" && !rxExecucao.MatchString(v) {
			escreverJSON(w, http.StatusBadRequest, map[string]string{"erro": k + " deve ser o id da rodada (ou o nome da pasta)"})
			return
		}
	}
	if v := q.Get("acoplador"); v != "" && !rxNomeAcop.MatchString(v) {
		escreverJSON(w, http.StatusBadRequest, map[string]string{"erro": "acoplador inválido"})
		return
	}
	rows, err := s.db.QueryContext(r.Context(), `SELECT id, acoplador_id, acoplador, pasta, situacao FROM rodada ORDER BY id`)
	if err != nil {
		s.falhaInterna(w, r, err)
		return
	}
	type linha struct {
		id, acopID      int64
		acop, pasta, st string
	}
	var ls []linha
	for rows.Next() {
		var l linha
		if err := rows.Scan(&l.id, &l.acopID, &l.acop, &l.pasta, &l.st); err != nil {
			rows.Close()
			s.falhaInterna(w, r, err)
			return
		}
		ls = append(ls, l)
	}
	rows.Close()
	mans := map[int64]*acoplador.Manifesto{}
	var rs []*sentinela.Rodada
	for _, l := range ls {
		if v := q.Get("execucao"); v != "" && idDeExecucao(v) != l.id {
			continue
		}
		if v := q.Get("desde"); v != "" && l.id < idDeExecucao(v) {
			continue
		}
		if v := q.Get("acoplador"); v != "" && v != l.acop {
			continue
		}
		dir := filepath.Join(s.cfg.Dados, filepath.FromSlash(l.pasta))
		if !dentroDe(s.cfg.Dados, dir) {
			continue
		}
		viva := situacoesVivas[l.st]
		if viva && !sim(r, "incluir_viva") {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, "laudo.md")); !viva && err != nil {
			continue
		}
		m := mans[l.acopID]
		if m == nil {
			reg, err := acoplador.Obter(r.Context(), s.db, l.acopID)
			if err != nil {
				continue
			}
			if m, err = reg.Manifesto(); err != nil {
				continue
			}
			mans[l.acopID] = m
		}
		var e caca.Estado
		if err := lerJSONLimitado(filepath.Join(dir, "estado.json"), &e); err != nil {
			continue
		}
		rd := &sentinela.Rodada{ID: l.id, Execucao: filepath.Base(dir), Dir: dir, Man: m, Estado: &e,
			Etapa8: map[string]comprovacao.ItemEtapa8{}, Etapa9: map[string]comprovacao.ItemEtapa9{}}
		var e8 comprovacao.Etapa8
		if lerJSONLimitado(filepath.Join(dir, "comprovacao.json"), &e8) == nil {
			for _, x := range e8.Itens {
				rd.Etapa8[x.Nonce] = x
			}
		}
		var e9 comprovacao.Etapa9
		if lerJSONLimitado(filepath.Join(dir, "reproducao.json"), &e9) == nil {
			for _, x := range e9.Itens {
				rd.Etapa9[x.Nonce] = x
			}
		}
		rs = append(rs, rd)
	}
	host := r.Host
	if !s.hostPermitido(host) {
		host = s.cfg.Escuta
	}
	doc := sentinela.Montar(rs, sentinela.Opcoes{BaseURL: fmt.Sprintf("http://%s/", host), Todos: sim(r, "todos"), ComPoC: !sim(r, "sem_poc"),
		VersaoLinguagem: s.versaoLinguagem(r.Context())})
	if sim(r, "baixar") {
		nome := "batedor-sentinela"
		if v := q.Get("execucao"); v != "" {
			nome += "-" + nomeSeguro(v)
		}
		w.Header().Set("Content-Disposition", `attachment; filename="`+nome+`.json"`)
	}
	escreverJSON(w, http.StatusOK, doc)
}

// versaoLinguagem: a restrição da linguagem na tag (ex.: composer.json → require.php), lida do
// lab da tag ou, se não houver, do espelho (só leitura). Memorizada por acoplador+tag.
func (s *Servidor) versaoLinguagem(ctx context.Context) func(r *sentinela.Rodada, tag string) string {
	memo := map[string]string{}
	return func(r *sentinela.Rodada, tag string) string {
		vl := r.Man.Sentinela.VersaoLinguagem
		if vl == nil || fonte.ValidarRef(tag) != nil || !acoplador.CaminhoRelativoSeguro(vl.Arquivo) {
			return ""
		}
		k := r.Man.Nome + "\x00" + tag
		if v, ok := memo[k]; ok {
			return v
		}
		var texto []byte
		p := filepath.Join(s.cfg.Dados, "labs", r.Man.Nome, tag, "app", filepath.FromSlash(vl.Arquivo))
		if dentroDe(s.cfg.Dados, p) {
			texto, _ = os.ReadFile(p)
		}
		if len(texto) == 0 && acoplador.CaminhoRelativoSeguro(r.Man.Repositorio.Nome) {
			repo := &fonte.Repo{Dir: filepath.Join(s.cfg.Dados, "alvos", filepath.FromSlash(r.Man.Repositorio.Nome)+".git")}
			c, cancel := context.WithTimeout(ctx, 20*time.Second)
			if t, err := repo.Mostrar(c, tag, vl.Arquivo); err == nil {
				texto = []byte(t)
			}
			cancel()
		}
		v := ""
		var d any
		if json.Unmarshal(texto, &d) == nil {
			for _, c := range vl.Chave {
				m, _ := d.(map[string]any)
				d = m[c]
			}
			if str, ok := d.(string); ok {
				v = sentinela.MenorVersao(str)
			}
		}
		memo[k] = v
		return v
	}
}

func dentroDe(raiz, p string) bool {
	a, err1 := filepath.Abs(raiz)
	b, err2 := filepath.Abs(p)
	return err1 == nil && err2 == nil && strings.HasPrefix(b, a+string(filepath.Separator))
}
