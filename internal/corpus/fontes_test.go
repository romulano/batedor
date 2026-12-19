package corpus_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"batedor/internal/corpus"
	"batedor/internal/mapa"
)

// As fontes novas (npm, ghsa_repo, nodejs_core) saem no formato do espelho do Packagist, que o
// resto do corpus já lê; as faixas saem no dialeto do comparador do mapa.
func TestFontesDeAdvisories(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != "batedor" {
			t.Errorf("User-Agent %q", r.Header.Get("User-Agent"))
		}
		switch {
		case r.URL.Path == "/advisories" && r.URL.Query().Get("ecosystem") == "npm" && r.URL.Query().Get("affects") == "express":
			if r.URL.Query().Get("page") == "" {
				w.Header().Set("Link", `<`+srv.URL+`/advisories?ecosystem=npm&affects=express&page=2>; rel="next"`)
				w.Write([]byte(`[{"ghsa_id":"GHSA-qw6h-vgh9-j6wx","cve_id":"CVE-2024-43796","html_url":"https://github.com/advisories/GHSA-qw6h-vgh9-j6wx",
					"summary":"express vulnerable to XSS via response.redirect()","severity":"low","published_at":"2024-09-10T19:41:04Z","withdrawn_at":null,
					"vulnerabilities":[{"package":{"name":"express"},"vulnerable_version_range":"< 4.20.0"},{"package":{"name":"express"},"vulnerable_version_range":">= 5.0.0-alpha.1, < 5.0.0"}]},
					{"ghsa_id":"GHSA-retirado","cve_id":null,"summary":"x","withdrawn_at":"2024-01-01T00:00:00Z","vulnerabilities":[{"package":{"name":"express"},"vulnerable_version_range":"< 9"}]}]`))
				return
			}
			w.Write([]byte(`[{"ghsa_id":"GHSA-rv95-896h-c2vc","cve_id":"CVE-2024-29041","summary":"Express.js Open Redirect in malformed URLs",
				"vulnerabilities":[{"package":{"name":"express"},"vulnerable_version_range":"< 4.19.2"},{"package":{"name":"outro"},"vulnerable_version_range":"< 1"}]}]`))
		case r.URL.Path == "/repos/php/php-src/security-advisories":
			w.Write([]byte(`[{"ghsa_id":"GHSA-2j6r-mvv5-p6pf","cve_id":"CVE-2026-151056","summary":"SOAP WSDL schema group references without a depth limit",
				"vulnerabilities":[{"package":{"ecosystem":"other","name":"ext-soap"},"vulnerable_version_range":"< 8.2.37"},
				{"package":{"ecosystem":"other","name":"ext-soap"},"vulnerable_version_range":">= 8.3.0, < 8.3.38"}]},
				{"ghsa_id":"GHSA-sem-pacote","cve_id":null,"summary":"Heap overflow","vulnerabilities":[{"package":{"name":""},"vulnerable_version_range":"< 8.4.2"}]}]`))
		case r.URL.Path == "/index.json":
			w.Write([]byte(`{"2":{"cve":["CVE-2026-2"],"vulnerable":"22.x || 24.x || 26.x","patched":"^22.23.4 || ^24.22.1","description":"Permission Model bypass\nsegunda linha","ref":"https://nodejs.org/x","severity":"high"},
				"10":{"cve":[],"vulnerable":">=4.0.0 <4.8.1","patched":"^4.8.1","overview":"antigo","severity":"unknown"},
				"3":{"cve":["CVE-x"],"vulnerable":"???","patched":"","description":"sem faixa"}}`))
		default:
			t.Errorf("pedido inesperado: %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	ctx := context.Background()

	f := &corpus.FonteEspelho{URL: srv.URL}
	b, err := f.Baixar(ctx, "npm", "expressjs/express", []string{"express"})
	if err != nil {
		t.Fatal(err)
	}
	esp, err := corpus.LerEspelho(b)
	if err != nil {
		t.Fatal(err)
	}
	ex := esp.Por["express"]
	if len(ex) != 2 || ex[0].CVE != "CVE-2024-43796" || ex[0].AffectedVersions != "< 4.20.0|>= 5.0.0-alpha.1, < 5.0.0" ||
		ex[1].AffectedVersions != "< 4.19.2" || ex[0].Severity == nil || *ex[0].Severity != "low" {
		t.Fatalf("npm: %+v", ex)
	}
	if !mapa.Afetada("4.19.2", ex[0].AffectedVersions) || mapa.Afetada("4.20.0", ex[0].AffectedVersions) {
		t.Fatal("faixa do npm não casa com o comparador")
	}
	if _, err := f.Baixar(ctx, "npm", "x/y", []string{"@types/*"}); err == nil {
		t.Fatal("npm com curinga devia ser recusado")
	}

	b, err = f.Baixar(ctx, "ghsa_repo", "php/php-src", []string{"php/php-src"}, "php/php-src")
	if err != nil {
		t.Fatal(err)
	}
	esp, _ = corpus.LerEspelho(b)
	ph := esp.Por["php/php-src"]
	if len(ph) != 2 || !strings.HasPrefix(ph[0].Title, "ext-soap: SOAP WSDL") || ph[0].AffectedVersions != "< 8.2.37|>= 8.3.0, < 8.3.38" ||
		ph[1].Title != "Heap overflow" {
		t.Fatalf("ghsa_repo: %+v", ph)
	}
	if !mapa.Afetada("php-8.3.37", ph[0].AffectedVersions) || mapa.Afetada("php-8.3.38", ph[0].AffectedVersions) {
		t.Fatal("faixa do php-src não casa com a tag")
	}

	f = &corpus.FonteEspelho{URL: srv.URL + "/index.json"}
	b, err = f.Baixar(ctx, "nodejs_core", "nodejs/node", []string{"node"})
	if err != nil {
		t.Fatal(err)
	}
	esp, _ = corpus.LerEspelho(b)
	nd := esp.Por["node"]
	if len(nd) != 2 || nd[0].CVE != "CVE-2026-2" || nd[0].Title != "Permission Model bypass" ||
		nd[0].AffectedVersions != ">=22.0.0,<22.23.4|>=24.0.0,<24.22.1|>=26.0.0,<27.0.0" || nd[1].Severity != nil {
		t.Fatalf("nodejs_core: %+v", nd)
	}
	for v, quer := range map[string]bool{"v24.22.0": true, "v24.22.1": false, "v26.30.0": true, "v20.1.0": false} {
		if mapa.Afetada(v, nd[0].AffectedVersions) != quer {
			t.Fatalf("%s afetada=%v", v, !quer)
		}
	}
	if _, err := (&corpus.FonteEspelho{}).Baixar(ctx, "pypi", "a/b", nil); err == nil {
		t.Fatal("ecossistema sem fonte devia falhar")
	}
}

func TestFaixaNode(t *testing.T) {
	casos := map[[2]string]string{
		{"20.x || 22.x", "^20.19.2 || ^22.15.1"}: ">=20.0.0,<20.19.2|>=22.0.0,<22.15.1",
		{">=4.0.0 <4.8.1", "^4.8.1"}:             ">=4.0.0,<4.8.1",
		{"18.x", ""}:                             ">=18.0.0,<19.0.0",
		{"qualquer coisa", "^1.0.0"}:             "",
	}
	for in, quer := range casos {
		if got := corpus.FaixaNode(in[0], in[1]); got != quer {
			t.Fatalf("FaixaNode(%q, %q) = %q, queria %q", in[0], in[1], got, quer)
		}
	}
}
