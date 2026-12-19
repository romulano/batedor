package web

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"batedor/internal/acoplador"
	"batedor/internal/caca"
	"batedor/internal/comprovacao"
	"batedor/internal/fila"
	"batedor/internal/llm"
	"batedor/internal/store"
)

// API do site (F7): uma rota por tela, só JSON. Arquivo nunca é escolhido por caminho vindo do
// navegador: o id leva a uma linha do banco, a linha dá a pasta (relativa à pasta de dados) e o
// nome do arquivo é fixo no código; tudo passa por dentroDe antes de abrir.

const (
	tetoTexto = 512 << 10 // PoC, saída e corpo exibidos na tela
	tetoCorpo = 2 << 20
)

func erroPedido(w http.ResponseWriter, status int, msg string) {
	escreverJSON(w, status, map[string]string{"erro": msg})
}

func idDaRota(r *http.Request, nome string) (int64, bool) {
	n, err := strconv.ParseInt(r.PathValue(nome), 10, 64)
	return n, err == nil && n > 0
}

// linhas converte o resultado de uma consulta em mapas (coluna → valor). Colunas *_json voltam
// como JSON (sem o sufixo), []byte vira texto.
func (s *Servidor) linhas(ctx context.Context, q string, args ...any) ([]map[string]any, error) {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	out := []map[string]any{}
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		m := map[string]any{}
		for i, c := range cols {
			v := vals[i]
			if b, ok := v.([]byte); ok {
				v = string(b)
			}
			if strings.HasSuffix(c, "_json") {
				c = strings.TrimSuffix(c, "_json")
				if str, ok := v.(string); ok && str != "" && json.Valid([]byte(str)) {
					v = json.RawMessage(str)
				}
			}
			m[c] = v
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Servidor) umaLinha(ctx context.Context, q string, args ...any) (map[string]any, error) {
	ls, err := s.linhas(ctx, q, args...)
	if err != nil || len(ls) == 0 {
		return nil, err
	}
	return ls[0], nil
}

// pastaDaRodada: a pasta vem do banco e tem de ficar dentro da pasta de dados.
func (s *Servidor) pastaDaRodada(ctx context.Context, id int64) (string, string, error) {
	var pasta, sit string
	err := s.db.QueryRowContext(ctx, `SELECT pasta, situacao FROM rodada WHERE id = ?`, id).Scan(&pasta, &sit)
	if err != nil {
		return "", "", err
	}
	dir := filepath.Join(s.cfg.Dados, filepath.FromSlash(pasta))
	if !dentroDe(s.cfg.Dados, dir) {
		return "", "", fmt.Errorf("pasta da rodada %d fora da pasta de dados", id)
	}
	return dir, sit, nil
}

func lerTextoLimitado(p string, teto int64) string {
	f, err := os.Open(p)
	if err != nil {
		return ""
	}
	defer f.Close()
	b := make([]byte, teto+1)
	n, _ := f.Read(b)
	if int64(n) > teto {
		return string(b[:teto]) + "\n…(cortado)"
	}
	return string(b[:n])
}

func corteTexto(s string, teto int) string {
	if len(s) > teto {
		return s[:teto] + "\n…(cortado)"
	}
	return s
}

// ---------- painel ----------

func (s *Servidor) apiPainel(ctx context.Context) (map[string]any, error) {
	viva, err := s.umaLinha(ctx, `SELECT id, acoplador, situacao, estado, fase, tag_atual, ciclos, hipoteses, submetidas, comprovados,
		indisponiveis, chamadas, horas, corrido_h, restante_h, parar_pedido, duble, criado_em FROM rodada
		WHERE situacao IN ('rodando','encerrando') ORDER BY id DESC LIMIT 1`)
	if err != nil {
		return nil, err
	}
	cand, err := s.linhas(ctx, `SELECT i.rodada_id, i.n, i.parte, i.tag, i.classe, i.onde, i.etapa9, i.pronto, r.acoplador
		FROM item i JOIN rodada r ON r.id = i.rodada_id WHERE i.etapa8 = 'CVE_CANDIDATA' ORDER BY i.id DESC LIMIT 10`)
	if err != nil {
		return nil, err
	}
	return map[string]any{"rodada_viva": viva, "candidatas": cand}, nil
}

// ---------- jobs e log ----------

func (s *Servidor) apiListarJobs(w http.ResponseWriter, r *http.Request) {
	jobs, err := fila.Listar(r.Context(), s.db, 100)
	if err != nil {
		s.falhaInterna(w, r, err)
		return
	}
	if jobs == nil {
		jobs = []fila.Job{}
	}
	escreverJSON(w, http.StatusOK, map[string]any{"jobs": jobs})
}

// apiLog: o log de todos os jobs, com retomada. Sem `depois`, as últimas N linhas; com `depois`,
// só as mais novas que ele (o navegador guarda o último id e continua dali).
func (s *Servidor) apiLog(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	depois, _ := strconv.ParseInt(q.Get("depois"), 10, 64)
	job, _ := strconv.ParseInt(q.Get("job"), 10, 64)
	limite, _ := strconv.Atoi(q.Get("limite"))
	if limite <= 0 || limite > 1000 {
		limite = 300
	}
	nivel := q.Get("nivel")
	if nivel != "" && !map[string]bool{"info": true, "alerta": true, "erro": true, "debug": true}[nivel] {
		erroPedido(w, http.StatusBadRequest, "nível inválido")
		return
	}
	where, args := []string{"1=1"}, []any{}
	if job > 0 {
		where, args = append(where, "job_id = ?"), append(args, job)
	}
	if nivel != "" {
		where, args = append(where, "nivel = ?"), append(args, nivel)
	}
	var q1 string
	if depois > 0 {
		q1 = `SELECT id, job_id, nivel, mensagem, criado_em FROM evento WHERE ` + strings.Join(append(where, "id > ?"), " AND ") + ` ORDER BY id LIMIT ?`
		args = append(args, depois, limite)
	} else {
		q1 = `SELECT * FROM (SELECT id, job_id, nivel, mensagem, criado_em FROM evento WHERE ` + strings.Join(where, " AND ") + ` ORDER BY id DESC LIMIT ?) ORDER BY id`
		args = append(args, limite)
	}
	ev, err := s.linhas(r.Context(), q1, args...)
	if err != nil {
		s.falhaInterna(w, r, err)
		return
	}
	ultimo := depois
	if len(ev) > 0 {
		ultimo, _ = ev[len(ev)-1]["id"].(int64)
	}
	escreverJSON(w, http.StatusOK, map[string]any{"eventos": ev, "ultimo": ultimo})
}

// ---------- acopladores ----------

func (s *Servidor) apiAcopladores(w http.ResponseWriter, r *http.Request) {
	ls, err := s.linhas(r.Context(), `SELECT id, nome, versao, tipo, imagem, digest, estado, adicionado_em, testado_em, aprovado_em,
		desativado_em FROM acoplador ORDER BY id DESC`)
	if err != nil {
		s.falhaInterna(w, r, err)
		return
	}
	escreverJSON(w, http.StatusOK, map[string]any{"acopladores": ls})
}

func (s *Servidor) apiAcoplador(w http.ResponseWriter, r *http.Request) {
	id, ok := idDaRota(r, "id")
	if !ok {
		erroPedido(w, http.StatusBadRequest, "id inválido")
		return
	}
	reg, err := acoplador.Obter(r.Context(), s.db, id)
	if errors.Is(err, acoplador.ErrNaoEncontrado) {
		erroPedido(w, http.StatusNotFound, "acoplador não existe")
		return
	}
	if err != nil {
		s.falhaInterna(w, r, err)
		return
	}
	l, err := s.umaLinha(r.Context(), `SELECT id, nome, versao, tipo, imagem, digest, estado, manifesto_json, autoteste_json,
		adicionado_em, testado_em, aprovado_em, desativado_em FROM acoplador WHERE id = ?`, id)
	if err != nil || l == nil {
		s.falhaInterna(w, r, fmt.Errorf("acoplador %d: %v", id, err))
		return
	}
	if m, err := reg.Manifesto(); err == nil {
		var grupos []string
		for g, tem := range m.GruposDePrompt() {
			if tem {
				grupos = append(grupos, g)
			}
		}
		sort.Strings(grupos)
		l["grupos_de_prompt"] = grupos
		l["comandos"] = m.Comandos
		l["repositorio"] = m.Repositorio
		l["depende"] = m.Depende
	}
	escreverJSON(w, http.StatusOK, l)
}

func (s *Servidor) apiAcopladorAprovar(w http.ResponseWriter, r *http.Request) {
	id, ok := idDaRota(r, "id")
	if !ok {
		erroPedido(w, http.StatusBadRequest, "id inválido")
		return
	}
	reg, err := acoplador.Aprovar(r.Context(), s.db, id)
	if err != nil {
		// a recusa é regra do Batedor (autoteste, dependência), escrita para o dono ler
		s.log.Warn("aprovação recusada", "acoplador", id, "erro", err)
		erroPedido(w, http.StatusConflict, err.Error())
		return
	}
	s.log.Info("acoplador aprovado pelo site", "id", reg.ID, "nome", reg.Nome)
	escreverJSON(w, http.StatusOK, map[string]any{"ok": true, "id": reg.ID, "nome": reg.Nome, "versao": reg.Versao})
}

func (s *Servidor) apiAcopladorDesativar(w http.ResponseWriter, r *http.Request) {
	id, ok := idDaRota(r, "id")
	if !ok {
		erroPedido(w, http.StatusBadRequest, "id inválido")
		return
	}
	if err := acoplador.Desativar(r.Context(), s.db, id); err != nil {
		erroPedido(w, http.StatusConflict, err.Error())
		return
	}
	s.log.Info("acoplador desativado pelo site", "id", id)
	escreverJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// apiSugestoes: para a tela Nova rodada — tags com mapa e as partes do mapa mais novo.
func (s *Servidor) apiSugestoes(w http.ResponseWriter, r *http.Request) {
	nome := r.URL.Query().Get("acoplador")
	if err := validarNomeAcoplador(nome); err != nil {
		erroPedido(w, http.StatusBadRequest, err.Error())
		return
	}
	ms, err := s.linhas(r.Context(), `SELECT m.tag, m.pasta FROM mapa m JOIN acoplador a ON a.id = m.acoplador_id
		WHERE a.nome = ? AND m.tipo = 'mapa' ORDER BY m.id DESC LIMIT 60`, nome)
	if err != nil {
		s.falhaInterna(w, r, err)
		return
	}
	tags, partes := []string{}, []string{}
	visto := map[string]bool{}
	for i, m := range ms {
		tag, _ := m["tag"].(string)
		if !visto[tag] {
			visto[tag] = true
			tags = append(tags, tag)
		}
		if i == 0 {
			pasta, _ := m["pasta"].(string)
			p := filepath.Join(s.cfg.Dados, filepath.FromSlash(pasta), "partes.json")
			var ps []struct {
				Parte string `json:"parte"`
			}
			if dentroDe(s.cfg.Dados, p) && lerJSONLimitado(p, &ps) == nil {
				for _, x := range ps {
					partes = append(partes, x.Parte)
				}
			}
		}
	}
	escreverJSON(w, http.StatusOK, map[string]any{"tags": tags, "partes": partes})
}

// ---------- rodadas ----------

const colunasRodada = `id, job_id, acoplador_id, acoplador, pasta, parametros_json, duble, situacao, estado, fase, tag_atual,
	ciclos, hipoteses, submetidas, comprovados, indisponiveis, chamadas, horas, corrido_h, restante_h, parar_pedido,
	criado_em, atualizado_em, terminado_em, cve_candidatas, prontos, etapa8_em`

func (s *Servidor) apiRodadas(w http.ResponseWriter, r *http.Request) {
	ls, err := s.linhas(r.Context(), `SELECT `+colunasRodada+` FROM rodada ORDER BY id DESC LIMIT 200`)
	if err != nil {
		s.falhaInterna(w, r, err)
		return
	}
	escreverJSON(w, http.StatusOK, map[string]any{"rodadas": ls})
}

func (s *Servidor) apiRodada(w http.ResponseWriter, r *http.Request) {
	id, ok := idDaRota(r, "id")
	if !ok {
		erroPedido(w, http.StatusBadRequest, "id inválido")
		return
	}
	l, err := s.umaLinha(r.Context(), `SELECT `+colunasRodada+` FROM rodada WHERE id = ?`, id)
	if err != nil {
		s.falhaInterna(w, r, err)
		return
	}
	if l == nil {
		erroPedido(w, http.StatusNotFound, "rodada não existe")
		return
	}
	dir, _, err := s.pastaDaRodada(r.Context(), id)
	if err != nil {
		s.falhaInterna(w, r, err)
		return
	}
	var e map[string]any
	if lerJSONLimitado(filepath.Join(dir, "estado.json"), &e) == nil {
		// o resumo: a lista de itens vem por /itens; o tentado e os arquivos vistos só em contagem
		for _, k := range []string{"itens", "arquivos_vistos", "tentado"} {
			switch v := e[k].(type) {
			case map[string]any:
				e[k+"_total"] = len(v)
			case []any:
				e[k+"_total"] = len(v)
			}
			delete(e, k)
		}
		if c, ok := e["comprovacao"].(map[string]any); ok {
			delete(c, "itens")
		}
		if c, ok := e["reproducao"].(map[string]any); ok {
			delete(c, "itens")
		}
		l["vivo"] = e
	}
	_, errLaudo := os.Stat(filepath.Join(dir, "laudo.md"))
	l["tem_laudo"] = errLaudo == nil
	escreverJSON(w, http.StatusOK, l)
}

func (s *Servidor) apiRodadaItens(w http.ResponseWriter, r *http.Request) {
	id, ok := idDaRota(r, "id")
	if !ok {
		erroPedido(w, http.StatusBadRequest, "id inválido")
		return
	}
	q := r.URL.Query()
	where, args := []string{"rodada_id = ?"}, []any{id}
	for _, k := range []string{"veredito", "etapa8", "etapa9", "parte", "estado"} {
		if v := q.Get(k); v != "" {
			if len(v) > 80 {
				erroPedido(w, http.StatusBadRequest, k+" longo demais")
				return
			}
			where, args = append(where, k+" = ?"), append(args, v)
		}
	}
	if q.Get("pronto") == "1" {
		where = append(where, "pronto = 1")
	}
	ls, err := s.linhas(r.Context(), `SELECT n, parte, tag, estado, veredito, classe, onde, etapa8, etapa9, pronto, criado_em
		FROM item WHERE `+strings.Join(where, " AND ")+` ORDER BY n`, args...)
	if err != nil {
		s.falhaInterna(w, r, err)
		return
	}
	escreverJSON(w, http.StatusOK, map[string]any{"itens": ls})
}

// apiRodadaItem: tudo de um achado — hipótese, revisor, PoC, saída, refutador, modelos, portões
// da etapa 8 e o roteiro da etapa 9. É a rota `api_item` do export do Sentinela.
func (s *Servidor) apiRodadaItem(w http.ResponseWriter, r *http.Request) {
	id, ok1 := idDaRota(r, "id")
	n, ok2 := idDaRota(r, "n")
	if !ok1 || !ok2 {
		erroPedido(w, http.StatusBadRequest, "id inválido")
		return
	}
	var dados string
	err := s.db.QueryRowContext(r.Context(), `SELECT dados_json FROM item WHERE rodada_id = ? AND n = ?`, id, n).Scan(&dados)
	if errors.Is(err, sql.ErrNoRows) {
		erroPedido(w, http.StatusNotFound, "item não existe")
		return
	}
	if err != nil {
		s.falhaInterna(w, r, err)
		return
	}
	var it caca.Item
	if err := json.Unmarshal([]byte(dados), &it); err != nil {
		s.falhaInterna(w, r, err)
		return
	}
	dir, _, err := s.pastaDaRodada(r.Context(), id)
	if err != nil {
		s.falhaInterna(w, r, err)
		return
	}
	out := map[string]any{"rodada": id, "item": json.RawMessage(dados)}
	ext := ".txt"
	if reg, err := s.acopladorDaRodada(r.Context(), id); err == nil && reg.Lab != nil && reg.Lab.ExtensaoPoC != "" {
		ext = reg.Lab.ExtensaoPoC
	}
	fonte, saida := comprovacao.FonteESaida(dir, ext, &it)
	out["poc"] = corteTexto(fonte, tetoTexto)
	out["saida"] = corteTexto(saida, tetoTexto)
	if it.Nonce != "" {
		var e8 comprovacao.Etapa8
		if lerJSONLimitado(filepath.Join(dir, "comprovacao.json"), &e8) == nil {
			for _, x := range e8.Itens {
				if x.Nonce == it.Nonce {
					out["etapa8"] = x
				}
			}
		}
		var e9 comprovacao.Etapa9
		if lerJSONLimitado(filepath.Join(dir, "reproducao.json"), &e9) == nil {
			for _, x := range e9.Itens {
				if x.Nonce == it.Nonce {
					x.Codigo = corteTexto(x.Codigo, tetoTexto)
					out["etapa9"] = x
				}
			}
		}
	}
	escreverJSON(w, http.StatusOK, out)
}

func (s *Servidor) acopladorDaRodada(ctx context.Context, id int64) (*acoplador.Manifesto, error) {
	var acopID int64
	if err := s.db.QueryRowContext(ctx, `SELECT acoplador_id FROM rodada WHERE id = ?`, id).Scan(&acopID); err != nil {
		return nil, err
	}
	reg, err := acoplador.Obter(ctx, s.db, acopID)
	if err != nil || reg == nil {
		return nil, fmt.Errorf("acoplador %d: %v", acopID, err)
	}
	return reg.Manifesto()
}

func (s *Servidor) apiRodadaParar(w http.ResponseWriter, r *http.Request) {
	id, ok := idDaRota(r, "id")
	if !ok {
		erroPedido(w, http.StatusBadRequest, "id inválido")
		return
	}
	res, err := s.db.ExecContext(r.Context(), `UPDATE rodada SET parar_pedido = 1, atualizado_em = ? WHERE id = ? AND situacao = 'rodando'`, store.Agora(), id)
	if err != nil {
		s.falhaInterna(w, r, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		erroPedido(w, http.StatusConflict, "a rodada não está rodando")
		return
	}
	s.log.Info("parada pedida pelo site", "rodada", id)
	escreverJSON(w, http.StatusOK, map[string]any{"ok": true, "mensagem": "parada pedida: a rodada encerra no fim do ciclo atual e comprova o que já achou"})
}

// apiRodadaLaudo: o laudo renderizado (HTML escapado) ou, com ?baixar=1, o Markdown como anexo.
func (s *Servidor) apiRodadaLaudo(w http.ResponseWriter, r *http.Request) {
	id, ok := idDaRota(r, "id")
	if !ok {
		erroPedido(w, http.StatusBadRequest, "id inválido")
		return
	}
	dir, _, err := s.pastaDaRodada(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		erroPedido(w, http.StatusNotFound, "rodada não existe")
		return
	}
	if err != nil {
		s.falhaInterna(w, r, err)
		return
	}
	md := lerTextoLimitado(filepath.Join(dir, "laudo.md"), tetoArquivo)
	if md == "" {
		erroPedido(w, http.StatusNotFound, "a rodada ainda não tem laudo")
		return
	}
	if sim(r, "baixar") {
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="laudo-%s.md"`, nomeSeguro(filepath.Base(dir))))
		_, _ = w.Write([]byte(md))
		return
	}
	escreverJSON(w, http.StatusOK, map[string]any{"html": MarkdownParaHTML(md), "bytes": len(md)})
}

// nomeSeguro: só [A-Za-z0-9._-] num nome de arquivo de download.
func nomeSeguro(s string) string {
	b := []byte(s)
	for i, c := range b {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-') {
			b[i] = '_'
		}
	}
	return string(b)
}

// ---------- mapas ----------

func (s *Servidor) apiMapas(w http.ResponseWriter, r *http.Request) {
	ls, err := s.linhas(r.Context(), `SELECT m.id, m.acoplador_id, a.nome AS acoplador, m.tag, m.tipo, m.resumo_json, m.job_id, m.criado_em
		FROM mapa m JOIN acoplador a ON a.id = m.acoplador_id ORDER BY m.id DESC LIMIT 300`)
	if err != nil {
		s.falhaInterna(w, r, err)
		return
	}
	escreverJSON(w, http.StatusOK, map[string]any{"mapas": ls})
}

func (s *Servidor) apiMapa(w http.ResponseWriter, r *http.Request) {
	id, ok := idDaRota(r, "id")
	if !ok {
		erroPedido(w, http.StatusBadRequest, "id inválido")
		return
	}
	l, err := s.umaLinha(r.Context(), `SELECT m.id, a.nome AS acoplador, m.tag, m.tipo, m.resumo_json, m.pasta, m.job_id, m.criado_em
		FROM mapa m JOIN acoplador a ON a.id = m.acoplador_id WHERE m.id = ?`, id)
	if err != nil {
		s.falhaInterna(w, r, err)
		return
	}
	if l == nil {
		erroPedido(w, http.StatusNotFound, "mapa não existe")
		return
	}
	pasta, _ := l["pasta"].(string)
	delete(l, "pasta")
	base := filepath.Join(s.cfg.Dados, filepath.FromSlash(pasta))
	if !dentroDe(s.cfg.Dados, base) {
		s.falhaInterna(w, r, fmt.Errorf("pasta do mapa %d fora dos dados", id))
		return
	}
	if l["tipo"] == "retro_todas" {
		var rt any
		p := base
		if st, err := os.Stat(base); err == nil && st.IsDir() {
			p = filepath.Join(base, "retro-todas.json")
		}
		if lerJSONLimitado(p, &rt) == nil {
			l["retro"] = rt
		}
		escreverJSON(w, http.StatusOK, l)
		return
	}
	var partes any
	if lerJSONLimitado(filepath.Join(base, "partes.json"), &partes) == nil {
		l["partes"] = partes
	}
	var mp struct {
		Arquivos map[string]map[string]any `json:"arquivos"`
	}
	if lerJSONLimitado(filepath.Join(base, "mapa.json"), &mp) == nil {
		type arq struct {
			Arquivo string         `json:"arquivo"`
			Dados   map[string]any `json:"dados"`
			pos     float64
		}
		var as []arq
		for k, v := range mp.Arquivos {
			p, _ := v["posicao"].(float64)
			delete(v, "sinais")
			as = append(as, arq{Arquivo: k, Dados: v, pos: p})
		}
		sort.Slice(as, func(i, j int) bool { return as[i].pos < as[j].pos })
		l["arquivos_total"] = len(as)
		if len(as) > 300 {
			as = as[:300]
		}
		l["arquivos"] = as
	}
	var cad struct {
		Cadeias []any `json:"cadeias"`
	}
	if lerJSONLimitado(filepath.Join(base, "cadeias.json"), &cad) == nil {
		l["cadeias_total"] = len(cad.Cadeias)
		if len(cad.Cadeias) > 80 {
			cad.Cadeias = cad.Cadeias[:80]
		}
		l["cadeias"] = cad.Cadeias
	}
	escreverJSON(w, http.StatusOK, l)
}

// ---------- modelos (política do LLM) ----------

func (s *Servidor) apiModelos(w http.ResponseWriter, r *http.Request) {
	p, id, err := llm.PoliticaAtual(r.Context(), s.db)
	if err != nil {
		s.falhaInterna(w, r, err)
		return
	}
	h, err := llm.HistoricoPolitica(r.Context(), s.db, 50)
	if err != nil {
		s.falhaInterna(w, r, err)
		return
	}
	if h == nil {
		h = []llm.VersaoPolitica{}
	}
	padrao, mista := llm.PoliticaPadrao(), llm.PoliticaMista()
	sug, err := llm.SugestoesDeModelo(r.Context(), s.db, padrao, mista, p)
	if err != nil {
		s.falhaInterna(w, r, err)
		return
	}
	escreverJSON(w, http.StatusOK, map[string]any{"politica": p, "id": id, "historico": h, "papeis": llm.PapeisConhecidos,
		"niveis": []string{llm.NivelForte, llm.NivelAlternativo, llm.NivelSimples}, "padrao": padrao, "mista": mista,
		"esforcos": llm.EsforcosConhecidos, "modos": []string{"sorteio", "alternado"}, "sugestoes_modelo": sug})
}

func (s *Servidor) apiModelosVersao(w http.ResponseWriter, r *http.Request) {
	id, ok := idDaRota(r, "id")
	if !ok {
		erroPedido(w, http.StatusBadRequest, "id inválido")
		return
	}
	var conteudo, autor, criada string
	err := s.db.QueryRowContext(r.Context(), `SELECT conteudo, autor, criada_em FROM politica_llm WHERE id = ?`, id).Scan(&conteudo, &autor, &criada)
	if errors.Is(err, sql.ErrNoRows) {
		erroPedido(w, http.StatusNotFound, "versão não existe")
		return
	}
	if err != nil {
		s.falhaInterna(w, r, err)
		return
	}
	escreverJSON(w, http.StatusOK, map[string]any{"id": id, "autor": autor, "criada_em": criada, "politica": json.RawMessage(conteudo)})
}

func lerPolitica(r *http.Request) (llm.Politica, error) {
	var corpo struct {
		Politica json.RawMessage `json:"politica"`
	}
	if err := json.NewDecoder(r.Body).Decode(&corpo); err != nil || len(corpo.Politica) == 0 {
		return llm.Politica{}, fmt.Errorf("mande {\"politica\": {...}}")
	}
	return llm.LerPolitica(corpo.Politica)
}

// apiModelosValidar: confere sem salvar.
func (s *Servidor) apiModelosValidar(w http.ResponseWriter, r *http.Request) {
	p, err := lerPolitica(r)
	if err == nil {
		err = p.Validar()
	}
	if err != nil {
		escreverJSON(w, http.StatusOK, map[string]any{"valida": false, "erro": err.Error()})
		return
	}
	escreverJSON(w, http.StatusOK, map[string]any{"valida": true})
}

// apiModelosSalvar: valida e grava uma versão nova (a anterior fica no histórico).
func (s *Servidor) apiModelosSalvar(w http.ResponseWriter, r *http.Request) {
	p, err := lerPolitica(r)
	if err != nil {
		erroPedido(w, http.StatusBadRequest, err.Error())
		return
	}
	id, err := llm.SalvarPolitica(r.Context(), s.db, p, "site")
	if err != nil {
		erroPedido(w, http.StatusBadRequest, err.Error())
		return
	}
	s.log.Info("política do LLM salva pelo site", "id", id)
	escreverJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id})
}

// ---------- chamadas (diário do LLM) ----------

func (s *Servidor) apiChamadas(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	where, args := []string{"1=1"}, []any{}
	if v, err := strconv.ParseInt(q.Get("rodada"), 10, 64); err == nil && v > 0 {
		where, args = append(where, "rodada_id = ?"), append(args, v)
	}
	if v := q.Get("papel"); v != "" {
		where, args = append(where, "papel = ?"), append(args, v)
	}
	if v := q.Get("estado"); v != "" {
		where, args = append(where, "estado = ?"), append(args, v)
	}
	filtro, fargs := strings.Join(where, " AND "), append([]any{}, args...)
	if v, err := strconv.ParseInt(q.Get("antes"), 10, 64); err == nil && v > 0 {
		where, args = append(where, "id < ?"), append(args, v)
	}
	ls, err := s.linhas(r.Context(), `SELECT id, quando, estado, papel, casa, modelo_pedido, modelo_usado, tokens_in, tokens_out,
		duracao_ms, motivo_fim, tentativas, erro, rodada_id, rotulo, corpo_sha IS NOT NULL AS tem_corpo
		FROM llm_chamada WHERE `+strings.Join(where, " AND ")+` ORDER BY id DESC LIMIT 100`, args...)
	if err != nil {
		s.falhaInterna(w, r, err)
		return
	}
	tot, err := s.linhas(r.Context(), `SELECT estado, COUNT(*) AS n, SUM(tokens_in) AS tokens_in, SUM(tokens_out) AS tokens_out
		FROM llm_chamada WHERE `+filtro+` GROUP BY estado ORDER BY n DESC`, fargs...)
	if err != nil {
		s.falhaInterna(w, r, err)
		return
	}
	escreverJSON(w, http.StatusOK, map[string]any{"chamadas": ls, "totais": tot})
}

func (s *Servidor) apiChamada(w http.ResponseWriter, r *http.Request) {
	id, ok := idDaRota(r, "id")
	if !ok {
		erroPedido(w, http.StatusBadRequest, "id inválido")
		return
	}
	l, err := s.umaLinha(r.Context(), `SELECT c.id, c.quando, c.estado, c.papel, c.casa, c.modelo_pedido, c.modelo_usado, c.tokens_in,
		c.tokens_out, c.custo_backend_usd, c.duracao_ms, c.motivo_fim, c.ticket, c.tentativas, c.erro, c.rodada_id, c.rotulo,
		b.conteudo AS corpo FROM llm_chamada c LEFT JOIN llm_corpo b ON b.sha = c.corpo_sha WHERE c.id = ?`, id)
	if err != nil {
		s.falhaInterna(w, r, err)
		return
	}
	if l == nil {
		erroPedido(w, http.StatusNotFound, "chamada não existe")
		return
	}
	if c, ok := l["corpo"].(string); ok {
		if len(c) <= tetoCorpo && json.Valid([]byte(c)) {
			l["corpo"] = json.RawMessage(c)
		} else {
			l["corpo"] = corteTexto(c, tetoCorpo)
		}
	}
	escreverJSON(w, http.StatusOK, l)
}

// ---------- API (a tela que lista as rotas) ----------

type rotaAPI struct {
	Metodo string `json:"metodo"`
	Rota   string `json:"rota"`
	Tela   string `json:"tela"`
	Para   string `json:"para"`
}

var rotasAPI = []rotaAPI{
	{"GET", "/api/estado", "Painel", "componentes, jobs recentes, rodada no ar, últimas CVE_CANDIDATA"},
	{"POST", "/api/jobs", "—", "enfileira um job da lista fechada: {tipo, parametros}"},
	{"GET", "/api/jobs", "Log", "os 100 jobs mais novos"},
	{"GET", "/api/jobs/{id}", "Log", "um job e seus eventos"},
	{"GET", "/api/log?depois=&job=&nivel=", "Log", "eventos com retomada"},
	{"GET", "/api/acopladores", "Acopladores", "lista"},
	{"GET", "/api/acopladores/{id}", "Acopladores", "manifesto, autoteste, grupos de prompt"},
	{"POST", "/api/acopladores/{id}/aprovar", "Acopladores", "aprova (exige autoteste aprovado)"},
	{"POST", "/api/acopladores/{id}/desativar", "Acopladores", "tira de uso"},
	{"GET", "/api/sugestoes?acoplador=", "Nova rodada", "tags com mapa e partes do mapa mais novo"},
	{"GET", "/api/rodadas", "Rodadas", "histórico"},
	{"GET", "/api/rodadas/{id}", "Rodada", "linha do banco e estado vivo (sem a lista de itens)"},
	{"GET", "/api/rodadas/{id}/itens?veredito=&etapa8=&parte=", "Rodada", "achados filtráveis"},
	{"GET", "/api/rodadas/{id}/itens/{n}", "Rodada", "um achado inteiro (PoC, saída, portões, roteiro)"},
	{"POST", "/api/rodadas/{id}/parar", "Rodada", "pede a parada"},
	{"GET", "/api/rodadas/{id}/laudo[?baixar=1]", "Rodadas / Laudos", "laudo renderizado, ou o Markdown para baixar"},
	{"GET", "/api/mapas", "Mapa", "mapas e retro-testes"},
	{"GET", "/api/mapas/{id}", "Mapa", "notas por arquivo, partes, cadeias, retro"},
	{"GET", "/api/modelos", "Modelos", "política atual, histórico, padrão"},
	{"GET", "/api/modelos/{id}", "Modelos", "uma versão anterior"},
	{"POST", "/api/modelos/validar", "Modelos", "confere sem salvar"},
	{"POST", "/api/modelos", "Modelos", "salva uma versão nova"},
	{"GET", "/api/chamadas?rodada=&papel=&estado=&antes=", "Chamadas", "diário do LLM"},
	{"GET", "/api/chamadas/{id}", "Chamadas", "uma chamada com o corpo"},
	{"GET", "/api/integracao/laudos", "—", "export do Sentinela (sentinela_integracao: \"1\")"},
}

func (s *Servidor) apiRotas(w http.ResponseWriter, r *http.Request) {
	escreverJSON(w, http.StatusOK, map[string]any{"rotas": rotasAPI, "tipos_de_job": TiposPermitidos(), "agora": time.Now().UTC()})
}
