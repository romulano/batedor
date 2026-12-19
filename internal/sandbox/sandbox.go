// Package sandbox roda comandos de acoplador em containers de uso único, SEMPRE pelo proxy e com
// as travas do docker.Rodar (sem rede por padrão, raiz só leitura, sem capabilities). Também
// traduz caminhos da pasta de dados do worker (/dados/...) para o caminho do HOST, que é o que o
// Docker entende ao montar.
package sandbox

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"batedor/internal/docker"
)

type Sandbox struct {
	Docker    *docker.Cliente
	Dados     string // pasta de dados como o worker a vê
	DadosHost string // a mesma pasta no host
}

// Host traduz um caminho sob Dados para o caminho no host. Recusa o que estiver fora.
func (s *Sandbox) Host(p string) (string, error) {
	limpo := filepath.Clean(p)
	if limpo != s.Dados && !strings.HasPrefix(limpo, s.Dados+string(filepath.Separator)) {
		return "", fmt.Errorf("caminho %q fora da pasta de dados", p)
	}
	if s.DadosHost == "" {
		return "", fmt.Errorf("BATEDOR_DADOS_HOST não configurado: não sei montar %q", p)
	}
	return filepath.Join(s.DadosHost, strings.TrimPrefix(limpo, s.Dados)), nil
}

// Comando de acoplador a rodar.
type Comando struct {
	Digest  string   // a imagem, pelo id sha256 (nunca pela tag: a aprovada é a que roda)
	Comando string   // um dos comandos do contrato
	Args    []string // argumentos extras
	Alvo    string   // pasta (sob Dados) montada em /alvo, só leitura; "" = nenhuma
	Saida   string   // pasta (sob Dados) montada em /saida; "" = nenhuma
	Extras  []docker.Montagem
	Rodada  string
	Tempo   time.Duration
	Memoria int64
	CPUs    float64
	Pids    int64
	Rede    string
	Env     []string
	// TmpfsTam: tamanho do /tmp (padrão 256m); o preparo do lab precisa de mais (cache do composer).
	TmpfsTam string
	// Aliases: nome do container na rede do lab (servidor HTTP).
	Aliases []string
}

var comandoValido = regexp.MustCompile(`^[a-z][a-z-]{0,30}$`)

// Usuario: o mesmo do worker, para o que o acoplador grava em /saida ficar do Batedor.
func Usuario() string { return fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()) }

// Rodar executa o comando e devolve o resultado do container.
func (s *Sandbox) Rodar(ctx context.Context, c Comando) (docker.Resultado, error) {
	e, err := s.execucao(c)
	if err != nil {
		return docker.Resultado{}, err
	}
	return s.Docker.Rodar(ctx, e)
}

// Iniciar sobe o comando em segundo plano (o servidor do lab); a limpeza é pela rodada.
func (s *Sandbox) Iniciar(ctx context.Context, c Comando, nome string) (string, error) {
	e, err := s.execucao(c)
	if err != nil {
		return "", err
	}
	return s.Docker.Iniciar(ctx, e, nome)
}

func (s *Sandbox) execucao(c Comando) (docker.Execucao, error) {
	if !comandoValido.MatchString(c.Comando) {
		return docker.Execucao{}, fmt.Errorf("comando de acoplador inválido: %q", c.Comando)
	}
	var mont []docker.Montagem
	if c.Alvo != "" {
		h, err := s.Host(c.Alvo)
		if err != nil {
			return docker.Execucao{}, err
		}
		mont = append(mont, docker.Montagem{Origem: h, Destino: "/alvo", SomenteLeitura: true})
	}
	if c.Saida != "" {
		if err := os.MkdirAll(c.Saida, 0o750); err != nil {
			return docker.Execucao{}, err
		}
		h, err := s.Host(c.Saida)
		if err != nil {
			return docker.Execucao{}, err
		}
		mont = append(mont, docker.Montagem{Origem: h, Destino: "/saida"})
	}
	for _, m := range c.Extras {
		h, err := s.Host(m.Origem)
		if err != nil {
			return docker.Execucao{}, err
		}
		mont = append(mont, docker.Montagem{Origem: h, Destino: m.Destino, SomenteLeitura: m.SomenteLeitura})
	}
	tempo := c.Tempo
	if tempo <= 0 {
		tempo = 10 * time.Minute
	}
	mem := c.Memoria
	if mem <= 0 {
		mem = 2 << 30
	}
	pids := c.Pids
	if pids <= 0 {
		pids = 256
	}
	tam := c.TmpfsTam
	if !tamanhoValido.MatchString(tam) {
		tam = "256m"
	}
	return docker.Execucao{
		Imagem: c.Digest, Comando: append([]string{c.Comando}, c.Args...), Usuario: Usuario(),
		Env: append([]string{"BATEDOR_CONTRATO=1"}, c.Env...), Rodada: c.Rodada, Rede: c.Rede,
		Montagens: mont, MemoriaBytes: mem, CPUs: c.CPUs, Pids: pids, Tempo: tempo, LimiteSaida: 4 << 20,
		Tmpfs:   map[string]string{"/tmp": "rw,noexec,nosuid,size=" + tam},
		Aliases: c.Aliases,
	}, nil
}

var tamanhoValido = regexp.MustCompile(`^[1-9][0-9]{0,4}[mg]$`)

// ErroComando resume uma saída ruim de comando de acoplador.
func ErroComando(c string, r docker.Resultado) error {
	if r.EstourouTempo {
		return fmt.Errorf("acoplador: %s estourou o tempo", c)
	}
	msg := strings.TrimSpace(r.Erro)
	if len(msg) > 600 {
		msg = msg[len(msg)-600:]
	}
	if msg == "" {
		msg = strings.TrimSpace(r.Saida)
		if len(msg) > 600 {
			msg = msg[:600]
		}
	}
	return fmt.Errorf("acoplador: %s saiu com código %d: %s", c, r.Codigo, msg)
}

// JSONDaSaida decodifica o JSON que o comando imprimiu na saída padrão.
func JSONDaSaida(r docker.Resultado, v any) error {
	s := strings.TrimSpace(r.Saida)
	if s == "" {
		return fmt.Errorf("saída padrão vazia")
	}
	return json.Unmarshal([]byte(s), v)
}
