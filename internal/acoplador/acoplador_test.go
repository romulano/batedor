package acoplador

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"batedor/internal/store"
)

func lerArquivo(t *testing.T, p string) ([]byte, *Manifesto) {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	m, err := LerManifesto(b)
	if err != nil {
		t.Fatal(err)
	}
	return b, m
}

func TestManifestosDoRepositorioSaoValidos(t *testing.T) {
	for _, p := range []string{"../../acopladores/php-base/batedor/manifesto.json", "../../acopladores/php-src/batedor/manifesto.json", "../../acopladores/laravel/batedor/manifesto.json",
		"../../acopladores/node/batedor/manifesto.json", "../../acopladores/express/batedor/manifesto.json", "../../acopladores/react/batedor/manifesto.json"} {
		_, m := lerArquivo(t, p)
		if err := Validar(m, nil); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
}

func TestValidarJuntaTodosOsErros(t *testing.T) {
	_, m := lerArquivo(t, "../../acopladores/laravel/batedor/manifesto.json")
	m.Nome = "Laravel!"
	m.Versao = "um"
	m.Tipo = "aplicativo"
	m.Comandos = append(m.Comandos, "apagar-tudo")
	m.Repositorio.URL = "http://exemplo/x.git"
	m.Mapa.Sensivel = "(?P<"
	err := Validar(m, nil)
	if err == nil {
		t.Fatal("manifesto inválido passou")
	}
	for _, trecho := range []string{"nome", "semver", "aplicativo", "apagar-tudo", "https", "mapa.sensivel"} {
		if !strings.Contains(err.Error(), trecho) {
			t.Errorf("erro não menciona %q: %v", trecho, err)
		}
	}
	// tipo habilitado por configuração
	_, m = lerArquivo(t, "../../acopladores/laravel/batedor/manifesto.json")
	if err := Validar(m, []string{"linguagem"}); err == nil || !strings.Contains(err.Error(), "framework") {
		t.Errorf("tipo framework deveria ser recusado só com linguagem habilitada: %v", err)
	}
}

func TestCaminhoRelativoSeguro(t *testing.T) {
	for p, ok := range map[string]bool{"src/Illuminate": true, "laravel/framework": true, "": true,
		"/etc": false, "../x": false, "a/../b": false, "a//b": false, `a\b`: false, "./a": false} {
		if CaminhoRelativoSeguro(p) != ok {
			t.Errorf("%q: esperado %v", p, ok)
		}
	}
}

func TestCicloDeVidaDoRegistro(t *testing.T) {
	ctx := context.Background()
	db, err := store.Abrir(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	b, m := lerArquivo(t, "../../acopladores/laravel/batedor/manifesto.json")
	r1, err := Registrar(ctx, db, "batedor-acoplador-laravel:1", "sha256:aaa", b, m)
	if err != nil {
		t.Fatal(err)
	}
	if r1.Estado != Inspecionado {
		t.Fatalf("estado %s", r1.Estado)
	}
	if _, err := Aprovar(ctx, db, r1.ID); err == nil {
		t.Fatal("aprovou sem autoteste")
	}
	if err := GravarAutoteste(ctx, db, r1.ID, true, map[string]bool{"passou": true}); err != nil {
		t.Fatal(err)
	}
	if _, err := Aprovar(ctx, db, r1.ID); err != nil {
		t.Fatal(err)
	}
	if r, err := AprovadoPorNome(ctx, db, "laravel"); err != nil || r.ID != r1.ID {
		t.Fatalf("aprovado: %v %v", r, err)
	}
	// re-registrar o mesmo digest mantém a aprovação
	if r, _ := Registrar(ctx, db, "outro-nome:1", "sha256:aaa", b, m); r.Estado != Aprovado || r.ID != r1.ID {
		t.Fatalf("re-registro: %+v", r)
	}
	// nova imagem (novo digest) aprovada desativa a anterior
	r2, _ := Registrar(ctx, db, "batedor-acoplador-laravel:2", "sha256:bbb", b, m)
	_ = GravarAutoteste(ctx, db, r2.ID, true, nil)
	if _, err := Aprovar(ctx, db, r2.ID); err != nil {
		t.Fatal(err)
	}
	if r, _ := Obter(ctx, db, r1.ID); r.Estado != Desativado {
		t.Fatalf("anterior ficou %s", r.Estado)
	}
	// autoteste reprovado tira a aprovação
	_ = GravarAutoteste(ctx, db, r2.ID, false, map[string]bool{"passou": false})
	if _, err := AprovadoPorNome(ctx, db, "laravel"); !errors.Is(err, ErrNaoEncontrado) {
		t.Fatalf("continua aprovado depois de reprovar: %v", err)
	}
	r, _ := Obter(ctx, db, r2.ID)
	var at map[string]bool
	if json.Unmarshal(r.Autoteste, &at) != nil || at["passou"] {
		t.Fatalf("autoteste gravado: %s", r.Autoteste)
	}
	if err := Desativar(ctx, db, r2.ID); err != nil {
		t.Fatal(err)
	}
	if err := Desativar(ctx, db, r2.ID); err == nil {
		t.Fatal("desativar duas vezes deveria falhar")
	}
	if _, err := Obter(ctx, db, 999); !errors.Is(err, ErrNaoEncontrado) {
		t.Fatal(err)
	}
}

// PLANO §3.5: o tipo é valor aberto, validado contra a lista habilitada na configuração.
func TestTipoNovoSoPorConfiguracao(t *testing.T) {
	_, m := lerArquivo(t, "../../acopladores/template/batedor/manifesto.json")
	if err := Validar(m, nil); err != nil {
		t.Fatalf("template inválido: %v", err)
	}
	m.Tipo = "pacote"
	if err := Validar(m, nil); err == nil {
		t.Fatal("tipo pacote aceito sem estar habilitado")
	}
	if err := Validar(m, []string{"linguagem", "framework", "pacote"}); err != nil {
		t.Fatalf("tipo pacote habilitado e recusado: %v", err)
	}
	if m.Corpus.PrefixoDaTag() != "v" {
		t.Fatal("prefixo padrão")
	}
	_, php := lerArquivo(t, "../../acopladores/php-src/batedor/manifesto.json")
	if php.Corpus.PrefixoDaTag() != "php-" {
		t.Fatal("prefixo do php")
	}
}

func TestArquivoDaFonte(t *testing.T) {
	m := &Manifesto{Fonte: Fonte{Caminhos: []string{"lib", "src/x/"}}, Indice: Indice{Ignorar: []string{"/test/", "/deps/"}}}
	casos := map[string]bool{"lib/http.js": true, "lib/internal/test/a.js": false, "src/x/y.js": true,
		"libx/a.js": false, "deps/a.js": false, "benchmark/a.js": false}
	for rel, quer := range casos {
		if m.ArquivoDaFonte(rel) != quer {
			t.Errorf("%s: %v", rel, !quer)
		}
	}
}

func TestAlcancePorPasta(t *testing.T) {
	_, m := lerArquivo(t, "../../acopladores/php-src/batedor/manifesto.json")
	nivel := m.Alcance.Fontes[0].Nivel
	casos := []struct {
		fonte FonteAlcance
		erro  string
	}{
		{FonteAlcance{Pasta: "ext/standard", Nivel: nivel}, ""},
		{FonteAlcance{Pasta: "../fora", Nivel: nivel}, "inseguro"},
		{FonteAlcance{Pasta: "/abs", Nivel: nivel}, "inseguro"},
		{FonteAlcance{Nivel: nivel}, "precisa de arquivo, lista ou pasta"},
	}
	for _, c := range casos {
		m.Alcance.Fontes = []FonteAlcance{c.fonte}
		err := Validar(m, nil)
		switch {
		case c.erro == "" && err != nil:
			t.Errorf("%+v: recusado: %v", c.fonte, err)
		case c.erro != "" && (err == nil || !strings.Contains(err.Error(), c.erro)):
			t.Errorf("%+v: esperava %q, veio %v", c.fonte, c.erro, err)
		}
	}
}
