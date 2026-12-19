// Package config lê a configuração SÓ do ambiente. Nenhum caminho, host ou porta fica fixo no
// código: quem os define é o compose (.env). Cada comando carrega apenas o que usa e recusa
// iniciar se faltar algo, dizendo o quê.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Fonte devolve o valor de uma variável; em produção é os.Getenv, nos testes um mapa.
type Fonte func(string) string

type coletor struct {
	get      Fonte
	faltando []string
	invalido []string
}

func (c *coletor) exigir(nome string) string {
	v := strings.TrimSpace(c.get(nome))
	if v == "" {
		c.faltando = append(c.faltando, nome)
	}
	return v
}

func (c *coletor) opcional(nome, padrao string) string {
	if v := strings.TrimSpace(c.get(nome)); v != "" {
		return v
	}
	return padrao
}

func (c *coletor) caminhoAbsoluto(nome string) string {
	v := c.exigir(nome)
	if v != "" && !filepath.IsAbs(v) {
		c.invalido = append(c.invalido, nome+" precisa ser caminho absoluto")
	}
	return filepath.Clean(v)
}

func (c *coletor) duracao(nome string, padrao time.Duration) time.Duration {
	v := strings.TrimSpace(c.get(nome))
	if v == "" {
		return padrao
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		c.invalido = append(c.invalido, nome+" precisa ser duração positiva (ex.: 15s)")
		return padrao
	}
	return d
}

func (c *coletor) erro() error {
	var partes []string
	if len(c.faltando) > 0 {
		partes = append(partes, "configuração ausente: "+strings.Join(c.faltando, ", "))
	}
	if len(c.invalido) > 0 {
		partes = append(partes, "configuração inválida: "+strings.Join(c.invalido, "; "))
	}
	if len(partes) == 0 {
		return nil
	}
	return fmt.Errorf("%s", strings.Join(partes, " | "))
}

// Lista separa valores por vírgula, sem vazios.
func Lista(v string) []string {
	var saida []string
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			saida = append(saida, p)
		}
	}
	return saida
}

// Base serve aos comandos que só precisam do volume de dados (migrar, token, estado, diagnostico).
type Base struct {
	Dados string
}

func CarregarBase(get Fonte) (Base, error) {
	c := &coletor{get: get}
	b := Base{Dados: c.caminhoAbsoluto("BATEDOR_DADOS")}
	return b, c.erro()
}

type Web struct {
	Dados  string
	Escuta string
	Hosts  []string
}

func CarregarWeb(get Fonte) (Web, error) {
	c := &coletor{get: get}
	w := Web{
		Dados:  c.caminhoAbsoluto("BATEDOR_DADOS"),
		Escuta: c.exigir("BATEDOR_WEB_ESCUTA"),
		Hosts:  Lista(c.exigir("BATEDOR_WEB_HOSTS")),
	}
	return w, c.erro()
}

type Worker struct {
	Dados     string
	DockerURL string
	AlfredURL string
	// AlfredToken: arquivo com o token do alfred (só o worker lê; acoplador nunca recebe).
	AlfredToken string
	Imagem      string
	Nome        string
	// DadosHost: a mesma pasta de dados vista pelo host (o Docker monta caminhos do host).
	DadosHost string
	// TiposAcoplador: tipos de acoplador aceitos no manifesto.
	TiposAcoplador []string
	Intervalo      time.Duration
	Pulso          time.Duration
}

func CarregarWorker(get Fonte) (Worker, error) {
	c := &coletor{get: get}
	nome := c.opcional("BATEDOR_WORKER_NOME", "")
	if nome == "" {
		h, _ := os.Hostname()
		nome = "worker-" + h
	}
	w := Worker{
		Dados:     c.caminhoAbsoluto("BATEDOR_DADOS"),
		DockerURL: c.exigir("BATEDOR_DOCKER_URL"),
		AlfredURL: strings.TrimRight(c.exigir("BATEDOR_ALFRED_URL"), "/"),
		Imagem:    c.exigir("BATEDOR_IMAGEM"),
		Nome:      nome,
		Intervalo: c.duracao("BATEDOR_WORKER_INTERVALO", 2*time.Second),
		Pulso:     c.duracao("BATEDOR_WORKER_PULSO", 15*time.Second),
	}
	w.DadosHost = c.opcional("BATEDOR_DADOS_HOST", "")
	w.TiposAcoplador = Lista(c.opcional("BATEDOR_TIPOS_ACOPLADOR", "linguagem,framework"))
	w.AlfredToken = c.opcional("BATEDOR_ALFRED_TOKEN_ARQUIVO", "")
	if w.AlfredToken == "" && w.Dados != "" {
		w.AlfredToken = filepath.Join(w.Dados, "segredos", "alfred.token")
	}
	return w, c.erro()
}

type Proxy struct {
	Escuta      string
	Socket      string
	Montagens   []string
	ImagensPull []string
}

func CarregarProxy(get Fonte) (Proxy, error) {
	c := &coletor{get: get}
	p := Proxy{
		Escuta:      c.exigir("BATEDOR_PROXY_ESCUTA"),
		Socket:      c.caminhoAbsoluto("BATEDOR_PROXY_SOCKET"),
		ImagensPull: Lista(c.opcional("BATEDOR_PROXY_IMAGENS_PULL", "")),
	}
	for _, m := range Lista(c.exigir("BATEDOR_PROXY_MONTAGENS")) {
		m = filepath.Clean(m)
		if !filepath.IsAbs(m) || m == "/" {
			c.invalido = append(c.invalido, "BATEDOR_PROXY_MONTAGENS: "+m+" precisa ser absoluto e não pode ser a raiz")
			continue
		}
		p.Montagens = append(p.Montagens, m)
	}
	return p, c.erro()
}
