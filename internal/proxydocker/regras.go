package proxydocker

import (
	"encoding/json"
	"fmt"
	"net/url"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	rotuloGerenciado = "batedor.gerenciado"
	prefixoVolume    = "batedor-"
)

// Regras vêm da configuração do proxy.
type Regras struct {
	// Montagens: prefixos de caminho do HOST que um container pode montar (bind).
	Montagens []string
	// ImagensPull: padrões (path.Match) de "imagem:tag" que podem ser baixados. Vazio = nenhum.
	ImagensPull []string
}

var (
	idValido     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)
	imagemValida = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/:@-]{0,255}$`)
	socketDocker = regexp.MustCompile(`(^|/)docker\.sock$`)
)

func idOk(id string) bool { return idValido.MatchString(id) && !strings.Contains(id, "..") }

func imagemOk(ref string) bool { return imagemValida.MatchString(ref) && !strings.Contains(ref, "..") }

func gerenciado(rotulos map[string]string) bool { return rotulos[rotuloGerenciado] == "1" }

type montagem struct {
	Type     string `json:"Type"`
	Source   string `json:"Source"`
	Target   string `json:"Target"`
	ReadOnly bool   `json:"ReadOnly"`
}

type criarContainer struct {
	Image      string            `json:"Image"`
	Labels     map[string]string `json:"Labels"`
	HostConfig struct {
		Privileged        bool                       `json:"Privileged"`
		NetworkMode       string                     `json:"NetworkMode"`
		PidMode           string                     `json:"PidMode"`
		IpcMode           string                     `json:"IpcMode"`
		UTSMode           string                     `json:"UTSMode"`
		UsernsMode        string                     `json:"UsernsMode"`
		CgroupnsMode      string                     `json:"CgroupnsMode"`
		CapAdd            []string                   `json:"CapAdd"`
		CapDrop           []string                   `json:"CapDrop"`
		Devices           []json.RawMessage          `json:"Devices"`
		DeviceRequests    []json.RawMessage          `json:"DeviceRequests"`
		DeviceCgroupRules []string                   `json:"DeviceCgroupRules"`
		SecurityOpt       []string                   `json:"SecurityOpt"`
		ReadonlyRootfs    bool                       `json:"ReadonlyRootfs"`
		Binds             []string                   `json:"Binds"`
		Mounts            []montagem                 `json:"Mounts"`
		VolumesFrom       []string                   `json:"VolumesFrom"`
		Links             []string                   `json:"Links"`
		PortBindings      map[string]json.RawMessage `json:"PortBindings"`
		PublishAllPorts   bool                       `json:"PublishAllPorts"`
		Sysctls           map[string]string          `json:"Sysctls"`
		Runtime           string                     `json:"Runtime"`
		OomKillDisable    *bool                      `json:"OomKillDisable"`
		Memory            int64                      `json:"Memory"`
		PidsLimit         *int64                     `json:"PidsLimit"`
	} `json:"HostConfig"`
	NetworkingConfig struct {
		EndpointsConfig map[string]json.RawMessage `json:"EndpointsConfig"`
	} `json:"NetworkingConfig"`
}

// redeGerenciada responde se uma rede (nome ou id) existe e tem o rótulo do Batedor.
type redeGerenciada func(nome string) (bool, error)

func modoHost(m string) bool { return m == "host" || strings.HasPrefix(m, "container:") }

func contem(lista []string, alvo string) bool {
	for _, v := range lista {
		if strings.EqualFold(strings.TrimSpace(v), alvo) {
			return true
		}
	}
	return false
}

func (r Regras) origemPermitida(origem string) error {
	if !filepath.IsAbs(origem) {
		if !strings.HasPrefix(origem, prefixoVolume) {
			return fmt.Errorf("volume nomeado %q fora do prefixo %q", origem, prefixoVolume)
		}
		return nil
	}
	limpo := filepath.Clean(origem)
	if socketDocker.MatchString(limpo) {
		return fmt.Errorf("montar o socket do Docker é proibido")
	}
	for _, p := range r.Montagens {
		if limpo == p || strings.HasPrefix(limpo, p+"/") {
			return nil
		}
	}
	return fmt.Errorf("montagem de %q fora das pastas permitidas", limpo)
}

func (r Regras) validarRede(modo string, eGerenciada redeGerenciada) error {
	switch modo {
	case "", "none", "bridge", "default":
		return nil
	}
	if modoHost(modo) {
		return fmt.Errorf("NetworkMode %q é proibido", modo)
	}
	ok, err := eGerenciada(modo)
	if err != nil {
		return fmt.Errorf("não consegui conferir a rede %q: %w", modo, err)
	}
	if !ok {
		return fmt.Errorf("rede %q não é do Batedor", modo)
	}
	return nil
}

// ValidarCriacaoContainer aplica as travas obrigatórias a POST /containers/create.
func (r Regras) ValidarCriacaoContainer(corpo []byte, eGerenciada redeGerenciada) error {
	var c criarContainer
	if err := json.Unmarshal(corpo, &c); err != nil {
		return fmt.Errorf("corpo de criação ilegível: %w", err)
	}
	h := c.HostConfig
	switch {
	case !gerenciado(c.Labels):
		return fmt.Errorf("container sem o rótulo %s=1", rotuloGerenciado)
	case !imagemOk(c.Image):
		return fmt.Errorf("imagem inválida: %q", c.Image)
	case h.Privileged:
		return fmt.Errorf("modo privilegiado é proibido")
	case modoHost(h.PidMode), modoHost(h.IpcMode), modoHost(h.UTSMode), h.UsernsMode == "host", h.CgroupnsMode == "host":
		return fmt.Errorf("compartilhar namespace do host é proibido")
	case len(h.CapAdd) > 0:
		return fmt.Errorf("CapAdd é proibido")
	case !contem(h.CapDrop, "ALL"):
		return fmt.Errorf("CapDrop precisa conter ALL")
	case !contem(h.SecurityOpt, "no-new-privileges") && !contem(h.SecurityOpt, "no-new-privileges:true"):
		return fmt.Errorf("SecurityOpt precisa de no-new-privileges")
	case !h.ReadonlyRootfs:
		return fmt.Errorf("ReadonlyRootfs precisa ser true")
	case len(h.Devices) > 0 || len(h.DeviceRequests) > 0 || len(h.DeviceCgroupRules) > 0:
		return fmt.Errorf("dispositivos do host são proibidos")
	case len(h.VolumesFrom) > 0 || len(h.Links) > 0:
		return fmt.Errorf("VolumesFrom/Links são proibidos")
	case len(h.PortBindings) > 0 || h.PublishAllPorts:
		return fmt.Errorf("publicar porta no host é proibido")
	case len(h.Sysctls) > 0:
		return fmt.Errorf("Sysctls são proibidos")
	case h.Runtime != "" && h.Runtime != "runc":
		return fmt.Errorf("runtime %q não permitido", h.Runtime)
	case h.OomKillDisable != nil && *h.OomKillDisable:
		return fmt.Errorf("OomKillDisable é proibido")
	case h.Memory <= 0:
		return fmt.Errorf("limite de memória obrigatório")
	case h.PidsLimit == nil || *h.PidsLimit <= 0:
		return fmt.Errorf("limite de processos obrigatório")
	}
	for _, s := range h.SecurityOpt {
		l := strings.ToLower(s)
		if strings.Contains(l, "unconfined") || strings.Contains(l, "label=disable") || strings.Contains(l, "label:disable") {
			return fmt.Errorf("SecurityOpt %q é proibido", s)
		}
	}
	for _, b := range h.Binds {
		origem, _, _ := strings.Cut(b, ":")
		if err := r.origemPermitida(origem); err != nil {
			return err
		}
	}
	for _, m := range h.Mounts {
		switch m.Type {
		case "bind", "volume":
			if err := r.origemPermitida(m.Source); err != nil {
				return err
			}
		case "tmpfs":
		default:
			return fmt.Errorf("montagem do tipo %q é proibida", m.Type)
		}
	}
	if err := r.validarRede(h.NetworkMode, eGerenciada); err != nil {
		return err
	}
	for nome := range c.NetworkingConfig.EndpointsConfig {
		if err := r.validarRede(nome, eGerenciada); err != nil {
			return err
		}
	}
	return nil
}

// ValidarExec recusa exec privilegiado.
func ValidarExec(corpo []byte) error {
	var e struct {
		Privileged bool `json:"Privileged"`
	}
	if err := json.Unmarshal(corpo, &e); err != nil {
		return fmt.Errorf("corpo de exec ilegível: %w", err)
	}
	if e.Privileged {
		return fmt.Errorf("exec privilegiado é proibido")
	}
	return nil
}

// ValidarCriacaoRede: só bridge interna com o rótulo do Batedor (labs sem internet).
func ValidarCriacaoRede(corpo []byte) error {
	var n struct {
		Driver     string            `json:"Driver"`
		Internal   bool              `json:"Internal"`
		Labels     map[string]string `json:"Labels"`
		ConfigOnly bool              `json:"ConfigOnly"`
		ConfigFrom *struct{}         `json:"ConfigFrom"`
	}
	if err := json.Unmarshal(corpo, &n); err != nil {
		return fmt.Errorf("corpo de rede ilegível: %w", err)
	}
	switch {
	case !gerenciado(n.Labels):
		return fmt.Errorf("rede sem o rótulo %s=1", rotuloGerenciado)
	case n.Driver != "" && n.Driver != "bridge":
		return fmt.Errorf("driver de rede %q não permitido", n.Driver)
	case !n.Internal:
		return fmt.Errorf("rede precisa ser interna (sem internet)")
	case n.ConfigOnly || n.ConfigFrom != nil:
		return fmt.Errorf("ConfigOnly/ConfigFrom não permitidos")
	}
	return nil
}

// ValidarCriacaoVolume: volume local, nome com prefixo do Batedor, sem DriverOpts (que permitiria
// montar caminho arbitrário do host via o=bind).
func ValidarCriacaoVolume(corpo []byte) error {
	var v struct {
		Name       string            `json:"Name"`
		Driver     string            `json:"Driver"`
		DriverOpts map[string]string `json:"DriverOpts"`
		Labels     map[string]string `json:"Labels"`
	}
	if err := json.Unmarshal(corpo, &v); err != nil {
		return fmt.Errorf("corpo de volume ilegível: %w", err)
	}
	switch {
	case !gerenciado(v.Labels):
		return fmt.Errorf("volume sem o rótulo %s=1", rotuloGerenciado)
	case !strings.HasPrefix(v.Name, prefixoVolume) || !idOk(v.Name):
		return fmt.Errorf("nome de volume precisa começar com %q", prefixoVolume)
	case v.Driver != "" && v.Driver != "local":
		return fmt.Errorf("driver de volume %q não permitido", v.Driver)
	case len(v.DriverOpts) > 0:
		return fmt.Errorf("DriverOpts são proibidos")
	}
	return nil
}

// ValidarPull: só imagens da lista configurada (D10: acoplador nunca é baixado).
func (r Regras) ValidarPull(q url.Values) error {
	if q.Get("fromSrc") != "" {
		return fmt.Errorf("importar imagem é proibido")
	}
	img, tag := q.Get("fromImage"), q.Get("tag")
	if !imagemOk(img) {
		return fmt.Errorf("imagem inválida: %q", img)
	}
	ref := img
	if tag != "" && !strings.Contains(img, "@") {
		ref = img + ":" + tag
	}
	if len(r.ImagensPull) == 0 {
		return fmt.Errorf("download de imagem desligado")
	}
	for _, p := range r.ImagensPull {
		if ok, _ := path.Match(p, ref); ok {
			return nil
		}
	}
	return fmt.Errorf("imagem %q fora da lista de download permitida", ref)
}

// ComFiltroGerenciado acrescenta label=batedor.gerenciado=1 ao parâmetro `filters` das listagens,
// para o worker não enxergar containers, redes e volumes alheios.
func ComFiltroGerenciado(q url.Values) (url.Values, error) {
	filtros := map[string]json.RawMessage{}
	if f := q.Get("filters"); f != "" {
		if err := json.Unmarshal([]byte(f), &filtros); err != nil {
			return nil, fmt.Errorf("filters ilegível: %w", err)
		}
	}
	nosso := rotuloGerenciado + "=1"
	var lista []string
	if bruto, ok := filtros["label"]; ok {
		if json.Unmarshal(bruto, &lista) != nil {
			var mapa map[string]bool
			if err := json.Unmarshal(bruto, &mapa); err != nil {
				return nil, fmt.Errorf("filtro label ilegível")
			}
			for k, v := range mapa {
				if v {
					lista = append(lista, k)
				}
			}
		}
	}
	lista = append(lista, nosso)
	b, _ := json.Marshal(lista)
	filtros["label"] = b
	saida, _ := json.Marshal(filtros)
	novo := url.Values{}
	for k, v := range q {
		novo[k] = v
	}
	novo.Set("filters", string(saida))
	return novo, nil
}
