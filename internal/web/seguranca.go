package web

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	cookieSessao  = "batedor_sessao"
	cabecalhoCSRF = "X-Batedor"
	duracaoSessao = 12 * time.Hour
	politicaCSP   = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; " +
		"form-action 'self'; frame-ancestors 'none'; base-uri 'none'"
)

// CaminhoToken é onde fica o token da web dentro da pasta de dados.
func CaminhoToken(dados string) string { return filepath.Join(dados, "segredos", "web.token") }

// GarantirToken lê o token; se não existe, cria um aleatório (32 bytes) com permissão 0600.
func GarantirToken(dados string) (string, error) { return garantirSegredo(CaminhoToken(dados)) }

// GarantirTokenIntegracao: o token só de leitura do Sentinela (abre só /api/integracao/laudos).
func GarantirTokenIntegracao(dados string) (string, error) {
	return garantirSegredo(CaminhoTokenIntegracao(dados))
}

func garantirSegredo(caminho string) (string, error) {
	if b, err := os.ReadFile(caminho); err == nil {
		if t := strings.TrimSpace(string(b)); len(t) >= 32 {
			return t, nil
		}
		return "", fmt.Errorf("token em %s curto demais", caminho)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(caminho), 0o700); err != nil {
		return "", err
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	t := hex.EncodeToString(b)
	f, err := os.OpenFile(caminho, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return garantirSegredo(caminho)
	}
	if err != nil {
		return "", err
	}
	defer f.Close()
	if _, err := f.WriteString(t + "\n"); err != nil {
		return "", err
	}
	return t, nil
}

func igual(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

// sessão = validade (unix) + "." + HMAC(token, validade). Trocar o token invalida todas.
func (s *Servidor) assinar(validade int64) string {
	m := hmac.New(sha256.New, []byte(s.token))
	fmt.Fprintf(m, "sessao:%d", validade)
	return strconv.FormatInt(validade, 10) + "." + hex.EncodeToString(m.Sum(nil))
}

func (s *Servidor) sessaoValida(valor string) bool {
	vs, _, ok := strings.Cut(valor, ".")
	if !ok {
		return false
	}
	validade, err := strconv.ParseInt(vs, 10, 64)
	if err != nil || time.Now().Unix() > validade {
		return false
	}
	return hmac.Equal([]byte(valor), []byte(s.assinar(validade)))
}

func (s *Servidor) criarSessao(w http.ResponseWriter, r *http.Request) {
	validade := time.Now().Add(duracaoSessao).Unix()
	http.SetCookie(w, &http.Cookie{
		Name: cookieSessao, Value: s.assinar(validade), Path: "/", MaxAge: int(duracaoSessao.Seconds()),
		HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: r.TLS != nil,
	})
}

func apagarSessao(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: cookieSessao, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
}

type autenticacao int

const (
	nenhuma autenticacao = iota
	porBearer
	porCookie
)

func (s *Servidor) autenticar(r *http.Request) autenticacao {
	if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
		if igual(strings.TrimPrefix(h, "Bearer "), s.token) {
			return porBearer
		}
		return nenhuma
	}
	if c, err := r.Cookie(cookieSessao); err == nil && s.sessaoValida(c.Value) {
		return porCookie
	}
	return nenhuma
}

func metodoSeguro(m string) bool { return m == http.MethodGet || m == http.MethodHead }

// exigirLogin protege uma rota. API (prefixo /api/) responde 401; tela redireciona ao login.
// Requisição com cookie que altera estado precisa do cabeçalho X-Batedor (CSRF): formulário de
// outro site não consegue enviá-lo. Bearer não precisa, porque o navegador não o envia sozinho.
func (s *Servidor) exigirLogin(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch s.autenticar(r) {
		case nenhuma:
			if strings.HasPrefix(r.URL.Path, "/api/") {
				escreverJSON(w, http.StatusUnauthorized, map[string]string{"erro": "não autenticado"})
				return
			}
			http.Redirect(w, r, "/entrar", http.StatusSeeOther)
			return
		case porCookie:
			if !metodoSeguro(r.Method) && r.Header.Get(cabecalhoCSRF) != "1" {
				escreverJSON(w, http.StatusForbidden, map[string]string{"erro": "falta o cabeçalho " + cabecalhoCSRF})
				return
			}
		}
		h(w, r)
	}
}

// origemConfere: se o navegador mandou Origin, ela tem de ser um dos hosts permitidos.
func (s *Servidor) origemConfere(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		return true
	}
	u, err := url.Parse(o)
	return err == nil && s.hostPermitido(u.Host)
}

func (s *Servidor) hostPermitido(h string) bool {
	for _, p := range s.cfg.Hosts {
		if strings.EqualFold(h, p) {
			return true
		}
	}
	return false
}

// envoltorio aplica cabeçalhos de segurança a tudo e confere o Host (contra DNS rebinding).
// /saude fica fora da checagem de Host porque é chamada de dentro do container pelo healthcheck
// e não revela nada.
func (s *Servidor) envoltorio(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cab := w.Header()
		cab.Set("Content-Security-Policy", politicaCSP)
		cab.Set("X-Content-Type-Options", "nosniff")
		cab.Set("Referrer-Policy", "same-origin") // no-referrer faz o Chrome mandar "Origin: null" nos formulários
		cab.Set("X-Frame-Options", "DENY")
		cab.Set("Cache-Control", "no-store")
		cab.Set("Cross-Origin-Opener-Policy", "same-origin")
		if r.URL.Path != "/saude" && !s.hostPermitido(r.Host) {
			http.Error(w, "host não permitido", http.StatusMisdirectedRequest)
			return
		}
		// .env* nunca, em rota nenhuma (o site não serve arquivo do disco, mas a regra é explícita)
		if p := strings.ToLower(r.URL.Path); strings.Contains(p, "/.env") || strings.Contains(p, "..") {
			http.NotFound(w, r)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		h.ServeHTTP(w, r)
	})
}
