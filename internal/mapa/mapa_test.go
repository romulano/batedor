package mapa_test

import (
	"regexp"
	"strings"
	"testing"

	"batedor/internal/mapa"
)

func regexpOuNil(t *testing.T, p string) *regexp.Regexp {
	if p == "" {
		return nil
	}
	re, err := regexp.Compile(p)
	if err != nil {
		t.Fatal(err)
	}
	return re
}

func TestAfetada(t *testing.T) {
	casos := []struct {
		tag, rest string
		quer      bool
	}{
		{"v13.20.0", "<12.68.0|>=13.0.0,<13.29.0", true},
		{"v13.29.0", "<12.68.0|>=13.0.0,<13.29.0", false},
		{"v12.67.9", "<12.68.0|>=13.0.0,<13.29.0", true},
		{"v5.4.21", "<5.5.0", true},
		{"v5.4.21", "", false},
		{"v5.4.21", "lixo", false},
		{"v6.0", "=6.0.0", true},
		{"v6.0.1", ">6.0.0,<=6.0.1", true},
	}
	for _, c := range casos {
		if got := mapa.Afetada(c.tag, c.rest); got != c.quer {
			t.Errorf("Afetada(%s, %q) = %v", c.tag, c.rest, got)
		}
	}
}

func TestOrdemDeCaminhosComoPython(t *testing.T) {
	c := []string{"a-b/c.php", "a/b.php", "a/b/c.php", "a.php"}
	mapa.OrdenarCaminhos(c)
	if strings.Join(c, " ") != "a/b/c.php a/b.php a-b/c.php a.php" {
		t.Fatalf("ordem %v", c)
	}
}

func TestComponente(t *testing.T) {
	if mapa.Componente("src/Illuminate", "src/Illuminate/Foundation/Http/Kernel.php") != "Foundation" ||
		mapa.Componente("src/Illuminate", "src/Illuminate/X.php") != "Illuminate" || // solto na raiz
		mapa.Componente("", "Zend/zend.c") != "Zend" || mapa.Componente("src/X", "outra/coisa.php") != "" {
		t.Fatal("componente errado")
	}
}

// Alcance com herança, empate e arquivo fora do esqueleto, no formato do acoplador.
func TestAplicarAlcanceComHeranca(t *testing.T) {
	esq := &mapa.Esqueleto{Fichas: map[string]*mapa.Ficha{
		"src/I/A/Filho.php": {Classes: []mapa.Classe{{Tipo: "class", FQN: "I\\A\\Filho", Extends: []string{"I\\B\\Pai"}}}},
		"src/I/B/Pai.php":   {Classes: []mapa.Classe{{Tipo: "class", FQN: "I\\B\\Pai", Extends: []string{"I\\C\\Avo"}}}, Traits: []string{"I\\C\\Tr"}},
		"src/I/C/Avo.php":   {Classes: []mapa.Classe{{Tipo: "class", FQN: "I\\C\\Avo"}}},
		"src/I/C/Tr.php":    {Classes: []mapa.Classe{{Tipo: "trait", FQN: "I\\C\\Tr"}}},
		"src/I/D/Kern.php":  {},
	}}
	for k := range esq.Fichas {
		esq.Ordem = append(esq.Ordem, k)
	}
	mapa.OrdenarCaminhos(esq.Ordem)
	pesos := map[string]float64{"global": 6, "nucleo": 5, "alias": 2, "provider": 2}
	marcas := []mapa.Marca{
		{Arquivo: "src/I/D/Kern.php", Nivel: "alias"},
		{Arquivo: "src/I/D/Kern.php", Nivel: "provider"}, // empate: fica o primeiro
		{Arquivo: "src/I/A/Filho.php", Nivel: "global"},
		{Arquivo: "src/I/Nao/Existe.php", Nivel: "global"},
		{Arquivo: "src/I/C/Avo.php", Nivel: "nucleo"},
		{Arquivo: "src/I/A/Filho.php", Nivel: "invalido"},
	}
	a := mapa.AplicarAlcance(marcas, esq, pesos, true)
	quer := map[string]string{"src/I/D/Kern.php": "alias", "src/I/A/Filho.php": "global", "src/I/C/Avo.php": "global",
		"src/I/B/Pai.php": "global", "src/I/C/Tr.php": "global"}
	if len(a.Nivel) != len(quer) {
		t.Fatalf("alcance %v", a.Nivel)
	}
	for k, v := range quer {
		if a.Nivel[k] != v {
			t.Errorf("%s: %q, queria %q", k, a.Nivel[k], v)
		}
	}
	sem := mapa.AplicarAlcance(marcas, esq, pesos, false)
	if sem.Nivel["src/I/B/Pai.php"] != "" || sem.Nivel["src/I/C/Avo.php"] != "nucleo" {
		t.Errorf("sem herança: %v", sem.Nivel)
	}
}

func TestSimulacaoOrcamento(t *testing.T) {
	partes := []mapa.Parte{{Parte: "A", Ordem: 1}, {Parte: "B", Ordem: 2}}
	arqs := map[string][]string{"A": {"a1", "a2", "a3"}, "B": {"b1"}}
	tam := map[string]int64{"a1": 30, "a2": 20, "a3": 60, "b1": 5}
	q := mapa.SimularVisitas(partes, arqs, tam, nil, 50, 0)
	// antigo: A (a3 sozinho, maior que o orçamento mas sempre pega 1), B, A (a1+a2)
	if q["a3"] != 1 || q["b1"] != 2 || q["a1"] != 3 || q["a2"] != 3 {
		t.Fatalf("antigo: %v", q)
	}
	n := mapa.SimularVisitas(partes, arqs, tam, map[string]float64{"b1": 9, "a2": 5}, 50, 0)
	// com nota: B (b1=9), depois A por (-nota,-tam): a2; a3 sozinho; a1
	if n["b1"] != 1 || n["a2"] != 2 || n["a3"] != 3 || n["a1"] != 4 {
		t.Fatalf("com nota: %v", n)
	}
}

func TestCorpoDaFuncao(t *testing.T) {
	src := strings.Split(`    public function a($x)
    {
        $s = "}"; // }
        /* { */
        if ($x) { return '{'; }
    }
    abstract public function b();
    public function c() {`, "\n")
	c := mapa.CorpoDe(src, 1, 200)
	if c.Inicio != 1 || c.Fim != 6 || c.Truncado {
		t.Fatalf("corpo a: %+v", c)
	}
	if b := mapa.CorpoDe(src, 7, 200); b.Fim != 7 {
		t.Fatalf("abstrato: %+v", b)
	}
	if !strings.HasPrefix(c.Texto, "    1|     public function a($x)") {
		t.Fatalf("numeração: %q", c.Texto)
	}
	if x := mapa.CorpoDe(src, 8, 1); x.Fim != 8 {
		t.Fatalf("teto: %+v", x)
	}
}

func TestPartesAvulsas(t *testing.T) {
	av := []string{"Zend", "sapi/cli"}
	casos := map[string]string{"ext/standard/string.c": "standard", "Zend/zend_hash.c": "Zend", "sapi/cli/php_cli.c": "cli",
		"main/main.c": "", "ext/x.c": "ext"}
	for rel, quer := range casos {
		if got := mapa.ComponenteNa("ext", av, rel); got != quer {
			t.Fatalf("mapa.ComponenteNa(%q) = %q, queria %q", rel, got, quer)
		}
	}
	partes := mapa.Particionar("ext", []mapa.ArvoreDaParte{{Nome: "standard", Arquivos: []string{"string.c"}},
		{Nome: "Zend", Arquivos: []string{"zend.c", "zend.h"}, Caminho: "Zend"}}, []string{".c"}, nil, nil, 0)
	if len(partes) != 2 || partes[0].Caminho != "ext/standard" || partes[1].Caminho != "Zend" || partes[1].Parte != "Zend" {
		t.Fatalf("%+v", partes)
	}
}

func TestPartesSoltasEFiltro(t *testing.T) {
	arv := []mapa.ArvoreDaParte{
		{Nome: "lib", Arquivos: []string{"http.js", "fs.js"}, Caminho: "lib", Soltos: true},
		{Nome: "internal", Arquivos: []string{"a.js", "test/b.js", "c.js"}},
		{Nome: "deps", Arquivos: []string{"x.js"}},
	}
	fica := func(rel string) bool { return rel != "lib/internal/test/b.js" && rel != "lib/deps/x.js" }
	arv = mapa.FiltrarArvores("lib", arv, fica)
	partes := mapa.Particionar("lib", arv, []string{".js"}, nil, nil, 0)
	if len(partes) != 2 {
		t.Fatalf("a parte sem fonte devia sumir: %+v", partes)
	}
	por := map[string]mapa.Parte{}
	for _, p := range partes {
		por[p.Parte] = p
	}
	if por["internal"].ArquivosFonte != 2 || !por["lib"].Soltos || por["lib"].Caminho != "lib" {
		t.Fatalf("%+v", partes)
	}
	esq := &mapa.Esqueleto{Ordem: []string{"lib/fs.js", "lib/http.js", "lib/internal/a.js", "lib/internal/c.js"}}
	arqs := mapa.ArquivosPorParte(partes, esq)
	if len(arqs["lib"]) != 2 || len(arqs["internal"]) != 2 {
		t.Fatalf("a parte dos soltos não pode levar as subpastas: %v", arqs)
	}
	if mapa.Componente("lib", "lib/http.js") != "lib" || mapa.Componente("lib", "lib/internal/a.js") != "internal" || mapa.Componente("", "x.js") != "" {
		t.Fatal("Componente dos soltos")
	}
}
