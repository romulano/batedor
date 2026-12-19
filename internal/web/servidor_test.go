package web

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"batedor/internal/config"
	"batedor/internal/store"
)

const hostOk = "127.0.0.1:8790"

func montar(t *testing.T) (*Servidor, http.Handler) {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Abrir(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	token, err := GarantirToken(dir)
	if err != nil {
		t.Fatal(err)
	}
	s, err := Novo(config.Web{Dados: dir, Escuta: ":0", Hosts: []string{hostOk}}, db, token, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return s, s.Handler()
}

func pedir(h http.Handler, metodo, caminho string, corpo string, mod func(*http.Request)) *httptest.ResponseRecorder {
	req := httptest.NewRequest(metodo, "http://"+hostOk+caminho, strings.NewReader(corpo))
	if mod != nil {
		mod(req)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestTokenCriadoComPermissao600(t *testing.T) {
	dir := t.TempDir()
	t1, err := GarantirToken(dir)
	if err != nil || len(t1) != 64 {
		t.Fatalf("token: %q %v", t1, err)
	}
	t2, _ := GarantirToken(dir)
	if t1 != t2 {
		t.Fatal("segunda leitura trocou o token")
	}
	info, _ := os.Stat(CaminhoToken(dir))
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("permissão %v", info.Mode().Perm())
	}
}

func TestHostNaoPermitido(t *testing.T) {
	_, h := montar(t)
	rec := pedir(h, "GET", "/entrar", "", func(r *http.Request) { r.Host = "atacante.exemplo:8790" })
	if rec.Code != http.StatusMisdirectedRequest {
		t.Fatalf("host estranho: %d", rec.Code)
	}
	if rec := pedir(h, "GET", "/saude", "", func(r *http.Request) { r.Host = "127.0.0.1:8080" }); rec.Code != 200 {
		t.Fatalf("saude de dentro do container: %d", rec.Code)
	}
}

func TestCabecalhosDeSeguranca(t *testing.T) {
	_, h := montar(t)
	rec := pedir(h, "GET", "/entrar", "", nil)
	csp := rec.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "default-src 'none'") || strings.Contains(csp, "unsafe-inline") {
		t.Fatalf("CSP: %q", csp)
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatal("cabeçalhos ausentes")
	}
}

func TestSemLogin(t *testing.T) {
	_, h := montar(t)
	if rec := pedir(h, "GET", "/", "", nil); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/entrar" {
		t.Fatalf("painel sem login: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	if rec := pedir(h, "GET", "/api/estado", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("api sem login: %d", rec.Code)
	}
	if rec := pedir(h, "GET", "/api/estado", "", func(r *http.Request) { r.Header.Set("Authorization", "Bearer errado") }); rec.Code != http.StatusUnauthorized {
		t.Fatalf("bearer errado: %d", rec.Code)
	}
}

func TestBearer(t *testing.T) {
	s, h := montar(t)
	auth := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+s.token) }
	if rec := pedir(h, "GET", "/api/estado", "", auth); rec.Code != 200 {
		t.Fatalf("bearer: %d", rec.Code)
	}
	if rec := pedir(h, "POST", "/api/jobs", `{"tipo":"diagnostico"}`, auth); rec.Code != http.StatusAccepted {
		t.Fatalf("criar job com bearer: %d %s", rec.Code, rec.Body)
	}
	if rec := pedir(h, "POST", "/api/jobs", `{"tipo":"rm -rf"}`, auth); rec.Code != http.StatusBadRequest {
		t.Fatalf("tipo fora da lista: %d", rec.Code)
	}
}

func entrar(t *testing.T, s *Servidor, h http.Handler) *http.Cookie {
	t.Helper()
	form := url.Values{"token": {s.token}}.Encode()
	rec := pedir(h, "POST", "/entrar", form, func(r *http.Request) {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Origin", "http://"+hostOk)
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("login: %d", rec.Code)
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == cookieSessao {
			if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode {
				t.Fatalf("cookie sem travas: %+v", c)
			}
			return c
		}
	}
	t.Fatal("sem cookie de sessão")
	return nil
}

func TestCookieECSRF(t *testing.T) {
	s, h := montar(t)
	c := entrar(t, s, h)
	comCookie := func(r *http.Request) { r.AddCookie(c) }
	if rec := pedir(h, "GET", "/", "", comCookie); rec.Code != 200 {
		t.Fatalf("painel com sessão: %d", rec.Code)
	}
	if rec := pedir(h, "POST", "/api/jobs", `{"tipo":"diagnostico"}`, comCookie); rec.Code != http.StatusForbidden {
		t.Fatalf("POST com cookie sem X-Batedor deveria ser 403: %d", rec.Code)
	}
	rec := pedir(h, "POST", "/api/jobs", `{"tipo":"diagnostico"}`, func(r *http.Request) {
		r.AddCookie(c)
		r.Header.Set(cabecalhoCSRF, "1")
	})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("POST com cookie e X-Batedor: %d", rec.Code)
	}
}

func TestLoginRecusado(t *testing.T) {
	_, h := montar(t)
	form := url.Values{"token": {"errado"}}.Encode()
	rec := pedir(h, "POST", "/entrar", form, func(r *http.Request) {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	})
	if rec.Code != http.StatusUnauthorized || len(rec.Result().Cookies()) != 0 {
		t.Fatalf("login errado: %d", rec.Code)
	}
	rec = pedir(h, "POST", "/entrar", url.Values{"token": {"x"}}.Encode(), func(r *http.Request) {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Origin", "http://atacante.exemplo")
	})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("login de outra origem: %d", rec.Code)
	}
	rec = pedir(h, "POST", "/entrar", url.Values{"token": {"x"}}.Encode(), func(r *http.Request) {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Origin", "null")
	})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("login com Origin null (opaca): %d", rec.Code)
	}
}

func TestReferrerPolicyNaoAnulaOrigem(t *testing.T) {
	_, h := montar(t)
	if p := pedir(h, "GET", "/entrar", "", nil).Header().Get("Referrer-Policy"); p == "no-referrer" || p == "" {
		t.Fatalf("Referrer-Policy %q faz o navegador mandar Origin: null no login", p)
	}
}

func TestSessaoForjada(t *testing.T) {
	s, h := montar(t)
	forjado := &http.Cookie{Name: cookieSessao, Value: "9999999999.abcdef"}
	if rec := pedir(h, "GET", "/api/estado", "", func(r *http.Request) { r.AddCookie(forjado) }); rec.Code != http.StatusUnauthorized {
		t.Fatalf("sessão forjada aceita: %d", rec.Code)
	}
	vencida := &http.Cookie{Name: cookieSessao, Value: s.assinar(1)}
	if rec := pedir(h, "GET", "/api/estado", "", func(r *http.Request) { r.AddCookie(vencida) }); rec.Code != http.StatusUnauthorized {
		t.Fatalf("sessão vencida aceita: %d", rec.Code)
	}
}

func TestJobInexistente(t *testing.T) {
	s, h := montar(t)
	auth := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+s.token) }
	if rec := pedir(h, "GET", "/api/jobs/999", "", auth); rec.Code != http.StatusNotFound {
		t.Fatalf("job inexistente: %d", rec.Code)
	}
	if rec := pedir(h, "GET", "/api/jobs/abc", "", auth); rec.Code != http.StatusBadRequest {
		t.Fatalf("id inválido: %d", rec.Code)
	}
}

func TestIntegracaoSentinela(t *testing.T) {
	s, h := montar(t)
	if rec := pedir(h, "GET", "/api/integracao/laudos", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("sem credencial: %d", rec.Code)
	}
	// token só de leitura: abre a integração e nada mais
	ti := strings.Repeat("ab", 20)
	_ = os.WriteFile(CaminhoTokenIntegracao(s.cfg.Dados), []byte(ti+"\n"), 0o600)
	bearer := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+ti) }
	rec := pedir(h, "GET", "/api/integracao/laudos", "", bearer)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"sentinela_integracao":"1"`) || !strings.Contains(rec.Body.String(), `"id":"batedor"`) {
		t.Fatalf("integração: %d %s", rec.Code, rec.Body.String())
	}
	if rec := pedir(h, "GET", "/api/estado", "", bearer); rec.Code != http.StatusUnauthorized {
		t.Fatalf("o token da integração abriu outra rota: %d", rec.Code)
	}
	if rec := pedir(h, "GET", "/api/integracao/laudos?execucao=../../x", "", bearer); rec.Code != http.StatusBadRequest {
		t.Fatalf("execucao inválida: %d", rec.Code)
	}
	if rec := pedir(h, "GET", "/api/integracao/laudos", "", func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+s.token) }); rec.Code != 200 {
		t.Fatalf("token da web: %d", rec.Code)
	}
}
