package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"batedor/internal/config"
	"batedor/internal/estados"
	"batedor/internal/fila"
	"batedor/internal/proxydocker"
	"batedor/internal/store"
	"batedor/internal/versao"
	"batedor/internal/web"
	"batedor/internal/worker"
)

type saidaComCodigo struct {
	codigo int
	msg    string
}

func (s saidaComCodigo) Error() string { return s.msg }

func asSaida(err error, alvo *saidaComCodigo) bool { return errors.As(err, alvo) }

func semArgs(nome string, args []string) error {
	fs := flag.NewFlagSet(nome, flag.ContinueOnError)
	return fs.Parse(args)
}

func cmdVersao(_ context.Context, args []string) error {
	if err := semArgs("versao", args); err != nil {
		return err
	}
	fmt.Println("batedor", versao.Versao)
	return nil
}

func cmdWeb(ctx context.Context, args []string) error {
	if err := semArgs("web", args); err != nil {
		return err
	}
	cfg, err := config.CarregarWeb(os.Getenv)
	if err != nil {
		return err
	}
	db, err := store.Abrir(ctx, cfg.Dados)
	if err != nil {
		return err
	}
	defer db.Close()
	token, err := web.GarantirToken(cfg.Dados)
	if err != nil {
		return fmt.Errorf("token da web: %w", err)
	}
	s, err := web.Novo(cfg, db, token, slog.Default().With("papel", "web"))
	if err != nil {
		return err
	}
	return s.Servir(ctx)
}

func cmdWorker(ctx context.Context, args []string) error {
	if err := semArgs("worker", args); err != nil {
		return err
	}
	cfg, err := config.CarregarWorker(os.Getenv)
	if err != nil {
		return err
	}
	db, err := store.Abrir(ctx, cfg.Dados)
	if err != nil {
		return err
	}
	defer db.Close()
	w, err := worker.Novo(cfg, db, slog.Default().With("papel", "worker"))
	if err != nil {
		return err
	}
	return w.Rodar(ctx)
}

func cmdProxy(ctx context.Context, args []string) error {
	if err := semArgs("proxy-docker", args); err != nil {
		return err
	}
	cfg, err := config.CarregarProxy(os.Getenv)
	if err != nil {
		return err
	}
	log := slog.Default().With("papel", "proxy-docker")
	p, err := proxydocker.Novo("unix://"+cfg.Socket, proxydocker.Regras{Montagens: cfg.Montagens, ImagensPull: cfg.ImagensPull}, log)
	if err != nil {
		return err
	}
	srv := &http.Server{Addr: cfg.Escuta, Handler: p, ReadHeaderTimeout: 10 * time.Second}
	erro := make(chan error, 1)
	go func() { erro <- srv.ListenAndServe() }()
	log.Info("proxy no ar", "escuta", cfg.Escuta, "montagens", cfg.Montagens, "imagens_pull", cfg.ImagensPull)
	select {
	case err := <-erro:
		return err
	case <-ctx.Done():
		fim, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(fim)
	}
}

func base() (config.Base, error) { return config.CarregarBase(os.Getenv) }

func cmdMigrar(ctx context.Context, args []string) error {
	if err := semArgs("migrar", args); err != nil {
		return err
	}
	cfg, err := base()
	if err != nil {
		return err
	}
	db, err := store.Abrir(ctx, cfg.Dados)
	if err != nil {
		return err
	}
	defer db.Close()
	fmt.Println("migrações em dia")
	return nil
}

func cmdToken(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("token", flag.ContinueOnError)
	integ := fs.Bool("integracao", false, "o token SÓ DE LEITURA do Sentinela (abre só /api/integracao/laudos)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := base()
	if err != nil {
		return err
	}
	garantir := web.GarantirToken
	if *integ {
		garantir = web.GarantirTokenIntegracao
	}
	t, err := garantir(cfg.Dados)
	if err != nil {
		return err
	}
	fmt.Println(t)
	return nil
}

func cmdEstado(ctx context.Context, args []string) error {
	if err := semArgs("estado", args); err != nil {
		return err
	}
	cfg, err := base()
	if err != nil {
		return err
	}
	db, err := store.Abrir(ctx, cfg.Dados)
	if err != nil {
		return err
	}
	defer db.Close()
	comps, err := store.ListarComponentes(ctx, db)
	if err != nil {
		return err
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "COMPONENTE\tPAPEL\tVERSÃO\tÚLTIMA NOTÍCIA\tESTADO")
	for _, c := range comps {
		fmt.Fprintf(tw, "%s\t%s\t%s\thá %s\t%s\n", c.Nome, c.Papel, c.Versao,
			time.Since(c.AtualizadoEm).Round(time.Second), string(c.Estado))
	}
	tw.Flush()
	jobs, err := fila.Listar(ctx, db, 10)
	if err != nil {
		return err
	}
	fmt.Println()
	tw = tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "JOB\tTIPO\tESTADO\tWORKER\tCRIADO\tERRO")
	for _, j := range jobs {
		fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\t%s\n", j.ID, j.Tipo, j.Estado, j.Worker,
			j.CriadoEm.Local().Format("02/01 15:04:05"), j.Erro)
	}
	return tw.Flush()
}

func cmdDiagnostico(ctx context.Context, args []string) error {
	return verificacoesPorJob(ctx, "diagnostico", "diagnóstico", args)
}

// cmdSondar faz uma chamada real e curta em cada casa do arauto (prova de vida do LLM).
func cmdSondar(ctx context.Context, args []string) error {
	return verificacoesPorJob(ctx, "sondar_arauto", "sondagem do arauto", args)
}

func verificacoesPorJob(ctx context.Context, tipo, rotulo string, args []string) error {
	fs := flag.NewFlagSet(tipo, flag.ContinueOnError)
	espera := fs.Duration("espera", 5*time.Minute, "quanto esperar o worker terminar")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := base()
	if err != nil {
		return err
	}
	db, err := store.Abrir(ctx, cfg.Dados)
	if err != nil {
		return err
	}
	defer db.Close()
	j, err := enfileirarEEsperar(ctx, db, tipo, rotulo, nil, *espera)
	if err != nil {
		return err
	}
	var r worker.ResultadoDiagnostico
	if err := json.Unmarshal(j.Resultado, &r); err != nil {
		return err
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "VERIFICAÇÃO\tRESULTADO\tDETALHE")
	for _, v := range r.Verificacoes {
		fmt.Fprintf(tw, "%s\t%s\t%s\n", v.Nome, v.Resultado, v.Detalhe)
	}
	tw.Flush()
	if r.Resumo == nil {
		r.Resumo = map[estados.Resultado]int{}
		for _, v := range r.Verificacoes {
			r.Resumo[v.Resultado]++
		}
	}
	if n := r.Resumo[estados.Reprovou]; n > 0 {
		return saidaComCodigo{1, fmt.Sprintf("%d verificação(ões) REPROVADA(S)", n)}
	}
	if n := r.Resumo[estados.Indisponivel] + r.Resumo[estados.NaoAvaliado]; n > 0 {
		return saidaComCodigo{2, fmt.Sprintf("nada reprovado, mas %d verificação(ões) indisponível(is) ou não avaliada(s) — isso não é aprovação", n)}
	}
	fmt.Println("tudo passou")
	return nil
}

// enfileirarEEsperar põe um job na fila e espera o worker terminar (com eventos na tela).
func enfileirarEEsperar(ctx context.Context, db *sql.DB, tipo, rotulo string, params any, espera time.Duration) (*fila.Job, error) {
	id, err := fila.Enfileirar(ctx, db, tipo, params)
	if err != nil {
		return nil, err
	}
	fmt.Printf("%s enfileirado: job %d — aguardando o worker…\n", rotulo, id)
	limite := time.Now().Add(espera)
	var visto int64
	for {
		evs, err := fila.Eventos(ctx, db, id, visto, 100)
		if err == nil {
			for _, e := range evs {
				visto = e.ID
				fmt.Printf("  [%s] %s\n", e.Nivel, e.Mensagem)
			}
		}
		j, err := fila.Obter(ctx, db, id)
		if err != nil {
			return nil, err
		}
		if j.Estado != fila.Pendente && j.Estado != fila.Rodando {
			if j.Estado != fila.Concluido {
				return j, fmt.Errorf("job %d terminou em %s: %s", id, j.Estado, j.Erro)
			}
			return j, nil
		}
		if time.Now().After(limite) {
			return nil, saidaComCodigo{3, fmt.Sprintf("o worker não terminou o job %d em %s (ele está de pé?)", id, espera)}
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

func cmdSaude(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("saude", flag.ContinueOnError)
	u := fs.String("url", "", "URL a conferir")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if !strings.HasPrefix(*u, "http://") {
		return fmt.Errorf("--url http://... obrigatório")
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, *u, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s respondeu %d", *u, resp.StatusCode)
	}
	return nil
}

// cmdEsperarPortas: roda DENTRO da rede interna de um lab sob medida (pela imagem do Batedor) e
// espera cada host:porta aceitar conexão. Sai 1 se algum não responder no tempo.
func cmdEsperarPortas(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("esperar-portas", flag.ContinueOnError)
	tempo := fs.Duration("tempo", 2*time.Minute, "quanto esperar no total")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return saidaComCodigo{2, "uso: batedor esperar-portas [--tempo 2m] host:porta..."}
	}
	limite := time.Now().Add(*tempo)
	for _, alvo := range fs.Args() {
		if _, _, err := net.SplitHostPort(alvo); err != nil {
			return saidaComCodigo{2, "alvo inválido: " + alvo}
		}
		for {
			c, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "tcp", alvo)
			if err == nil {
				c.Close()
				fmt.Println("PRONTO", alvo)
				break
			}
			if time.Now().After(limite) {
				return saidaComCodigo{1, "SEM_RESPOSTA " + alvo}
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(300 * time.Millisecond):
			}
		}
	}
	return nil
}
