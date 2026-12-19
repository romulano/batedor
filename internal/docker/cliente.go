// Package docker é um cliente mínimo da Docker Engine API. No worker ele fala com o proxy
// (http://proxy-docker:2375), nunca com o socket. Rodar() aplica SEMPRE as travas do sandbox.
package docker

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const (
	RotuloGerenciado = "batedor.gerenciado"
	RotuloRodada     = "batedor.rodada"
)

type Cliente struct {
	base *url.URL
	http *http.Client
}

// Novo aceita "unix:///caminho/docker.sock" ou "http://host:porta".
func Novo(endereco string) (*Cliente, error) {
	u, err := url.Parse(endereco)
	if err != nil {
		return nil, fmt.Errorf("endereço do Docker inválido: %w", err)
	}
	switch u.Scheme {
	case "unix":
		sock := u.Path
		tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", sock)
		}}
		return &Cliente{base: &url.URL{Scheme: "http", Host: "docker"}, http: &http.Client{Transport: tr}}, nil
	case "http":
		return &Cliente{base: &url.URL{Scheme: "http", Host: u.Host}, http: &http.Client{}}, nil
	}
	return nil, fmt.Errorf("endereço do Docker com esquema não suportado: %q", u.Scheme)
}

// ErroAPI é uma resposta de erro da API (ou do proxy, que responde no mesmo formato).
type ErroAPI struct {
	Status   int
	Mensagem string
}

func (e *ErroAPI) Error() string { return fmt.Sprintf("docker %d: %s", e.Status, e.Mensagem) }

func StatusDe(err error) int {
	var e *ErroAPI
	if errors.As(err, &e) {
		return e.Status
	}
	return 0
}

var refValida = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/:@-]*$`)

func validarRef(ref string) error {
	if !refValida.MatchString(ref) || strings.Contains(ref, "..") {
		return fmt.Errorf("referência inválida: %q", ref)
	}
	return nil
}

func (c *Cliente) requisicao(ctx context.Context, metodo, caminho string, q url.Values, corpo any) (*http.Response, error) {
	u := *c.base
	u.Path = caminho
	u.RawQuery = q.Encode()
	var leitor io.Reader
	if corpo != nil {
		b, err := json.Marshal(corpo)
		if err != nil {
			return nil, err
		}
		leitor = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, metodo, u.String(), leitor)
	if err != nil {
		return nil, err
	}
	if corpo != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		var m struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(b, &m) != nil || m.Message == "" {
			m.Message = strings.TrimSpace(string(b))
		}
		return nil, &ErroAPI{Status: resp.StatusCode, Mensagem: m.Message}
	}
	return resp, nil
}

func (c *Cliente) fazer(ctx context.Context, metodo, caminho string, q url.Values, corpo, saida any) error {
	resp, err := c.requisicao(ctx, metodo, caminho, q, corpo)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if saida == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(saida)
}

func (c *Cliente) Ping(ctx context.Context) error {
	return c.fazer(ctx, http.MethodGet, "/_ping", nil, nil, nil)
}

type Versao struct {
	Version    string `json:"Version"`
	APIVersion string `json:"ApiVersion"`
	Os         string `json:"Os"`
	Arch       string `json:"Arch"`
}

func (c *Cliente) Versao(ctx context.Context) (Versao, error) {
	var v Versao
	return v, c.fazer(ctx, http.MethodGet, "/version", nil, nil, &v)
}

type Imagem struct {
	ID     string `json:"Id"`
	Config struct {
		Labels map[string]string `json:"Labels"`
	} `json:"Config"`
}

// InspecionarImagem devolve nil, nil se a imagem não existe localmente.
func (c *Cliente) InspecionarImagem(ctx context.Context, ref string) (*Imagem, error) {
	if err := validarRef(ref); err != nil {
		return nil, err
	}
	var img Imagem
	err := c.fazer(ctx, http.MethodGet, "/images/"+ref+"/json", nil, nil, &img)
	if StatusDe(err) == http.StatusNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &img, nil
}

type Montagem struct {
	Origem         string
	Destino        string
	SomenteLeitura bool
}

// Execucao descreve um container de uso único. Campos zerados recebem os limites padrão.
type Execucao struct {
	Imagem       string
	Comando      []string
	Env          []string
	Usuario      string
	DirTrabalho  string
	Rodada       string
	Rotulos      map[string]string
	Rede         string // vazio = sem rede
	Montagens    []Montagem
	Tmpfs        map[string]string
	MemoriaBytes int64
	CPUs         float64
	Pids         int64
	Tempo        time.Duration
	LimiteSaida  int
	// Aliases: nomes do container na rede `Rede` (só em rede do Batedor, para os serviços do lab).
	Aliases []string
}

type Resultado struct {
	Codigo        int           `json:"codigo"`
	Saida         string        `json:"saida"`
	Erro          string        `json:"erro"`
	Truncado      bool          `json:"truncado"`
	EstourouTempo bool          `json:"estourou_tempo"`
	Duracao       time.Duration `json:"duracao"`
	ErroLimpeza   string        `json:"erro_limpeza,omitempty"`
}

type hostConfig struct {
	NetworkMode    string            `json:"NetworkMode"`
	ReadonlyRootfs bool              `json:"ReadonlyRootfs"`
	CapDrop        []string          `json:"CapDrop"`
	SecurityOpt    []string          `json:"SecurityOpt"`
	Memory         int64             `json:"Memory"`
	MemorySwap     int64             `json:"MemorySwap"`
	NanoCpus       int64             `json:"NanoCpus"`
	PidsLimit      int64             `json:"PidsLimit"`
	Tmpfs          map[string]string `json:"Tmpfs,omitempty"`
	Binds          []string          `json:"Binds,omitempty"`
}

type endpoint struct {
	Aliases []string `json:"Aliases,omitempty"`
}

type redeCriacao struct {
	EndpointsConfig map[string]endpoint `json:"EndpointsConfig"`
}

type criacao struct {
	Image           string            `json:"Image"`
	Cmd             []string          `json:"Cmd,omitempty"`
	Env             []string          `json:"Env,omitempty"`
	User            string            `json:"User,omitempty"`
	WorkingDir      string            `json:"WorkingDir,omitempty"`
	Labels          map[string]string `json:"Labels"`
	NetworkDisabled bool              `json:"NetworkDisabled,omitempty"`
	HostConfig      hostConfig        `json:"HostConfig"`
	Rede            *redeCriacao      `json:"NetworkingConfig,omitempty"`
}

func (e Execucao) corpo() criacao {
	rede := e.Rede
	if rede == "" {
		rede = "none"
	}
	mem := e.MemoriaBytes
	if mem <= 0 {
		mem = 512 << 20
	}
	cpus := e.CPUs
	if cpus <= 0 {
		cpus = 1
	}
	pids := e.Pids
	if pids <= 0 {
		pids = 128
	}
	tmpfs := e.Tmpfs
	if tmpfs == nil {
		tmpfs = map[string]string{"/tmp": "rw,noexec,nosuid,size=64m"}
	}
	rotulos := map[string]string{}
	for k, v := range e.Rotulos {
		rotulos[k] = v
	}
	rotulos[RotuloGerenciado] = "1"
	rotulos[RotuloRodada] = e.Rodada
	var binds []string
	for _, m := range e.Montagens {
		b := m.Origem + ":" + m.Destino
		if m.SomenteLeitura {
			b += ":ro"
		}
		binds = append(binds, b)
	}
	var nc *redeCriacao
	if len(e.Aliases) > 0 && rede != "none" && rede != "bridge" {
		nc = &redeCriacao{EndpointsConfig: map[string]endpoint{rede: {Aliases: e.Aliases}}}
	}
	return criacao{
		Image: e.Imagem, Cmd: e.Comando, Env: e.Env, User: e.Usuario, WorkingDir: e.DirTrabalho,
		Labels: rotulos, NetworkDisabled: rede == "none", Rede: nc,
		HostConfig: hostConfig{
			NetworkMode: rede, ReadonlyRootfs: true, CapDrop: []string{"ALL"},
			SecurityOpt: []string{"no-new-privileges:true"},
			Memory:      mem, MemorySwap: mem, NanoCpus: int64(cpus * 1e9), PidsLimit: pids,
			Tmpfs: tmpfs, Binds: binds,
		},
	}
}

func sufixo() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

var rodadaValida = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{0,62}$`)

// Rodar cria, inicia, espera e apaga um container sandboxado, devolvendo código e saídas.
// O container é removido mesmo em erro ou cancelamento.
func (c *Cliente) Rodar(ctx context.Context, e Execucao) (res Resultado, errFinal error) {
	if !rodadaValida.MatchString(e.Rodada) {
		return res, fmt.Errorf("rodada inválida: %q", e.Rodada)
	}
	if err := validarRef(e.Imagem); err != nil {
		return res, err
	}
	tempo := e.Tempo
	if tempo <= 0 {
		tempo = 5 * time.Minute
	}
	limite := e.LimiteSaida
	if limite <= 0 {
		limite = 1 << 20
	}
	inicio := time.Now()
	var criado struct {
		ID string `json:"Id"`
	}
	nome := "batedor-" + e.Rodada + "-" + sufixo()
	if err := c.fazer(ctx, http.MethodPost, "/containers/create", url.Values{"name": {nome}}, e.corpo(), &criado); err != nil {
		return res, fmt.Errorf("criar container: %w", err)
	}
	defer func() {
		if err := c.Remover(context.Background(), criado.ID); err != nil {
			res.ErroLimpeza = err.Error()
		}
	}()

	if err := c.fazer(ctx, http.MethodPost, "/containers/"+criado.ID+"/start", nil, nil, nil); err != nil {
		return res, fmt.Errorf("iniciar container: %w", err)
	}
	ctxT, cancelar := context.WithTimeout(ctx, tempo)
	defer cancelar()
	var espera struct {
		StatusCode int `json:"StatusCode"`
	}
	err := c.fazer(ctxT, http.MethodPost, "/containers/"+criado.ID+"/wait", url.Values{"condition": {"not-running"}}, nil, &espera)
	switch {
	case err == nil:
		res.Codigo = espera.StatusCode
	case errors.Is(ctxT.Err(), context.DeadlineExceeded) && ctx.Err() == nil:
		res.EstourouTempo = true
		res.Codigo = -1
		ctxK, cancelK := context.WithTimeout(context.Background(), 15*time.Second)
		_ = c.fazer(ctxK, http.MethodPost, "/containers/"+criado.ID+"/kill", nil, nil, nil)
		cancelK()
	default:
		return res, fmt.Errorf("esperar container: %w", err)
	}
	ctxL, cancelL := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancelL()
	resp, err := c.requisicao(ctxL, http.MethodGet, "/containers/"+criado.ID+"/logs", url.Values{"stdout": {"1"}, "stderr": {"1"}}, nil)
	if err != nil {
		return res, fmt.Errorf("ler saída do container: %w", err)
	}
	defer resp.Body.Close()
	res.Saida, res.Erro, res.Truncado, err = SepararFluxos(resp.Body, limite)
	res.Duracao = time.Since(inicio)
	if err != nil {
		return res, fmt.Errorf("ler saída do container: %w", err)
	}
	return res, nil
}

// Iniciar cria e inicia um container que fica rodando (serviço do lab). Quem chama é dono da
// limpeza: LimparRodada no fim, sempre.
func (c *Cliente) Iniciar(ctx context.Context, e Execucao, nome string) (string, error) {
	if !rodadaValida.MatchString(e.Rodada) {
		return "", fmt.Errorf("rodada inválida: %q", e.Rodada)
	}
	if err := validarRef(e.Imagem); err != nil {
		return "", err
	}
	if !rodadaValida.MatchString(nome) {
		return "", fmt.Errorf("nome de serviço inválido: %q", nome)
	}
	var criado struct {
		ID string `json:"Id"`
	}
	n := "batedor-" + e.Rodada + "-" + nome + "-" + sufixo()
	if err := c.fazer(ctx, http.MethodPost, "/containers/create", url.Values{"name": {n}}, e.corpo(), &criado); err != nil {
		return "", fmt.Errorf("criar %s: %w", nome, err)
	}
	if err := c.fazer(ctx, http.MethodPost, "/containers/"+criado.ID+"/start", nil, nil, nil); err != nil {
		_ = c.Remover(context.Background(), criado.ID)
		return "", fmt.Errorf("iniciar %s: %w", nome, err)
	}
	return criado.ID, nil
}

// Logs devolve as últimas linhas (stdout e stderr juntos, nesta ordem) de um container.
func (c *Cliente) Logs(ctx context.Context, id string, linhas int) (string, error) {
	resp, err := c.requisicao(ctx, http.MethodGet, "/containers/"+id+"/logs",
		url.Values{"stdout": {"1"}, "stderr": {"1"}, "tail": {fmt.Sprint(linhas)}}, nil)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	o, e, _, err := SepararFluxos(resp.Body, 1<<20)
	return o + e, err
}

// Estado informa se o container ainda está rodando e o código de saída.
func (c *Cliente) Estado(ctx context.Context, id string) (rodando bool, codigo int, err error) {
	var v struct {
		State struct {
			Running  bool `json:"Running"`
			ExitCode int  `json:"ExitCode"`
		} `json:"State"`
	}
	err = c.fazer(ctx, http.MethodGet, "/containers/"+id+"/json", nil, nil, &v)
	return v.State.Running, v.State.ExitCode, err
}

// CriarRede cria uma rede bridge INTERNA (sem saída para a internet) com o rótulo da rodada.
func (c *Cliente) CriarRede(ctx context.Context, nome, rodada string) (string, error) {
	if !rodadaValida.MatchString(nome) || !rodadaValida.MatchString(rodada) {
		return "", fmt.Errorf("nome de rede ou rodada inválido")
	}
	var r struct {
		ID string `json:"Id"`
	}
	corpo := map[string]any{"Name": nome, "Driver": "bridge", "Internal": true, "CheckDuplicate": true,
		"Labels": map[string]string{RotuloGerenciado: "1", RotuloRodada: rodada}}
	if err := c.fazer(ctx, http.MethodPost, "/networks/create", nil, corpo, &r); err != nil {
		return "", fmt.Errorf("criar rede %s: %w", nome, err)
	}
	return r.ID, nil
}

// RemoverRede apaga a rede ("não existe" conta como apagada).
func (c *Cliente) RemoverRede(ctx context.Context, id string) error {
	err := c.fazer(ctx, http.MethodDelete, "/networks/"+id, nil, nil, nil)
	if StatusDe(err) == http.StatusNotFound {
		return nil
	}
	return err
}

// RedesDaRodada lista as redes com o rótulo da rodada.
func (c *Cliente) RedesDaRodada(ctx context.Context, rodada string) ([]string, error) {
	filtros, _ := json.Marshal(map[string][]string{"label": {RotuloRodada + "=" + rodada}})
	var lista []struct {
		ID   string `json:"Id"`
		Name string `json:"Name"`
	}
	if err := c.fazer(ctx, http.MethodGet, "/networks", url.Values{"filters": {string(filtros)}}, nil, &lista); err != nil {
		return nil, err
	}
	var out []string
	for _, l := range lista {
		out = append(out, l.ID)
	}
	return out, nil
}

// LimparRodada apaga todo container e toda rede com o rótulo da rodada e devolve o que sobrou
// (vazio = limpo).
func (c *Cliente) LimparRodada(ctx context.Context, rodada string) ([]string, error) {
	filtros, _ := json.Marshal(map[string][]string{"label": {RotuloRodada + "=" + rodada}})
	var cs []struct {
		ID string `json:"Id"`
	}
	if err := c.fazer(ctx, http.MethodGet, "/containers/json", url.Values{"all": {"1"}, "filters": {string(filtros)}}, nil, &cs); err != nil {
		return nil, err
	}
	var sobras []string
	for _, x := range cs {
		if err := c.Remover(ctx, x.ID); err != nil {
			sobras = append(sobras, "container "+x.ID[:12]+": "+err.Error())
		}
	}
	redes, err := c.RedesDaRodada(ctx, rodada)
	if err != nil {
		return sobras, err
	}
	for _, r := range redes {
		if err := c.RemoverRede(ctx, r); err != nil {
			sobras = append(sobras, "rede "+r[:12]+": "+err.Error())
		}
	}
	return sobras, nil
}

// Baixar faz o pull de uma imagem (o proxy só deixa as da lista configurada).
func (c *Cliente) Baixar(ctx context.Context, imagem, tag string) error {
	if err := validarRef(imagem + ":" + tag); err != nil {
		return err
	}
	resp, err := c.requisicao(ctx, http.MethodPost, "/images/create", url.Values{"fromImage": {imagem}, "tag": {tag}}, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	dec := json.NewDecoder(resp.Body)
	for {
		var m struct {
			Error string `json:"error"`
		}
		if err := dec.Decode(&m); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if m.Error != "" {
			return fmt.Errorf("baixar %s:%s: %s", imagem, tag, m.Error)
		}
	}
}

// ContainersDaRodada lista (inclusive parados) os containers com o rótulo da rodada.
func (c *Cliente) ContainersDaRodada(ctx context.Context, rodada string) ([]string, error) {
	filtros, _ := json.Marshal(map[string][]string{"label": {RotuloRodada + "=" + rodada}})
	var lista []struct {
		Names []string `json:"Names"`
		State string   `json:"State"`
	}
	if err := c.fazer(ctx, http.MethodGet, "/containers/json", url.Values{"all": {"1"}, "filters": {string(filtros)}}, nil, &lista); err != nil {
		return nil, err
	}
	var nomes []string
	for _, l := range lista {
		nomes = append(nomes, strings.Join(l.Names, ",")+" ("+l.State+")")
	}
	return nomes, nil
}

// Remover apaga o container e seus volumes anônimos, com até 3 tentativas. "Não existe" conta
// como apagado; 409 (remoção já em andamento) espera e confere de novo.
func (c *Cliente) Remover(ctx context.Context, id string) error {
	var err error
	espera := 500 * time.Millisecond
	for tentativa := 1; tentativa <= 3; tentativa++ {
		ctxT, cancel := context.WithTimeout(ctx, 60*time.Second)
		err = c.fazer(ctxT, http.MethodDelete, "/containers/"+id, url.Values{"force": {"1"}, "v": {"1"}}, nil, nil)
		cancel()
		if err == nil || StatusDe(err) == http.StatusNotFound {
			return nil
		}
		// Docker lento: a remoção pedida antes (ou um timeout nosso) continua lá dentro, e o
		// próximo DELETE volta 409 "already in progress". Esperar ela terminar, não desistir.
		if StatusDe(err) == http.StatusConflict || ctxT.Err() != nil {
			if c.esperarSumir(ctx, id, 2*time.Minute) {
				return nil
			}
		}
		if tentativa < 3 {
			time.Sleep(espera)
			espera *= 2
		}
	}
	return fmt.Errorf("remover %s após 3 tentativas: %w", id, err)
}

// esperarSumir consulta o container até ele não existir mais (404) ou o prazo acabar.
func (c *Cliente) esperarSumir(ctx context.Context, id string, prazo time.Duration) bool {
	fim := time.Now().Add(prazo)
	for time.Now().Before(fim) {
		ctxT, cancel := context.WithTimeout(ctx, 15*time.Second)
		err := c.fazer(ctxT, http.MethodGet, "/containers/"+id+"/json", nil, nil, nil)
		cancel()
		if StatusDe(err) == http.StatusNotFound {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(time.Second):
		}
	}
	return false
}

// CriarBruto envia um corpo de criação sem as travas — usado só pelo diagnóstico, para provar
// que o PROXY recusa o que o Batedor nunca deveria pedir. Se a criação passar, o container é
// apagado na hora e o id volta para o chamador registrar a falha.
func (c *Cliente) CriarBruto(ctx context.Context, corpo any) (string, error) {
	var criado struct {
		ID string `json:"Id"`
	}
	if err := c.fazer(ctx, http.MethodPost, "/containers/create", url.Values{"name": {"batedor-teste-" + sufixo()}}, corpo, &criado); err != nil {
		return "", err
	}
	_ = c.Remover(context.Background(), criado.ID)
	return criado.ID, nil
}

type limitado struct {
	buf    bytes.Buffer
	max    int
	cortou bool
}

func (l *limitado) Write(p []byte) (int, error) {
	if resta := l.max - l.buf.Len(); resta > 0 {
		if len(p) > resta {
			l.buf.Write(p[:resta])
			l.cortou = true
		} else {
			l.buf.Write(p)
		}
	} else if len(p) > 0 {
		l.cortou = true
	}
	return len(p), nil
}

// SepararFluxos lê o formato multiplexado da API (cabeçalho de 8 bytes: fluxo, 3 zeros, tamanho)
// e separa stdout de stderr, guardando no máximo `limite` bytes de cada.
func SepararFluxos(r io.Reader, limite int) (saida, erro string, truncado bool, err error) {
	out := &limitado{max: limite}
	errb := &limitado{max: limite}
	cab := make([]byte, 8)
	for {
		if _, e := io.ReadFull(r, cab); e != nil {
			if errors.Is(e, io.EOF) {
				break
			}
			return out.buf.String(), errb.buf.String(), true, e
		}
		n := int64(binary.BigEndian.Uint32(cab[4:]))
		destino := out
		if cab[0] == 2 {
			destino = errb
		}
		if _, e := io.CopyN(destino, r, n); e != nil {
			return out.buf.String(), errb.buf.String(), true, e
		}
	}
	return out.buf.String(), errb.buf.String(), out.cortou || errb.cortou, nil
}
