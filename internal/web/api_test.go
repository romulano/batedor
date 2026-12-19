package web

import (
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"batedor/internal/acoplador"
	"batedor/internal/fila"
	"batedor/internal/llm"
	"batedor/internal/store"
)

func bearer(s *Servidor) func(*http.Request) {
	return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+s.token) }
}

func decodificar(t *testing.T, b []byte, v any) {
	t.Helper()
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatalf("JSON: %v — %s", err, b)
	}
}

// acopladorDeTeste registra o manifesto real do Laravel com autoteste passando.
func acopladorDeTeste(t *testing.T, s *Servidor) *acoplador.Registro {
	t.Helper()
	raw, err := os.ReadFile("../../acopladores/laravel/batedor/manifesto.json")
	if err != nil {
		t.Fatal(err)
	}
	m, err := acoplador.LerManifesto(raw)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	reg, err := acoplador.Registrar(ctx, s.db, "batedor-acoplador-laravel:1", "sha256:"+strings.Repeat("a", 64), raw, m)
	if err != nil {
		t.Fatal(err)
	}
	if err := acoplador.GravarAutoteste(ctx, s.db, reg.ID, true, map[string]any{"verificacoes": []any{}, "passou": true}); err != nil {
		t.Fatal(err)
	}
	return reg
}

func TestPedidosDeJob(t *testing.T) {
	s, h := montar(t)
	auth := bearer(s)
	casos := []struct {
		corpo string
		ok    bool
	}{
		{`{"tipo":"rodada","parametros":{"acoplador":"laravel","horas":1,"versao":"v13.28.0","memoria":true,"partes":["Auth"],"cadeias_a_cada":3,"max_consertos":2}}`, true},
		{`{"tipo":"rodada_ensaio","parametros":{"acoplador":"laravel","horas":0.1,"duble":true}}`, true},
		{`{"tipo":"rodada","parametros":{"acoplador":"laravel","horas":1,"comando":"rm -rf /"}}`, false}, // campo fora da lista
		{`{"tipo":"rodada","parametros":{"acoplador":"laravel","horas":100}}`, false},
		{`{"tipo":"rodada","parametros":{"acoplador":"laravel","horas":1,"versao":"13; ls"}}`, false},
		{`{"tipo":"rodada","parametros":{"acoplador":"laravel","horas":1,"versao":"13","desde_a_mais_antiga":true}}`, false},
		{`{"tipo":"rodada","parametros":{"acoplador":"laravel","horas":1,"partes":["../etc"]}}`, false},
		{`{"tipo":"rodada","parametros":{"acoplador":"Laravel!","horas":1}}`, false},
		{`{"tipo":"acoplador_adicionar","parametros":{"imagem":"batedor-acoplador-laravel:1"}}`, true},
		{`{"tipo":"acoplador_adicionar","parametros":{"imagem":"../../x"}}`, false},
		{`{"tipo":"acoplador_adicionar","parametros":{"imagem":"-v /:/host"}}`, false},
		{`{"tipo":"acoplador_testar","parametros":{"id":0}}`, false},
		{`{"tipo":"mapa","parametros":{"acoplador":"laravel","tag":"v13.37.0"}}`, true},
		{`{"tipo":"mapa","parametros":{"acoplador":"laravel","tag":"--upload-pack=x"}}`, false},
		{`{"tipo":"mapa_retro_todas","parametros":{"acoplador":"laravel","tag":"v1"}}`, false},
		{`{"tipo":"lab_controle","parametros":{"acoplador":"laravel","tag":"v13.37.0","servicos":true}}`, true},
		{`{"tipo":"rodada_comprovar","parametros":{"rodada":3,"sem_rede":true}}`, true},
		{`{"tipo":"rodada_comprovar","parametros":{"rodada":-1}}`, false},
		{`{"tipo":"diagnostico","parametros":{"x":1}}`, false},
		{`{"tipo":"diagnostico","extra":1}`, false},
	}
	for _, c := range casos {
		rec := pedir(h, "POST", "/api/jobs", c.corpo, auth)
		if (rec.Code == http.StatusAccepted) != c.ok {
			t.Fatalf("%s → %d %s", c.corpo, rec.Code, rec.Body)
		}
	}
	// o que vai para a fila é a estrutura re-serializada, não o corpo
	j, err := fila.Obter(context.Background(), s.db, 1)
	if err != nil || j == nil {
		t.Fatal(err)
	}
	var p map[string]any
	decodificar(t, j.Parametros, &p)
	if p["versao"] != "13.28.0" || p["acoplador"] != "laravel" || p["memoria"] != true {
		t.Fatalf("parâmetros enfileirados: %s", j.Parametros)
	}
}

// rodadaDeTeste: uma rodada encerrada com estado, laudo, etapa 8 e um PoC na pasta de dados.
func rodadaDeTeste(t *testing.T, s *Servidor, pasta string) int64 {
	t.Helper()
	reg := acopladorDeTeste(t, s)
	dir := filepath.Join(s.cfg.Dados, filepath.FromSlash(pasta))
	nonce := "0c7b58f18ec426a6"
	if err := os.MkdirAll(filepath.Join(dir, "pocs", "Auth-"+nonce), 0o750); err != nil {
		t.Fatal(err)
	}
	item := map[string]any{"n": 1, "parte": "Auth", "tag": "v13.28.0", "nonce": nonce, "estado": "avaliado", "veredito": "COMPROVADO",
		"hipotese":    map[string]any{"onde": "src/Illuminate/Auth/TokenGuard.php:104", "classe": "CWE-836", "efeito": "<script>alert(1)</script>"},
		"comprovacao": map[string]any{"veredito": "CONHECIDA"}}
	estado := map[string]any{"rodada": 1, "acoplador": "laravel", "itens": []any{item}, "tentado": map[string]any{"Auth": []string{"x"}},
		"por_parte": map[string]any{"Auth": map[string]any{"ciclos": 3}}, "partes_tocadas": []string{"Auth"}}
	b, _ := json.Marshal(estado)
	_ = os.WriteFile(filepath.Join(dir, "estado.json"), b, 0o640)
	_ = os.WriteFile(filepath.Join(dir, "laudo.md"), []byte("# Laudo\n\n* efeito <script>alert(1)</script>\n"), 0o640)
	_ = os.WriteFile(filepath.Join(dir, "comprovacao.json"), []byte(`{"itens":[{"n":1,"nonce":"`+nonce+`","veredito":"CONHECIDA","portoes":{}}]}`), 0o640)
	_ = os.WriteFile(filepath.Join(dir, "pocs", "Auth-"+nonce, "poc.php"), []byte("<?php echo 'EXECUCAO_NONCE: x';"), 0o640)
	_ = os.WriteFile(filepath.Join(dir, "pocs", "Auth-"+nonce, "saida.txt"), []byte("EFEITO_OBSERVADO: x"), 0o640)
	agora := store.Agora()
	res, err := s.db.Exec(`INSERT INTO rodada (acoplador_id, acoplador, pasta, parametros_json, situacao, estado, horas, criado_em, atualizado_em)
		VALUES (?, 'laravel', ?, '{"horas":1}', 'rodando', 'caçando', 1, ?, ?)`, reg.ID, pasta, agora, agora)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	ib, _ := json.Marshal(item)
	if _, err := s.db.Exec(`INSERT INTO item (rodada_id, n, parte, tag, estado, veredito, classe, onde, dados_json, criado_em, etapa8)
		VALUES (?, 1, 'Auth', 'v13.28.0', 'avaliado', 'COMPROVADO', 'CWE-836', 'src/Illuminate/Auth/TokenGuard.php:104', ?, ?, 'CONHECIDA')`, id, string(ib), agora); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestRodadaPeloSite(t *testing.T) {
	s, h := montar(t)
	auth := bearer(s)
	id := rodadaDeTeste(t, s, "rodadas/1-20261218-000000")
	rid := "/api/rodadas/1"
	if id != 1 {
		t.Fatalf("id %d", id)
	}
	var lista struct{ Rodadas []map[string]any }
	decodificar(t, pedir(h, "GET", "/api/rodadas", "", auth).Body.Bytes(), &lista)
	if len(lista.Rodadas) != 1 || lista.Rodadas[0]["acoplador"] != "laravel" {
		t.Fatalf("rodadas: %+v", lista)
	}
	var r map[string]any
	decodificar(t, pedir(h, "GET", rid, "", auth).Body.Bytes(), &r)
	vivo, _ := r["vivo"].(map[string]any)
	if vivo == nil || vivo["itens"] != nil || vivo["itens_total"] != float64(1) || vivo["tentado_total"] != float64(1) || r["tem_laudo"] != true {
		t.Fatalf("rodada: %+v", r)
	}
	var itens struct{ Itens []map[string]any }
	decodificar(t, pedir(h, "GET", rid+"/itens?etapa8=CONHECIDA", "", auth).Body.Bytes(), &itens)
	if len(itens.Itens) != 1 {
		t.Fatalf("filtro etapa8: %+v", itens)
	}
	decodificar(t, pedir(h, "GET", rid+"/itens?veredito=REFUTADO", "", auth).Body.Bytes(), &itens)
	if len(itens.Itens) != 0 {
		t.Fatalf("filtro veredito: %+v", itens)
	}
	var it map[string]any
	decodificar(t, pedir(h, "GET", rid+"/itens/1", "", auth).Body.Bytes(), &it)
	if !strings.Contains(it["poc"].(string), "EXECUCAO_NONCE") || it["saida"] != "EFEITO_OBSERVADO: x" || it["etapa8"] == nil {
		t.Fatalf("item: %+v", it)
	}
	if rec := pedir(h, "GET", rid+"/itens/9", "", auth); rec.Code != http.StatusNotFound {
		t.Fatalf("item inexistente: %d", rec.Code)
	}
	// laudo: renderizado escapado; para baixar, como anexo
	var l map[string]any
	decodificar(t, pedir(h, "GET", rid+"/laudo", "", auth).Body.Bytes(), &l)
	if html := l["html"].(string); strings.Contains(html, "<script>") || !strings.Contains(html, "&lt;script&gt;") {
		t.Fatalf("laudo: %s", html)
	}
	rec := pedir(h, "GET", rid+"/laudo?baixar=1", "", auth)
	if !strings.HasPrefix(rec.Header().Get("Content-Disposition"), `attachment; filename="laudo-1-20261218-000000.md"`) || !strings.HasPrefix(rec.Body.String(), "# Laudo") {
		t.Fatalf("baixar laudo: %v %q", rec.Header(), rec.Body.String())
	}
	// export do Sentinela por rodada, como anexo
	rec = pedir(h, "GET", "/api/integracao/laudos?execucao=1&incluir_viva=1&baixar=1", "", auth)
	if rec.Code != 200 || !strings.Contains(rec.Header().Get("Content-Disposition"), "batedor-sentinela-1.json") {
		t.Fatalf("export: %d %v", rec.Code, rec.Header())
	}
	// parar: só rodando
	if rec := pedir(h, "POST", rid+"/parar", "", auth); rec.Code != 200 {
		t.Fatalf("parar: %d %s", rec.Code, rec.Body)
	}
	var pp int
	_ = s.db.QueryRow(`SELECT parar_pedido FROM rodada WHERE id = 1`).Scan(&pp)
	if pp != 1 {
		t.Fatal("parar_pedido não gravou")
	}
	_, _ = s.db.Exec(`UPDATE rodada SET situacao = 'encerrada' WHERE id = 1`)
	if rec := pedir(h, "POST", rid+"/parar", "", auth); rec.Code != http.StatusConflict {
		t.Fatalf("parar encerrada: %d", rec.Code)
	}
}

// A pasta vem do banco; mesmo assim, uma pasta que aponte para fora dos dados não é lida, e a
// resposta não conta o porquê (nem o caminho).
func TestPastaForaDosDados(t *testing.T) {
	s, h := montar(t)
	rodadaDeTeste(t, s, "rodadas/1-20261218-000000")
	_, _ = s.db.Exec(`UPDATE rodada SET pasta = '../../etc' WHERE id = 1`)
	for _, rota := range []string{"/api/rodadas/1/laudo", "/api/rodadas/1/itens/1", "/api/rodadas/1"} {
		rec := pedir(h, "GET", rota, "", bearer(s))
		if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "etc") || strings.Contains(rec.Body.String(), s.cfg.Dados) {
			t.Fatalf("%s: %d %s", rota, rec.Code, rec.Body)
		}
	}
}

func TestAcopladoresPeloSite(t *testing.T) {
	s, h := montar(t)
	auth := bearer(s)
	reg := acopladorDeTeste(t, s)
	var a map[string]any
	decodificar(t, pedir(h, "GET", "/api/acopladores/1", "", auth).Body.Bytes(), &a)
	if a["nome"] != "laravel" || a["estado"] != "autoteste_passou" || a["grupos_de_prompt"] == nil {
		t.Fatalf("acoplador: %+v", a)
	}
	if rec := pedir(h, "GET", "/api/acopladores/99", "", auth); rec.Code != http.StatusNotFound {
		t.Fatalf("inexistente: %d", rec.Code)
	}
	if rec := pedir(h, "POST", "/api/acopladores/1/aprovar", "", auth); rec.Code != 200 {
		t.Fatalf("aprovar: %d %s", rec.Code, rec.Body)
	}
	if rec := pedir(h, "POST", "/api/acopladores/1/desativar", "", auth); rec.Code != 200 {
		t.Fatalf("desativar: %d %s", rec.Code, rec.Body)
	}
	if rec := pedir(h, "POST", "/api/acopladores/1/aprovar", "", auth); rec.Code != http.StatusConflict {
		t.Fatalf("aprovar desativado: %d %s", rec.Code, rec.Body)
	}
	_ = reg
}

func TestModelosPeloSite(t *testing.T) {
	s, h := montar(t)
	auth := bearer(s)
	var m struct {
		Politica        json.RawMessage
		ID              int64
		Papeis          []string
		Mista           json.RawMessage
		Esforcos        []string
		Modos           []string
		SugestoesModelo []string `json:"sugestoes_modelo"`
	}
	decodificar(t, pedir(h, "GET", "/api/modelos", "", auth).Body.Bytes(), &m)
	if m.ID != 0 || len(m.Papeis) == 0 {
		t.Fatalf("modelos: %+v", m)
	}
	// o editor simplificado precisa das listas para os seletores
	if len(m.Mista) == 0 || len(m.Esforcos) == 0 || len(m.Modos) != 2 || !slices.Contains(m.SugestoesModelo, llm.ModeloPadrao) || !slices.Contains(m.SugestoesModelo, "opus") {
		t.Fatalf("listas do editor: mista=%d esforcos=%v modos=%v sugestoes=%v", len(m.Mista), m.Esforcos, m.Modos, m.SugestoesModelo)
	}
	var v map[string]any
	decodificar(t, pedir(h, "POST", "/api/modelos/validar", `{"politica":{"casas":[],"papeis":{}}}`, auth).Body.Bytes(), &v)
	if v["valida"] != false {
		t.Fatalf("política vazia passou: %+v", v)
	}
	if rec := pedir(h, "POST", "/api/modelos", `{"politica":{"casas":[],"papeis":{}}}`, auth); rec.Code != http.StatusBadRequest {
		t.Fatalf("salvar inválida: %d", rec.Code)
	}
	corpo := `{"politica":` + string(m.Politica) + `}`
	decodificar(t, pedir(h, "POST", "/api/modelos/validar", corpo, auth).Body.Bytes(), &v)
	if v["valida"] != true {
		t.Fatalf("a padrão não validou: %+v", v)
	}
	if rec := pedir(h, "POST", "/api/modelos", corpo, auth); rec.Code != 200 {
		t.Fatalf("salvar: %d %s", rec.Code, rec.Body)
	}
	if rec := pedir(h, "GET", "/api/modelos/1", "", auth); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"autor":"site"`) {
		t.Fatalf("versão 1: %d %s", rec.Code, rec.Body)
	}
}

func TestLogComRetomada(t *testing.T) {
	s, h := montar(t)
	ctx := context.Background()
	id, _ := fila.Enfileirar(ctx, s.db, "diagnostico", nil)
	for i := 0; i < 5; i++ {
		_ = fila.RegistrarEvento(ctx, s.db, &id, "info", "linha", nil)
	}
	var d struct {
		Eventos []map[string]any
		Ultimo  int64
	}
	decodificar(t, pedir(h, "GET", "/api/log?limite=3", "", bearer(s)).Body.Bytes(), &d)
	if len(d.Eventos) != 3 || d.Ultimo != 5 {
		t.Fatalf("últimas 3: %+v", d)
	}
	_ = fila.RegistrarEvento(ctx, s.db, &id, "alerta", "nova", nil)
	decodificar(t, pedir(h, "GET", "/api/log?depois=5", "", bearer(s)).Body.Bytes(), &d)
	if len(d.Eventos) != 1 || d.Eventos[0]["mensagem"] != "nova" || d.Ultimo != 6 {
		t.Fatalf("retomada: %+v", d)
	}
	if rec := pedir(h, "GET", "/api/log?nivel=drop", "", bearer(s)); rec.Code != http.StatusBadRequest {
		t.Fatalf("nível fora da lista: %d", rec.Code)
	}
}

// ---------- checklist de segurança do §8, executável ----------

var rxParam = regexp.MustCompile(`\{[a-z]+\}`)

func rotaDeExemplo(r rotaAPI) string {
	p := strings.SplitN(r.Rota, "?", 2)[0]
	p = strings.TrimSuffix(p, "[")
	if i := strings.Index(p, "["); i >= 0 {
		p = p[:i]
	}
	return rxParam.ReplaceAllString(p, "1")
}

func TestChecklistSeguranca(t *testing.T) {
	s, h := montar(t)
	c := entrar(t, s, h)
	for _, r := range rotasAPI {
		caminho := rotaDeExemplo(r)
		// 1. token sempre: nenhuma rota abre sem credencial (nem no loopback)
		if rec := pedir(h, r.Metodo, caminho, "{}", nil); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s sem credencial: %d", r.Metodo, caminho, rec.Code)
		}
		// 2. CSRF: com a sessão, quem altera estado precisa do cabeçalho X-Batedor
		if r.Metodo == "POST" {
			if rec := pedir(h, "POST", caminho, "{}", func(q *http.Request) { q.AddCookie(c) }); rec.Code != http.StatusForbidden {
				t.Errorf("POST %s com cookie sem X-Batedor: %d", caminho, rec.Code)
			}
		}
	}
	auth := bearer(s)
	// 3. Host conferido em toda rota (DNS rebinding)
	if rec := pedir(h, "GET", "/api/rodadas", "", func(q *http.Request) { auth(q); q.Host = "evil.example" }); rec.Code != http.StatusMisdirectedRequest {
		t.Errorf("host estranho: %d", rec.Code)
	}
	// 4. .env* bloqueado e sem listagem de pasta
	for _, p := range []string{"/.env", "/estatico/.env", "/estatico/.env.local", "/estatico/"} {
		if rec := pedir(h, "GET", p, "", auth); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d", p, rec.Code)
		}
	}
	// 5. rota desconhecida da API: 404 em JSON, não a página
	if rec := pedir(h, "GET", "/api/nao-existe", "", auth); rec.Code != http.StatusNotFound || !strings.Contains(rec.Header().Get("Content-Type"), "json") {
		t.Errorf("api desconhecida: %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	// 6. CSP sem inline em toda resposta, inclusive a página do site
	rec := pedir(h, "GET", "/", "", func(q *http.Request) { q.AddCookie(c) })
	if csp := rec.Header().Get("Content-Security-Policy"); rec.Code != 200 || strings.Contains(csp, "unsafe") || !strings.Contains(csp, "script-src 'self'") {
		t.Errorf("CSP da página: %d %q", rec.Code, csp)
	}
	// 7. nada de script/estilo inline nem handler on* nos modelos; o JS só põe HTML num lugar (o laudo, escapado no servidor)
	rxInline := regexp.MustCompile(`(?i)<script>[^<]|<script[^>]*>[^<\s]|\son[a-z]+\s*=|\sstyle\s*=`)
	_ = fs.WalkDir(modelosFS, ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := modelosFS.ReadFile(p)
			if rxInline.Match(b) {
				t.Errorf("inline em %s", p)
			}
		}
		return nil
	})
	js, _ := estaticoFS.ReadFile("estatico/app.js")
	if n := strings.Count(string(js), "innerHTML"); n != 1 || strings.Contains(string(js), "eval(") || strings.Contains(string(js), "new Function") {
		t.Errorf("app.js: innerHTML %d vezes ou eval", n)
	}
	// 8. erro interno não vaza detalhe
	_, _ = s.db.Exec(`DROP TABLE mapa`)
	rec = pedir(h, "GET", "/api/mapas", "", auth)
	if rec.Code != 500 || strings.TrimSpace(rec.Body.String()) != `{"erro":"erro interno"}` {
		t.Errorf("erro interno: %d %s", rec.Code, rec.Body)
	}
	// 9. tipos de job: lista fechada (o teste do worker confere que cada um existe lá)
	if rec := pedir(h, "POST", "/api/jobs", `{"tipo":"docker_run"}`, auth); rec.Code != http.StatusBadRequest {
		t.Errorf("tipo fora da lista: %d", rec.Code)
	}
}
