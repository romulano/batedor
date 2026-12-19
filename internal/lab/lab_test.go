package lab

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"batedor/internal/acoplador"
)

func laravel(t *testing.T) *acoplador.Manifesto {
	t.Helper()
	b, err := os.ReadFile("../../acopladores/laravel/batedor/manifesto.json")
	if err != nil {
		t.Fatal(err)
	}
	m, err := acoplador.LerManifesto(b)
	if err != nil {
		t.Fatal(err)
	}
	if err := acoplador.Validar(m, nil); err != nil {
		t.Fatal(err)
	}
	return m
}

func pedido(t *testing.T, s string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func itens(r []Recusa) string {
	var s []string
	for _, x := range r {
		s = append(s, x.Item)
	}
	return strings.Join(s, " ")
}

func TestCatalogo(t *testing.T) {
	if err := validarCatalogo(); err != nil {
		t.Fatal(err)
	}
	m := laravel(t)
	for _, s := range m.Lab.Servicos {
		if _, ok := Catalogo[s]; !ok {
			t.Errorf("o manifesto pede o serviço %s, fora do catálogo do Batedor", s)
		}
	}
}

func TestNormalizarAceitaOControle(t *testing.T) {
	m := laravel(t)
	n := Normalizar(m.Lab.ControleSobMedida, m, map[string]string{"symfony/console": "7.0.0.0"}, true)
	if len(n.Recusado) != 0 || n.Aceito == nil {
		t.Fatalf("%+v", n)
	}
	want := &Spec{Servicos: []ItemVersao{{"redis", "7-alpine"}}, Extensoes: []string{"redis"},
		Pacotes: []ItemVersao{{"predis/predis", "2.2.2"}}, HTTP: &HTTP{Workers: 4}}
	if !reflect.DeepEqual(n.Aceito, want) {
		t.Fatalf("aceito %+v", n.Aceito)
	}
}

func TestNormalizarRecusa(t *testing.T) {
	m := laravel(t)
	inst := map[string]string{"laravel/framework": "13.37.0", "symfony/console": "7.3.1.0", "illuminate/support": "13.37.0"}
	n := Normalizar(pedido(t, `{
		"versao_php": "8.3", "laravel": "12",
		"servicos": ["php", "redis:9", "mongodb", {"nome": "mysql", "versao": "8.4"}, "postgres", "mariadb"],
		"extensoes": {"xdebug": "", "ext-apcu": "5.1.0", "intl": null, "zip": null},
		"composer": {"laravel/framework": "12.0.0", "illuminate/support": "13.0.0", "symfony/console": "7.3.1",
		             "symfony/process": "7.4.0", "guzzlehttp/guzzle": "^7.0", "Nome Ruim": "1.0.0",
		             "a/a": "1.0.0", "b/b": "1.0.0", "c/c": "1.0.0", "d/d": "1.0.0"},
		"http": {"workers": 64}
	}`), m, inst, false)
	r := itens(n.Recusado)
	for _, esperado := range []string{"laravel", "versao_php", "servico:php", "servico:redis:9", "servico:mongodb",
		"extensao:xdebug", "pacote:laravel/framework", "pacote:illuminate/support",
		"pacote:guzzlehttp/guzzle:^7.0", "pacote:nome ruim", "pacote:symfony/process", "http"} {
		if !strings.Contains(" "+r+" ", " "+esperado+" ") {
			t.Errorf("faltou recusar %q; recusados: %s", esperado, r)
		}
	}
	if !strings.Contains(itens(n.Noop), "pacote:symfony/console:7.3.1") || !strings.Contains(itens(n.Noop), "extensao:apcu:5.1.0") {
		t.Errorf("noop: %v", n.Noop)
	}
	a := n.Aceito
	// até 3 serviços: php, redis:9 e mongodb recusados; mysql (versão pedida), postgres e mariadb (padrão)
	if a == nil || !reflect.DeepEqual(a.Servicos, []ItemVersao{{"mysql", "8.4"}, {"postgres", "17-alpine"}, {"mariadb", "10.11"}}) {
		t.Fatalf("serviços %+v", a)
	}
	if !reflect.DeepEqual(a.Extensoes, []string{"apcu", "intl", "zip"}) {
		t.Errorf("extensões %v", a.Extensoes)
	}
	// em ordem de nome: a/a..d/d completam 4; symfony/process (não instalado) passa do limite
	if len(a.Pacotes) != 4 || a.Pacotes[0].Nome != "a/a" || a.Pacotes[3].Nome != "d/d" {
		t.Errorf("pacotes %v", a.Pacotes)
	}
	if a.HTTP != nil {
		t.Error("http com 64 workers e sem servidor não podia passar")
	}
}

func TestCortarEAmbiente(t *testing.T) {
	m := laravel(t)
	n := Normalizar(m.Lab.ControleSobMedida, m, nil, true)
	s := Cortar(n.Aceito, []string{"composer:predis/predis:2.2.2", "extensao:redis"})
	if len(s.Pacotes) != 0 || len(s.Extensoes) != 0 || len(s.Servicos) != 1 || s.HTTP == nil {
		t.Fatalf("%+v", s)
	}
	if Cortar(s, []string{"servico:redis", "http"}) != nil {
		t.Fatal("cortar tudo tem de dar nil (lab padrão)")
	}
	env := EnvDoPoC(n.Aceito, 8000)
	if env["LAB_REDIS_HOST"] != "redis" || env["LAB_REDIS_PORT"] != "6379" || env["LAB_HTTP_URL"] != "http://app:8000" {
		t.Fatalf("%v", env)
	}
	pg := EnvDoPoC(&Spec{Servicos: []ItemVersao{{"postgres", "17-alpine"}}}, 0)
	if pg["LAB_POSTGRES_USER"] != "postgres" || pg["LAB_POSTGRES_DATABASE"] != "lab" {
		t.Fatalf("%v", pg)
	}
	d := Descricao(n.Aceito, "v13.37.0", m)
	for _, trecho := range []string{"redis:7-alpine", "predis/predis 2.2.2", "4 workers", "LAB_REDIS_HOST", "nada de internet"} {
		if !strings.Contains(d, trecho) {
			t.Errorf("descrição sem %q:\n%s", trecho, d)
		}
	}
	if !strings.Contains(Descricao(nil, "v13.37.0", m), "sem rede") {
		t.Error("descrição do lab padrão")
	}
	if c := CatalogoTexto(m); !strings.Contains(c, "mailpit") || !strings.Contains(c, "composer: até 4") {
		t.Errorf("catálogo:\n%s", c)
	}
}

func TestNormVersao(t *testing.T) {
	for in, out := range map[string]string{"v2.2.2": "2.2.2.0", "7.3.1.0": "7.3.1.0", "1.0-beta": "1.0.0.0"} {
		if NormVersao(in) != out {
			t.Errorf("%s → %s", in, NormVersao(in))
		}
	}
}

func TestResumo(t *testing.T) {
	var nada *Spec
	if nada.Resumo() != "lab padrão" {
		t.Fatal(nada.Resumo())
	}
	s := &Spec{Servicos: []ItemVersao{{"redis", "7-alpine"}}, Extensoes: []string{"redis"}, Pacotes: []ItemVersao{{"predis/predis", "2.2.2"}}, HTTP: &HTTP{Workers: 4}}
	if got, quer := s.Resumo(), "serviços redis:7-alpine; extensões redis; pacotes predis/predis:2.2.2; http 4 workers"; got != quer {
		t.Fatalf("%q", got)
	}
}
