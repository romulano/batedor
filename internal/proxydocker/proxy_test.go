package proxydocker

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

// dockerFalso simula o Docker: inspeções devolvem rótulos e toda chamada que chega é registrada.
type dockerFalso struct {
	mu       sync.Mutex
	chegaram []string
	nossos   map[string]bool // id -> tem rótulo
}

func (d *dockerFalso) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	d.mu.Lock()
	d.chegaram = append(d.chegaram, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
	d.mu.Unlock()
	partes := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if r.Method == http.MethodGet && len(partes) >= 2 {
		id := partes[1]
		nosso, existe := d.nossos[id]
		if !existe {
			http.Error(w, `{"message":"no such"}`, http.StatusNotFound)
			return
		}
		rot := map[string]string{}
		if nosso {
			rot["batedor.gerenciado"] = "1"
		}
		switch partes[0] {
		case "containers", "images":
			_ = json.NewEncoder(w).Encode(map[string]any{"Config": map[string]any{"Labels": rot}})
		case "exec":
			_ = json.NewEncoder(w).Encode(map[string]any{"ContainerID": "c-nosso"})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"Labels": rot})
		}
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, `{}`)
}

func (d *dockerFalso) chegou(sub string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, c := range d.chegaram {
		if strings.HasPrefix(c, sub) {
			return true
		}
	}
	return false
}

func montar(t *testing.T) (*httptest.Server, *dockerFalso) {
	t.Helper()
	falso := &dockerFalso{nossos: map[string]bool{
		"c-nosso": true, "c-alheio": false, "rede-nossa": true, "rede-alheia": false,
		"batedor-vol": true, "e1": true,
	}}
	up := httptest.NewServer(falso)
	t.Cleanup(up.Close)
	p, err := Novo(up.URL, Regras{Montagens: []string{"/mnt/dados/batedor"}, ImagensPull: []string{"redis:7*"}},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(p)
	t.Cleanup(srv.Close)
	return srv, falso
}

func chamar(t *testing.T, srv *httptest.Server, metodo, caminho, corpo string) int {
	t.Helper()
	req, _ := http.NewRequest(metodo, srv.URL+caminho, strings.NewReader(corpo))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

func corpoOk(mod func(m map[string]any)) string {
	h := map[string]any{
		"NetworkMode": "none", "ReadonlyRootfs": true, "CapDrop": []string{"ALL"},
		"SecurityOpt": []string{"no-new-privileges:true"}, "Memory": 1 << 28, "PidsLimit": 64,
	}
	c := map[string]any{"Image": "batedor:dev", "Labels": map[string]string{"batedor.gerenciado": "1"}, "HostConfig": h}
	if mod != nil {
		mod(c)
	}
	b, _ := json.Marshal(c)
	return string(b)
}

func host(c map[string]any) map[string]any { return c["HostConfig"].(map[string]any) }

func TestCriacaoContainer(t *testing.T) {
	srv, falso := montar(t)
	casos := []struct {
		nome  string
		mod   func(map[string]any)
		passa bool
	}{
		{"travas completas", nil, true},
		{"com versão na URL", nil, true},
		{"bind permitido", func(c map[string]any) { host(c)["Binds"] = []string{"/mnt/dados/batedor/rodadas/x:/poc:ro"} }, true},
		{"rede do batedor", func(c map[string]any) { host(c)["NetworkMode"] = "rede-nossa" }, true},
		{"sem rótulo", func(c map[string]any) { c["Labels"] = map[string]string{} }, false},
		{"privilegiado", func(c map[string]any) { host(c)["Privileged"] = true }, false},
		{"rede do host", func(c map[string]any) { host(c)["NetworkMode"] = "host" }, false},
		{"rede alheia", func(c map[string]any) { host(c)["NetworkMode"] = "rede-alheia" }, false},
		{"rede de outro container", func(c map[string]any) { host(c)["NetworkMode"] = "container:c-alheio" }, false},
		{"pid do host", func(c map[string]any) { host(c)["PidMode"] = "host" }, false},
		{"capadd", func(c map[string]any) { host(c)["CapAdd"] = []string{"SYS_ADMIN"} }, false},
		{"sem capdrop", func(c map[string]any) { delete(host(c), "CapDrop") }, false},
		{"sem no-new-privileges", func(c map[string]any) { host(c)["SecurityOpt"] = []string{} }, false},
		{"seccomp desligado", func(c map[string]any) {
			host(c)["SecurityOpt"] = []string{"no-new-privileges:true", "seccomp=unconfined"}
		}, false},
		{"raiz gravável", func(c map[string]any) { host(c)["ReadonlyRootfs"] = false }, false},
		{"sem limite de memória", func(c map[string]any) { delete(host(c), "Memory") }, false},
		{"sem limite de pids", func(c map[string]any) { delete(host(c), "PidsLimit") }, false},
		{"socket do docker", func(c map[string]any) { host(c)["Binds"] = []string{"/var/run/docker.sock:/s"} }, false},
		{"bind fora da lista", func(c map[string]any) { host(c)["Binds"] = []string{"/etc:/x:ro"} }, false},
		{"bind com ..", func(c map[string]any) { host(c)["Binds"] = []string{"/mnt/dados/batedor/../../etc:/x"} }, false},
		{"prefixo parecido", func(c map[string]any) { host(c)["Binds"] = []string{"/mnt/dados/batedor-outro:/x"} }, false},
		{"mount bind fora", func(c map[string]any) {
			host(c)["Mounts"] = []map[string]any{{"Type": "bind", "Source": "/root", "Target": "/r"}}
		}, false},
		{"volume alheio", func(c map[string]any) { host(c)["Binds"] = []string{"dados-de-outro:/x"} }, false},
		{"dispositivo", func(c map[string]any) { host(c)["Devices"] = []map[string]string{{"PathOnHost": "/dev/kvm"}} }, false},
		{"porta no host", func(c map[string]any) { host(c)["PortBindings"] = map[string]any{"80/tcp": []any{}} }, false},
		{"endpoint alheio", func(c map[string]any) {
			c["NetworkingConfig"] = map[string]any{"EndpointsConfig": map[string]any{"rede-alheia": map[string]any{}}}
		}, false},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			caminho := "/containers/create"
			if c.nome == "com versão na URL" {
				caminho = "/v1.47/containers/create"
			}
			st := chamar(t, srv, "POST", caminho, corpoOk(c.mod))
			if c.passa && st != http.StatusOK {
				t.Fatalf("esperava passar, veio %d", st)
			}
			if !c.passa && st != http.StatusForbidden {
				t.Fatalf("esperava 403, veio %d", st)
			}
		})
	}
	_ = falso
}

func TestRecusadoNuncaChegaAoDocker(t *testing.T) {
	srv, falso := montar(t)
	chamar(t, srv, "POST", "/containers/create", corpoOk(func(c map[string]any) { host(c)["Privileged"] = true }))
	if falso.chegou("POST /containers/create") {
		t.Fatal("criação recusada chegou ao Docker")
	}
}

func TestDonoDoRecurso(t *testing.T) {
	srv, falso := montar(t)
	casos := []struct {
		metodo, caminho string
		esperado        int
	}{
		{"POST", "/containers/c-nosso/start", 200},
		{"POST", "/containers/c-alheio/start", 403},
		{"DELETE", "/containers/c-alheio", 403},
		{"POST", "/containers/inexistente/kill", 404}, // não existe: 404, como o Docker
		{"DELETE", "/containers/inexistente", 404},
		{"GET", "/containers/c-alheio/logs", 403},
		{"POST", "/exec/e1/start", 200},
		{"DELETE", "/networks/rede-alheia", 403},
		{"DELETE", "/networks/rede-nossa", 200},
		{"DELETE", "/volumes/batedor-vol", 200},
		{"POST", "/containers/c-alheio/exec", 403},
		{"POST", "/containers/..%2F..%2Fx/start", 403},
	}
	for _, c := range casos {
		if st := chamar(t, srv, c.metodo, c.caminho, `{}`); st != c.esperado {
			t.Errorf("%s %s: veio %d, esperado %d", c.metodo, c.caminho, st, c.esperado)
		}
	}
	if falso.chegou("POST /containers/c-alheio/start") || falso.chegou("DELETE /containers/c-alheio") {
		t.Fatal("operação em recurso alheio chegou ao Docker")
	}
}

func TestExecPrivilegiado(t *testing.T) {
	srv, _ := montar(t)
	if st := chamar(t, srv, "POST", "/containers/c-nosso/exec", `{"Privileged":true}`); st != 403 {
		t.Fatalf("exec privilegiado: %d", st)
	}
	if st := chamar(t, srv, "POST", "/containers/c-nosso/exec", `{"Cmd":["id"]}`); st != 200 {
		t.Fatalf("exec comum: %d", st)
	}
}

func TestRotasForaDaLista(t *testing.T) {
	srv, _ := montar(t)
	for _, c := range [][2]string{
		{"GET", "/info"}, {"POST", "/build"}, {"POST", "/containers/c-nosso/attach"},
		{"POST", "/swarm/init"}, {"GET", "/secrets"}, {"POST", "/plugins/pull"}, {"POST", "/commit"},
	} {
		if st := chamar(t, srv, c[0], c[1], ""); st != 403 {
			t.Errorf("%s %s deveria ser recusado, veio %d", c[0], c[1], st)
		}
	}
}

func TestPull(t *testing.T) {
	srv, _ := montar(t)
	if st := chamar(t, srv, "POST", "/images/create?fromImage=redis&tag=7.4", ""); st != 200 {
		t.Fatalf("pull permitido: %d", st)
	}
	for _, q := range []string{"fromImage=acoplador-php&tag=1", "fromImage=redis&tag=6", "fromSrc=http://x"} {
		if st := chamar(t, srv, "POST", "/images/create?"+q, ""); st != 403 {
			t.Errorf("pull %s deveria ser recusado, veio %d", q, st)
		}
	}
}

func TestRedeEVolume(t *testing.T) {
	srv, _ := montar(t)
	ok := `{"Name":"batedor-r1","Internal":true,"Labels":{"batedor.gerenciado":"1"}}`
	if st := chamar(t, srv, "POST", "/networks/create", ok); st != 200 {
		t.Fatalf("rede interna: %d", st)
	}
	if st := chamar(t, srv, "POST", "/networks/create", `{"Name":"x","Labels":{"batedor.gerenciado":"1"}}`); st != 403 {
		t.Fatalf("rede com internet deveria ser recusada: %d", st)
	}
	if st := chamar(t, srv, "POST", "/volumes/create", `{"Name":"batedor-v","Labels":{"batedor.gerenciado":"1"}}`); st != 200 {
		t.Fatalf("volume: %d", st)
	}
	vol := `{"Name":"batedor-v","Labels":{"batedor.gerenciado":"1"},"DriverOpts":{"o":"bind","device":"/etc"}}`
	if st := chamar(t, srv, "POST", "/volumes/create", vol); st != 403 {
		t.Fatalf("volume com bind deveria ser recusado: %d", st)
	}
}

func TestListagemFiltrada(t *testing.T) {
	srv, falso := montar(t)
	chamar(t, srv, "GET", "/containers/json?all=1", "")
	falso.mu.Lock()
	ultimo := falso.chegaram[len(falso.chegaram)-1]
	falso.mu.Unlock()
	_, q, _ := strings.Cut(ultimo, "?")
	v, _ := url.ParseQuery(q)
	if !strings.Contains(v.Get("filters"), "batedor.gerenciado=1") || v.Get("all") != "1" {
		t.Fatalf("filtro não aplicado: %s", ultimo)
	}
}

func TestComFiltroMapaAntigo(t *testing.T) {
	q, err := ComFiltroGerenciado(url.Values{"filters": {`{"label":{"x=1":true}}`}})
	if err != nil {
		t.Fatal(err)
	}
	f := q.Get("filters")
	if !strings.Contains(f, "x=1") || !strings.Contains(f, "batedor.gerenciado=1") {
		t.Fatalf("filtro: %s", f)
	}
}
