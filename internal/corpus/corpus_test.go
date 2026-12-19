package corpus_test

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"reflect"
	"testing"

	"batedor/internal/acoplador"
	"batedor/internal/corpus"
	"batedor/internal/fonte"
)

func lerGz(t *testing.T, arq string) []byte {
	f, err := os.Open(arq)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(gz)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func manifesto(t *testing.T) *acoplador.Manifesto {
	b, err := os.ReadFile("../../acopladores/laravel/batedor/manifesto.json")
	if err != nil {
		t.Fatal(err)
	}
	m, err := acoplador.LerManifesto(b)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func generico(t *testing.T, v any) any {
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var g any
	_ = json.Unmarshal(b, &g)
	return g
}

func TestReincidencia(t *testing.T) {
	r := corpus.Reincidencia(map[string]int{"Database": 11, "Console/Database": 2, "indeterminado (release tocou 5)": 3, "": 1})
	if r["Database"] != 13 || r["Console"] != 2 || len(r) != 2 {
		t.Fatalf("%v", r)
	}
}

func TestSemCloneClassificaPeloTitulo(t *testing.T) {
	esp, err := corpus.LerEspelho(lerGz(t, "../../testdata/corpus/espelho-laravel.json.gz"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := corpus.Construir(context.Background(), manifesto(t), esp, "espelho", nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.Total != 44 {
		t.Fatalf("total %d", c.Total)
	}
	for _, it := range c.Itens {
		if it.Correcao != nil {
			t.Fatal("sem clone não pode ter correção")
		}
	}
}

// Paridade com o corpus do antigo (mesmo espelho, mesmo clone). Precisa do clone:
// BATEDOR_PARIDADE_CLONE=<clone bare>.
func TestParidadeCorpus(t *testing.T) {
	clone := os.Getenv("BATEDOR_PARIDADE_CLONE")
	if clone == "" {
		t.Skip("sem BATEDOR_PARIDADE_CLONE")
	}
	esp, err := corpus.LerEspelho(lerGz(t, "../../testdata/corpus/espelho-laravel.json.gz"))
	if err != nil {
		t.Fatal(err)
	}
	novo, err := corpus.Construir(context.Background(), manifesto(t), esp, "espelho", &fonte.Repo{Dir: clone})
	if err != nil {
		t.Fatal(err)
	}
	var antigo map[string]any
	if err := json.Unmarshal(lerGz(t, "../../testdata/corpus/corpus-antigo.json.gz"), &antigo); err != nil {
		t.Fatal(err)
	}
	g := generico(t, novo).(map[string]any)
	for _, k := range []string{"total", "com_commit_de_correcao", "reincidencia_por_componente", "vocabulario_de_classe"} {
		if !reflect.DeepEqual(g[k], antigo[k]) {
			t.Errorf("%s: %v, antigo %v", k, g[k], antigo[k])
		}
	}
	ni, ai := g["itens"].([]any), antigo["itens"].([]any)
	if len(ni) != len(ai) {
		t.Fatalf("%d itens, antigo %d", len(ni), len(ai))
	}
	dif := 0
	for i := range ai {
		if !reflect.DeepEqual(ni[i], ai[i]) {
			dif++
			for _, d := range diferencas("", ni[i], ai[i]) {
				t.Errorf("item %d: %s", i, d)
			}
		}
	}
	t.Logf("corpus: %d itens, %d com correção, %d divergências", novo.Total, novo.ComCommitDeCorrecao, dif)
}

func diferencas(p string, a, b any) []string {
	ma, oka := a.(map[string]any)
	mb, okb := b.(map[string]any)
	if oka && okb {
		var out []string
		for k := range mb {
			out = append(out, diferencas(p+"."+k, ma[k], mb[k])...)
		}
		for k := range ma {
			if _, ok := mb[k]; !ok {
				out = append(out, p+"."+k+": só no novo")
			}
		}
		return out
	}
	la, oka := a.([]any)
	lb, okb := b.([]any)
	if oka && okb && len(la) == len(lb) {
		var out []string
		for i := range lb {
			out = append(out, diferencas(fmt.Sprintf("%s[%d]", p, i), la[i], lb[i])...)
		}
		return out
	}
	if !reflect.DeepEqual(a, b) {
		x, _ := json.Marshal(a)
		y, _ := json.Marshal(b)
		return []string{fmt.Sprintf("%s: novo %s, antigo %s", p, x, y)}
	}
	return nil
}
