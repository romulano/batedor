// Comando batedor: um binário só, que sobe como web, worker ou proxy-docker e serve de CLI.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
)

type comando struct {
	nome, uso string
	rodar     func(ctx context.Context, args []string) error
}

var comandos = []comando{
	{"web", "sobe o site (sem acesso ao Docker)", cmdWeb},
	{"worker", "sobe o executor de jobs (fala com o Docker só pelo proxy)", cmdWorker},
	{"proxy-docker", "sobe o proxy que filtra a API do Docker", cmdProxy},
	{"migrar", "aplica as migrações do banco", cmdMigrar},
	{"token", "mostra o token de acesso ao site (cria se não existir)", cmdToken},
	{"estado", "mostra componentes e últimos jobs", cmdEstado},
	{"diagnostico", "enfileira um diagnóstico e espera o resultado", cmdDiagnostico},
	{"sondar", "faz uma chamada real e curta em cada casa do alfred", cmdSondar},
	{"acoplador", "adicionar|listar|testar|aprovar|desativar: integra acopladores só pela imagem", cmdAcoplador},
	{"mapa", "--acoplador NOME (--tag TAG | --retro-todas): mapa de leitura e retro-teste", cmdMapa},
	{"lab", "preparar|controle --acoplador NOME --tag TAG: monta e prova o lab", cmdLab},
	{"rodada", "iniciar|ensaio|listar|estado|laudo|parar: a caça (F5)", cmdRodada},
	{"esperar-portas", "[--tempo 2m] host:porta...: espera serviços (usado dentro da rede do lab)", cmdEsperarPortas},
	{"saude", "--url URL: sai 0 se a URL responder 200 (healthcheck)", cmdSaude},
	{"versao", "mostra a versão", cmdVersao},
}

func ajuda() {
	fmt.Fprintln(os.Stderr, "uso: batedor <comando> [opções]\n\ncomandos:")
	for _, c := range comandos {
		fmt.Fprintf(os.Stderr, "  %-13s %s\n", c.nome, c.uso)
	}
}

func nivelLog() slog.Level {
	switch strings.ToLower(os.Getenv("BATEDOR_LOG")) {
	case "debug":
		return slog.LevelDebug
	case "aviso", "warn":
		return slog.LevelWarn
	case "erro", "error":
		return slog.LevelError
	}
	return slog.LevelInfo
}

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: nivelLog()})))
	if len(os.Args) < 2 {
		ajuda()
		os.Exit(2)
	}
	nome, args := os.Args[1], os.Args[2:]
	if nome == "ajuda" || nome == "-h" || nome == "--help" {
		ajuda()
		return
	}
	ctx, cancelar := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancelar()
	for _, c := range comandos {
		if c.nome == nome {
			if err := c.rodar(ctx, args); err != nil {
				fmt.Fprintln(os.Stderr, "erro:", err)
				var s saidaComCodigo
				if ok := asSaida(err, &s); ok {
					os.Exit(s.codigo)
				}
				os.Exit(1)
			}
			return
		}
	}
	fmt.Fprintf(os.Stderr, "comando desconhecido: %q\n\n", nome)
	ajuda()
	os.Exit(2)
}
