// Package web é o site do Batedor. Não tem acesso ao Docker: lê o banco e enfileira jobs, que o
// worker executa.
package web

import (
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"batedor/internal/config"
	"batedor/internal/fila"
	"batedor/internal/store"
	"batedor/internal/versao"
)

//go:embed modelos/*.html
var modelosFS embed.FS

//go:embed estatico/*
var estaticoFS embed.FS

// tiposPermitidos: o que a web pode enfileirar. Lista fechada; cresce a cada fase.
var tiposPermitidos = map[string]bool{"diagnostico": true, "sondar_alfred": true,
	"acoplador_adicionar": true, "acoplador_testar": true, "mapa": true, "mapa_retro_todas": true,
	"lab_preparar": true, "lab_controle": true, "rodada": true, "rodada_ensaio": true, "rodada_comprovar": true}

// TiposPermitidos devolve a lista fechada (para o teste que confere o worker).
func TiposPermitidos() []string {
	var t []string
	for k := range tiposPermitidos {
		t = append(t, k)
	}
	return t
}

// PulsoMaximo: sem notícia do worker por mais que isto, ele é mostrado como parado.
const PulsoMaximo = 60 * time.Second

type Servidor struct {
	cfg   config.Web
	db    *sql.DB
	token string
	log   *slog.Logger
	telas *template.Template
}

func Novo(cfg config.Web, db *sql.DB, token string, log *slog.Logger) (*Servidor, error) {
	telas, err := template.ParseFS(modelosFS, "modelos/*.html")
	if err != nil {
		return nil, err
	}
	return &Servidor{cfg: cfg, db: db, token: token, log: log, telas: telas}, nil
}

func (s *Servidor) Handler() http.Handler {
	mux := http.NewServeMux()
	estatico, _ := fs.Sub(estaticoFS, "estatico")
	arquivos := http.StripPrefix("/estatico/", http.FileServerFS(estatico))
	mux.HandleFunc("GET /estatico/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/") { // sem listagem de pasta
			http.NotFound(w, r)
			return
		}
		arquivos.ServeHTTP(w, r)
	})
	mux.HandleFunc("GET /saude", s.saude)
	mux.HandleFunc("GET /entrar", s.telaEntrar)
	mux.HandleFunc("POST /entrar", s.entrar)
	mux.HandleFunc("POST /sair", s.exigirLogin(s.sair))
	mux.HandleFunc("GET /{$}", s.exigirLogin(s.painel))
	mux.HandleFunc("GET /api/estado", s.exigirLogin(s.apiEstado))
	mux.HandleFunc("POST /api/jobs", s.exigirLogin(s.apiCriarJob))
	mux.HandleFunc("GET /api/jobs", s.exigirLogin(s.apiListarJobs))
	mux.HandleFunc("GET /api/jobs/{id}", s.exigirLogin(s.apiJob))
	mux.HandleFunc("GET /api/log", s.exigirLogin(s.apiLog))
	mux.HandleFunc("GET /api/acopladores", s.exigirLogin(s.apiAcopladores))
	mux.HandleFunc("GET /api/acopladores/{id}", s.exigirLogin(s.apiAcoplador))
	mux.HandleFunc("POST /api/acopladores/{id}/aprovar", s.exigirLogin(s.apiAcopladorAprovar))
	mux.HandleFunc("POST /api/acopladores/{id}/desativar", s.exigirLogin(s.apiAcopladorDesativar))
	mux.HandleFunc("GET /api/sugestoes", s.exigirLogin(s.apiSugestoes))
	mux.HandleFunc("GET /api/rodadas", s.exigirLogin(s.apiRodadas))
	mux.HandleFunc("GET /api/rodadas/{id}", s.exigirLogin(s.apiRodada))
	mux.HandleFunc("GET /api/rodadas/{id}/itens", s.exigirLogin(s.apiRodadaItens))
	mux.HandleFunc("GET /api/rodadas/{id}/itens/{n}", s.exigirLogin(s.apiRodadaItem))
	mux.HandleFunc("POST /api/rodadas/{id}/parar", s.exigirLogin(s.apiRodadaParar))
	mux.HandleFunc("GET /api/rodadas/{id}/laudo", s.exigirLogin(s.apiRodadaLaudo))
	mux.HandleFunc("GET /api/mapas", s.exigirLogin(s.apiMapas))
	mux.HandleFunc("GET /api/mapas/{id}", s.exigirLogin(s.apiMapa))
	mux.HandleFunc("GET /api/modelos", s.exigirLogin(s.apiModelos))
	mux.HandleFunc("GET /api/modelos/{id}", s.exigirLogin(s.apiModelosVersao))
	mux.HandleFunc("POST /api/modelos/validar", s.exigirLogin(s.apiModelosValidar))
	mux.HandleFunc("POST /api/modelos", s.exigirLogin(s.apiModelosSalvar))
	mux.HandleFunc("GET /api/chamadas", s.exigirLogin(s.apiChamadas))
	mux.HandleFunc("GET /api/chamadas/{id}", s.exigirLogin(s.apiChamada))
	mux.HandleFunc("GET /api/rotas", s.exigirLogin(s.apiRotas))
	mux.HandleFunc("GET /api/integracao/laudos", s.exigirIntegracao(s.apiIntegracaoLaudos))
	// o resto de /api/ é 404 em JSON, nunca a página do site
	mux.HandleFunc("/api/", s.exigirLogin(func(w http.ResponseWriter, r *http.Request) {
		erroPedido(w, http.StatusNotFound, "rota não existe")
	}))
	return s.envoltorio(mux)
}

// Servir escuta até o contexto acabar e então encerra com prazo.
func (s *Servidor) Servir(ctx context.Context) error {
	srv := &http.Server{
		Addr: s.cfg.Escuta, Handler: s.Handler(),
		ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: 120 * time.Second,
	}
	erro := make(chan error, 1)
	go func() { erro <- srv.ListenAndServe() }()
	s.log.Info("web no ar", "escuta", s.cfg.Escuta, "hosts", s.cfg.Hosts)
	select {
	case err := <-erro:
		return err
	case <-ctx.Done():
		fim, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(fim); err != nil {
			return err
		}
		return nil
	}
}

func escreverJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// falhaInterna registra o erro e responde genérico: detalhe interno nunca vai ao navegador.
func (s *Servidor) falhaInterna(w http.ResponseWriter, r *http.Request, err error) {
	s.log.Error("erro interno", "caminho", r.URL.Path, "erro", err)
	escreverJSON(w, http.StatusInternalServerError, map[string]string{"erro": "erro interno"})
}

func (s *Servidor) renderizar(w http.ResponseWriter, nome string, dados any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := s.telas.ExecuteTemplate(w, nome, dados); err != nil {
		s.log.Error("renderizar", "tela", nome, "erro", err)
	}
}

func (s *Servidor) saude(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	if err := s.db.PingContext(ctx); err != nil {
		s.log.Error("saude", "erro", err)
		http.Error(w, "banco indisponível", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("ok\n"))
}

func (s *Servidor) telaEntrar(w http.ResponseWriter, r *http.Request) {
	s.renderizar(w, "entrar.html", map[string]any{"Versao": versao.Versao})
}

func (s *Servidor) entrar(w http.ResponseWriter, r *http.Request) {
	if !s.origemConfere(r) {
		http.Error(w, "origem não permitida", http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	if !igual(r.PostFormValue("token"), s.token) {
		time.Sleep(500 * time.Millisecond)
		s.log.Warn("login recusado", "remoto", r.RemoteAddr)
		w.WriteHeader(http.StatusUnauthorized)
		s.renderizar(w, "entrar.html", map[string]any{"Versao": versao.Versao, "Erro": "Token inválido."})
		return
	}
	s.criarSessao(w, r)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Servidor) sair(w http.ResponseWriter, r *http.Request) {
	apagarSessao(w)
	escreverJSON(w, http.StatusOK, map[string]string{"ok": "saiu"})
}

func (s *Servidor) painel(w http.ResponseWriter, r *http.Request) {
	s.renderizar(w, "app.html", map[string]any{"Versao": versao.Versao})
}

type componenteVisto struct {
	store.Componente
	IdadeSegundos int64 `json:"idade_segundos"`
	Vivo          bool  `json:"vivo"`
}

func (s *Servidor) apiEstado(w http.ResponseWriter, r *http.Request) {
	comps, err := store.ListarComponentes(r.Context(), s.db)
	if err != nil {
		s.falhaInterna(w, r, err)
		return
	}
	jobs, err := fila.Listar(r.Context(), s.db, 20)
	if err != nil {
		s.falhaInterna(w, r, err)
		return
	}
	vistos := make([]componenteVisto, 0, len(comps))
	for _, c := range comps {
		idade := time.Since(c.AtualizadoEm)
		vistos = append(vistos, componenteVisto{Componente: c, IdadeSegundos: int64(idade.Seconds()), Vivo: idade < PulsoMaximo})
	}
	if jobs == nil {
		jobs = []fila.Job{}
	}
	painel, err := s.apiPainel(r.Context())
	if err != nil {
		s.falhaInterna(w, r, err)
		return
	}
	escreverJSON(w, http.StatusOK, map[string]any{
		"versao": versao.Versao, "agora": time.Now().UTC(), "componentes": vistos, "jobs": jobs,
		"rodada_viva": painel["rodada_viva"], "candidatas": painel["candidatas"],
	})
}

func (s *Servidor) apiCriarJob(w http.ResponseWriter, r *http.Request) {
	var pedido struct {
		Tipo       string          `json:"tipo"`
		Parametros json.RawMessage `json:"parametros"`
	}
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(&pedido); err != nil {
		escreverJSON(w, http.StatusBadRequest, map[string]string{"erro": "JSON inválido"})
		return
	}
	if !tiposPermitidos[pedido.Tipo] {
		escreverJSON(w, http.StatusBadRequest, map[string]string{"erro": "tipo de job não permitido"})
		return
	}
	params, err := lerPedido(pedido.Tipo, pedido.Parametros)
	if err != nil {
		escreverJSON(w, http.StatusBadRequest, map[string]string{"erro": err.Error()})
		return
	}
	id, err := fila.Enfileirar(r.Context(), s.db, pedido.Tipo, params)
	if err != nil {
		s.falhaInterna(w, r, err)
		return
	}
	s.log.Info("job enfileirado pelo site", "id", id, "tipo", pedido.Tipo)
	escreverJSON(w, http.StatusAccepted, map[string]any{"id": id})
}

func (s *Servidor) apiJob(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		escreverJSON(w, http.StatusBadRequest, map[string]string{"erro": "id inválido"})
		return
	}
	j, err := fila.Obter(r.Context(), s.db, id)
	if err != nil {
		s.falhaInterna(w, r, err)
		return
	}
	if j == nil {
		escreverJSON(w, http.StatusNotFound, map[string]string{"erro": "job não existe"})
		return
	}
	eventos, err := fila.Eventos(r.Context(), s.db, id, 0, 500)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		s.falhaInterna(w, r, err)
		return
	}
	if eventos == nil {
		eventos = []fila.Evento{}
	}
	escreverJSON(w, http.StatusOK, map[string]any{"job": j, "eventos": eventos})
}
