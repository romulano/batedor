package sentinela

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"batedor/internal/acoplador"
	"batedor/internal/caca"
	"batedor/internal/comprovacao"
	"batedor/internal/nucleo"
)

func manifesto(t *testing.T) *acoplador.Manifesto {
	t.Helper()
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

func item(onde, veredito, nonce, classe string) *caca.Item {
	return &caca.Item{Veredito: veredito, Nonce: nonce, Parte: "Foundation", N: 1,
		Hipotese: caca.Hipotese{Onde: onde, Classe: classe, Entrada: "query string ?role=admin no POST", Mecanismo: "m", Efeito: "e",
			Precondicao: "p", ComoTestar: "t"}, PoC: &caca.InfoPoC{OQueObservar: "sinal"}}
}

// Os mesmos casos do teste da rota antiga (testa-integracao.py).
func TestDocumentoNoFormatoDoAntigo(t *testing.T) {
	m := manifesto(t)
	d1, d2 := t.TempDir(), t.TempDir()
	_ = os.MkdirAll(filepath.Join(d2, "pocs", "Foundation-eeee"), 0o750)
	_ = os.WriteFile(filepath.Join(d2, "pocs", "Foundation-eeee", "poc.php"), []byte("<?php echo 1;"), 0o640)
	e1 := &caca.Estado{Itens: []*caca.Item{
		item("src/Illuminate/Foundation/Http/FormRequest.php:236 (validação)", "COMPROVADO", "a", "CWE-915"),
		item("src/Illuminate/X.php:1", "REFUTADO", "b", "CWE-915")}}
	for _, it := range e1.Itens {
		it.Tag = "v13.44.1"
	}
	c := item("src/Illuminate/Foundation/Http/FormRequest.php:236", "COMPROVADO", "c", "CWE-915")
	c.Modelos = map[string]*caca.Quem{"revisor": {Casa: "gpt", Separacao: "mesmo_modelo"}}
	y := item("src/Illuminate/Y.php:9", "COMPROVADO", "d", "CWE-770")
	y.Comprovacao = &caca.ItemEtapa8{Veredito: nucleo.NaoECVE}
	z := item("src/Illuminate/Z.php:5", "COMPROVADO", "eeee", "CWE-78")
	e2 := &caca.Estado{Itens: []*caca.Item{c, y, z}}
	for _, it := range e2.Itens {
		it.Tag = "v13.48.0"
	}
	r1 := &Rodada{ID: 1, Execucao: "1-20261201-100000", Dir: d1, Man: m, Estado: e1}
	r2 := &Rodada{ID: 2, Execucao: "2-20261217-100000", Dir: d2, Man: m, Estado: e2,
		Etapa8: map[string]comprovacao.ItemEtapa8{"eeee": {DecisaoEtapa8: nucleo.DecisaoEtapa8{Veredito: nucleo.CVECandidata, PorQue: "passou"}}}}
	o := Opcoes{BaseURL: "http://h/", ComPoC: true, VersaoLinguagem: func(r *Rodada, tag string) string { return ">=8.3" }}
	doc := Montar([]*Rodada{r1, r2}, o)
	b, _ := json.Marshal(doc)
	var d map[string]any
	_ = json.Unmarshal(b, &d)
	fonte := d["fonte"].(map[string]any)
	tp := d["tags_padrao"].(map[string]any)
	if d["sentinela_integracao"] != "1" || d["modo"] != "mesclar" || fonte["id"] != "batedor" || tp["framework"] != "laravel" ||
		tp["linguagem"] != "php" || tp["framework-version"] != ">=13.44.1 <=13.48.0" {
		t.Fatalf("cabeçalho: %s", b)
	}
	its := d["itens"].([]any)
	if len(its) != 2 {
		t.Fatalf("REFUTADO e NAO_E_CVE ficam de fora; FormRequest mesclado: %d", len(its))
	}
	var fr, zz map[string]any
	for _, x := range its {
		m := x.(map[string]any)
		switch m["onde"] {
		case "src/Illuminate/Foundation/Http/FormRequest.php:236":
			fr = m
		case "src/Illuminate/Z.php:5":
			zz = m
		}
	}
	if fr == nil || zz == nil {
		t.Fatalf("itens: %s", b)
	}
	tg := fr["tags"].(map[string]any)
	if tg["framework-version"] != ">=13.44.1 <=13.48.0" || tg["componente"] != "Illuminate/Foundation/Http" || tg["linguagem-version"] != ">=8.3" {
		t.Fatalf("tags: %v", tg)
	}
	if l := tg["local"].([]any); len(l) != 3 || l[0] != "requests" || l[1] != "query" || l[2] != "body" {
		t.Fatalf("local: %v", l)
	}
	ex := fr["extra"].(map[string]any)
	if ex["ocorrencias"].([]any)[0].(map[string]any)["execucao"] != r2.Execucao {
		t.Fatal("referência = ocorrência mais nova")
	}
	if ex["modelos"].(map[string]any)["autor_igual_validador"] != true {
		t.Fatal("autor = validador dito")
	}
	if zz["situacao"] != nucleo.CVECandidata || zz["poc"] != "<?php echo 1;" {
		t.Fatalf("etapa 8 vira situacao / poc: %v %v", zz["situacao"], zz["poc"])
	}
	for _, x := range its {
		m := x.(map[string]any)
		for _, campo := range []string{"id_externo", "titulo", "tags", "severidade", "situacao", "onde", "entrada", "mecanismo", "efeito",
			"precondicao", "como_testar", "sinal_externo", "poc", "correcao", "referencias", "extra"} {
			if _, ok := m[campo]; !ok {
				t.Fatalf("falta %s", campo)
			}
		}
		if m["correcao"] != "" {
			t.Fatal("correcao vazia (não inventa)")
		}
	}
	doc2 := Montar([]*Rodada{r2, r1}, o)
	ids := func(doc map[string]any) map[string]bool {
		out := map[string]bool{}
		for _, x := range doc["itens"].([]map[string]any) {
			out[x["id_externo"].(string)] = true
		}
		return out
	}
	a, bb := ids(doc), ids(doc2)
	for k := range a {
		if !bb[k] {
			t.Fatal("id_externo estável (ordem das rodadas não importa)")
		}
	}
	o.Todos = true
	if n := len(Montar([]*Rodada{r1, r2}, o)["itens"].([]map[string]any)); n != 3 {
		t.Fatalf("todos traz o reprovado: %d", n)
	}
	o.ComPoC = false
	for _, x := range Montar([]*Rodada{r1, r2}, o)["itens"].([]map[string]any) {
		if x["poc"] != nil {
			t.Fatal("sem_poc")
		}
	}
	if Faixa([]string{"v13.45.0", "v13.40.0", "v13.48.0"}) != ">=13.40.0 <=13.48.0" {
		t.Fatal("faixa")
	}
	if MenorVersao("^8.3|^8.4") != ">=8.3" || MenorVersao("") != "" {
		t.Fatal("menor versão")
	}
}
