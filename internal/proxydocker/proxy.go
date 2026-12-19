// Package proxydocker é o único processo do Batedor com o socket do Docker. Ele fica numa rede
// interna, alcançável só pelo worker, e decide cada chamada da Engine API: tudo é recusado por
// padrão; o que passa ou é leitura inofensiva, ou cria recurso com as travas do sandbox, ou mexe
// em recurso que já tem o rótulo batedor.gerenciado=1.
package proxydocker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
	"time"
)

const limiteCorpo = 1 << 20

type Proxy struct {
	regras  Regras
	destino *url.URL
	cliente *http.Client
	reverso *httputil.ReverseProxy
	log     *slog.Logger
	rotas   []rota
}

type tipoRecurso int

const (
	recContainer tipoRecurso = iota
	recRede
	recVolume
	recImagem
	recExec
)

type rota struct {
	metodo string
	padrao *regexp.Regexp
	decide func(p *Proxy, r *http.Request, m []string) error
}

// Novo cria o proxy para o socket (unix:///...) ou, nos testes, para uma URL http.
func Novo(upstream string, regras Regras, log *slog.Logger) (*Proxy, error) {
	u, err := url.Parse(upstream)
	if err != nil {
		return nil, err
	}
	var tr http.RoundTripper
	destino := &url.URL{Scheme: "http", Host: "docker"}
	switch u.Scheme {
	case "unix":
		sock := u.Path
		tr = &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", sock)
		}}
	case "http":
		tr = http.DefaultTransport
		destino.Host = u.Host
	default:
		return nil, fmt.Errorf("upstream não suportado: %q", upstream)
	}
	p := &Proxy{regras: regras, destino: destino, cliente: &http.Client{Transport: tr, Timeout: 30 * time.Second}, log: log}
	p.reverso = &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(destino)
			pr.Out.Host = destino.Host
		},
		Transport:     tr,
		FlushInterval: -1,
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			p.log.Error("docker indisponível", "caminho", r.URL.Path, "erro", err)
			escreverErro(w, http.StatusBadGateway, "batedor-proxy: Docker indisponível")
		},
	}
	p.rotas = tabela()
	return p, nil
}

var prefixoVersao = regexp.MustCompile(`^/v[0-9]+\.[0-9]+(/.*)$`)

func semVersao(caminho string) string {
	if m := prefixoVersao.FindStringSubmatch(caminho); m != nil {
		return m[1]
	}
	return caminho
}

func r(metodo, padrao string, f func(p *Proxy, r *http.Request, m []string) error) rota {
	return rota{metodo: metodo, padrao: regexp.MustCompile("^" + padrao + "$"), decide: f}
}

func livre(*Proxy, *http.Request, []string) error { return nil }

func dono(t tipoRecurso, grupo int) func(*Proxy, *http.Request, []string) error {
	return func(p *Proxy, req *http.Request, m []string) error {
		return p.exigirGerenciado(req.Context(), t, m[grupo])
	}
}

func filtrado(p *Proxy, req *http.Request, _ []string) error {
	q, err := ComFiltroGerenciado(req.URL.Query())
	if err != nil {
		return err
	}
	req.URL.RawQuery = q.Encode()
	return nil
}

func comCorpo(f func(p *Proxy, req *http.Request, m []string, corpo []byte) error) func(*Proxy, *http.Request, []string) error {
	return func(p *Proxy, req *http.Request, m []string) error {
		corpo, err := io.ReadAll(io.LimitReader(req.Body, limiteCorpo+1))
		if err != nil {
			return fmt.Errorf("corpo ilegível")
		}
		if len(corpo) > limiteCorpo {
			return fmt.Errorf("corpo grande demais")
		}
		req.Body = io.NopCloser(bytes.NewReader(corpo))
		req.ContentLength = int64(len(corpo))
		return f(p, req, m, corpo)
	}
}

func tabela() []rota {
	const id = `([^/]+)`
	return []rota{
		r("GET", `/_ping`, livre),
		r("HEAD", `/_ping`, livre),
		r("GET", `/version`, livre),

		r("GET", `/images/json`, livre),
		r("GET", `/images/(.+)/json`, livre),
		r("POST", `/images/create`, func(p *Proxy, req *http.Request, _ []string) error {
			return p.regras.ValidarPull(req.URL.Query())
		}),
		r("DELETE", `/images/(.+)`, dono(recImagem, 1)),

		r("GET", `/containers/json`, filtrado),
		r("POST", `/containers/create`, comCorpo(func(p *Proxy, req *http.Request, _ []string, corpo []byte) error {
			return p.regras.ValidarCriacaoContainer(corpo, func(nome string) (bool, error) {
				ok, err := p.gerenciado(req.Context(), recRede, nome)
				if errors.Is(err, errInexistente) {
					return false, nil
				}
				return ok, err
			})
		})),
		r("GET", `/containers/`+id+`/(json|logs|top|stats|changes|archive)`, dono(recContainer, 1)),
		r("HEAD", `/containers/`+id+`/archive`, dono(recContainer, 1)),
		r("PUT", `/containers/`+id+`/archive`, dono(recContainer, 1)),
		r("POST", `/containers/`+id+`/(start|stop|kill|wait|restart|resize)`, dono(recContainer, 1)),
		r("POST", `/containers/`+id+`/exec`, comCorpo(func(p *Proxy, req *http.Request, m []string, corpo []byte) error {
			if err := p.exigirGerenciado(req.Context(), recContainer, m[1]); err != nil {
				return err
			}
			return ValidarExec(corpo)
		})),
		r("DELETE", `/containers/`+id, dono(recContainer, 1)),

		r("POST", `/exec/`+id+`/(start|resize)`, dono(recExec, 1)),
		r("GET", `/exec/`+id+`/json`, dono(recExec, 1)),

		r("GET", `/networks`, filtrado),
		r("GET", `/networks/`+id, dono(recRede, 1)),
		r("POST", `/networks/create`, comCorpo(func(_ *Proxy, _ *http.Request, _ []string, corpo []byte) error {
			return ValidarCriacaoRede(corpo)
		})),
		r("POST", `/networks/`+id+`/(connect|disconnect)`, comCorpo(func(p *Proxy, req *http.Request, m []string, corpo []byte) error {
			if err := p.exigirGerenciado(req.Context(), recRede, m[1]); err != nil {
				return err
			}
			var c struct {
				Container string `json:"Container"`
			}
			if err := json.Unmarshal(corpo, &c); err != nil {
				return fmt.Errorf("corpo ilegível")
			}
			return p.exigirGerenciado(req.Context(), recContainer, c.Container)
		})),
		r("DELETE", `/networks/`+id, dono(recRede, 1)),

		r("GET", `/volumes`, filtrado),
		r("POST", `/volumes/create`, comCorpo(func(_ *Proxy, _ *http.Request, _ []string, corpo []byte) error {
			return ValidarCriacaoVolume(corpo)
		})),
		r("GET", `/volumes/`+id, dono(recVolume, 1)),
		r("DELETE", `/volumes/`+id, dono(recVolume, 1)),
	}
}

func (p *Proxy) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	caminho := semVersao(req.URL.Path)
	var motivo string
	permitido, inexistente := false, false
	for _, rt := range p.rotas {
		if rt.metodo != req.Method {
			continue
		}
		m := rt.padrao.FindStringSubmatch(caminho)
		if m == nil {
			continue
		}
		if err := rt.decide(p, req, m); err != nil {
			motivo = err.Error()
			inexistente = errors.Is(err, errInexistente)
		} else {
			permitido = true
		}
		break
	}
	if !permitido {
		if motivo == "" {
			motivo = "operação fora da lista permitida"
		}
		if inexistente {
			// Recurso que não existe: 404, como o Docker diria. Não revela nada que o Docker
			// não revelaria, e deixa o cliente distinguir "já sumiu" de "recusado".
			escreverErro(w, http.StatusNotFound, "batedor-proxy: "+motivo)
			return
		}
		p.log.Warn("recusado", "metodo", req.Method, "caminho", req.URL.Path, "motivo", motivo)
		escreverErro(w, http.StatusForbidden, "batedor-proxy: "+motivo)
		return
	}
	p.log.Debug("permitido", "metodo", req.Method, "caminho", req.URL.Path)
	p.reverso.ServeHTTP(w, req)
}

// errInexistente: o recurso não existe no Docker (vira 404, não 403).
var errInexistente = errors.New("recurso inexistente")

func (p *Proxy) exigirGerenciado(ctx context.Context, t tipoRecurso, id string) error {
	ok, err := p.gerenciado(ctx, t, id)
	if err != nil {
		if errors.Is(err, errInexistente) {
			return fmt.Errorf("%q: %w", id, err)
		}
		return fmt.Errorf("não consegui conferir o dono de %q: %w", id, err)
	}
	if !ok {
		return fmt.Errorf("%q não é recurso do Batedor", id)
	}
	return nil
}

// gerenciado inspeciona o recurso no Docker e confere o rótulo. Inexistente = false.
func (p *Proxy) gerenciado(ctx context.Context, t tipoRecurso, id string) (bool, error) {
	valido := idOk(id)
	if t == recImagem {
		valido = imagemOk(id)
	}
	if !valido {
		return false, fmt.Errorf("identificador inválido")
	}
	var caminho string
	switch t {
	case recContainer:
		caminho = "/containers/" + id + "/json"
	case recRede:
		caminho = "/networks/" + id
	case recVolume:
		caminho = "/volumes/" + id
	case recImagem:
		caminho = "/images/" + id + "/json"
	case recExec:
		var e struct {
			ContainerID string `json:"ContainerID"`
		}
		achou, err := p.inspecionar(ctx, "/exec/"+id+"/json", &e)
		if err != nil || !achou {
			return false, err
		}
		return p.gerenciado(ctx, recContainer, e.ContainerID)
	}
	var corpo struct {
		Labels map[string]string `json:"Labels"`
		Config struct {
			Labels map[string]string `json:"Labels"`
		} `json:"Config"`
	}
	achou, err := p.inspecionar(ctx, caminho, &corpo)
	if err != nil || !achou {
		return false, err
	}
	if t == recContainer || t == recImagem {
		return gerenciado(corpo.Config.Labels), nil
	}
	return gerenciado(corpo.Labels), nil
}

func (p *Proxy) inspecionar(ctx context.Context, caminho string, saida any) (bool, error) {
	u := *p.destino
	u.Path = caminho
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return false, err
	}
	resp, err := p.cliente.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return false, errInexistente
	}
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("docker respondeu %d", resp.StatusCode)
	}
	return true, json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(saida)
}

func escreverErro(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"message": msg})
}
