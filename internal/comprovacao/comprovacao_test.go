package comprovacao

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"batedor/internal/acoplador"
	"batedor/internal/caca"
	"batedor/internal/fonte"
	"batedor/internal/lab"
	"batedor/internal/llm"
	"batedor/internal/nucleo"
)

const raizLaravel = "../../acopladores/laravel/batedor"

func manifesto(t *testing.T) (*acoplador.Manifesto, *acoplador.Prompts, *nucleo.Integridade) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(raizLaravel, "manifesto.json"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := acoplador.LerManifesto(b)
	if err != nil {
		t.Fatal(err)
	}
	p, erros := acoplador.CarregarPrompts(filepath.Join(raizLaravel, "prompts"), m)
	if len(erros) > 0 {
		t.Fatal(erros)
	}
	ig, err := nucleo.CompilarIntegridade(*m.Integridade)
	if err != nil {
		t.Fatal(err)
	}
	return m, p, ig
}

// Prova da F6: os 20 COMPROVADO da rodada antiga 20261124-190644 recebem, pelo Batedor, os
// mesmos rótulos da etapa 8 (9 CVE_CANDIDATA, 7 NAO_E_CVE, 4 NAO_MEDIDO — 3 decididos pela
// integridade, 1 pelo modelo de ameaça). O portão 0 é RECALCULADO com as regras do manifesto
// sobre o PoC e a saída em disco; os portões 1 e 2 entram com o que o antigo consultou/ouviu
// (a consulta viva de 24/11 e a resposta do modelo não se repetem) e passam pela tabela do núcleo.
func TestEtapa8DaRodadaAntiga(t *testing.T) {
	_, _, ig := manifesto(t)
	f, err := os.Open("../../testdata/etapa8/20261124-190644.json.gz")
	if os.IsNotExist(err) {
		// achados reais (com PoC) de uma rodada: ficam fora do repositório público (.gitignore)
		t.Skip("testdata/etapa8 ausente (resultado de rodada, não versionado)")
	}
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		PorVeredito map[string]int `json:"por_veredito"`
		Itens       []struct {
			Nonce, Parte, Fonte, Saida string
			Hipotese                   map[string]string
			Ineditismo                 struct {
				Checagens map[string]string
				PorQue    *string `json:"por_que"`
			}
			Ameaca struct {
				Resposta map[string]any
				Nivel    string
			}
			Antigo struct {
				Integridade string
			}
			Esperado   string
			DecididoEm *string `json:"decidido_em"`
		}
	}
	if err := json.NewDecoder(gz).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Itens) != 20 {
		t.Fatalf("itens: %d", len(doc.Itens))
	}
	c := &Config{Integ: ig}
	got := map[string]int{}
	porPortao := map[string]int{}
	for _, it := range doc.Itens {
		p0 := c.PortaoIntegridade(it.Hipotese["onde"], it.Fonte, it.Saida)
		var chs []nucleo.Checagem
		for _, n := range []string{"git", "changelog", "ghsa", "github", "cve"} {
			e, ok := it.Ineditismo.Checagens[n]
			if !ok {
				continue
			}
			ch := nucleo.Checagem{Nome: n, Estado: e, Viva: n == "ghsa" || n == "github" || n == "cve"}
			if e == nucleo.ChecagemAchou && it.Ineditismo.PorQue != nil {
				ch.PorQue = *it.Ineditismo.PorQue
			}
			chs = append(chs, ch)
		}
		p1 := nucleo.AgregarIneditismo(chs, "")
		p2, ok := nucleo.ConverterAmeaca(it.Ameaca.Resposta, it.Ameaca.Nivel)
		if !ok {
			t.Fatalf("%s: resposta do portão 2 fora do vocabulário: %v", it.Nonce, it.Ameaca.Resposta)
		}
		d := nucleo.Decidir([]nucleo.Portao{p0, p1, p2})
		em := ""
		if it.DecididoEm != nil {
			em = *it.DecididoEm
		}
		if d.Veredito != it.Esperado || d.DecididoEm != em {
			t.Errorf("%s (%s): Batedor %s/%q, antigo %s/%q — portão 0 %s (antigo %s): %s",
				it.Nonce, it.Hipotese["onde"], d.Veredito, d.DecididoEm, it.Esperado, em, p0.Estado, it.Antigo.Integridade, p0.PorQue)
		}
		got[d.Veredito]++
		if d.Veredito == nucleo.NaoMedido {
			porPortao[d.DecididoEm]++
		}
	}
	for k, v := range doc.PorVeredito {
		if got[k] != v {
			t.Errorf("%s: Batedor %d, antigo %d", k, got[k], v)
		}
	}
	if got[nucleo.CVECandidata] != 9 || got[nucleo.NaoECVE] != 7 || got[nucleo.NaoMedido] != 4 ||
		porPortao[nucleo.PortaoIntegridade] != 3 || porPortao[nucleo.PortaoModeloDeAmeaca] != 1 {
		t.Fatalf("distribuição: %v, NAO_MEDIDO por portão: %v", got, porPortao)
	}
}

// ---------- etapa 8 + 9 de ponta a ponta, com dublês ----------

type gitFalso struct {
	commits   map[string][]fonte.CommitDatado
	changelog string
}

func (g *gitFalso) CommitDe(ctx context.Context, ref string) (string, error) {
	return "abcdef0123456789", nil
}
func (g *gitFalso) CommitsAposNoArquivo(ctx context.Context, tag, arq string) ([]fonte.CommitDatado, []string, error) {
	return g.commits[arq], []string{"refs/heads/13.x"}, nil
}
func (g *gitFalso) Mostrar(ctx context.Context, ref, c string) (string, error) {
	if c == "CHANGELOG.md" {
		return g.changelog, nil
	}
	return "", fmt.Errorf("não existe")
}
func (g *gitFalso) HeadRemoto(ctx context.Context) string             { return "abcdef0123456789" }
func (g *gitFalso) ContarApos(ctx context.Context, tag string) string { return "3" }

type webFalsa struct {
	mu   sync.Mutex
	urls []string
	ghsa string
	erro bool
}

func (w *webFalsa) JSON(ctx context.Context, u string, v any) error {
	w.mu.Lock()
	w.urls = append(w.urls, u)
	w.mu.Unlock()
	if w.erro {
		return fmt.Errorf("HTTP 503")
	}
	corpo := `{"vulnerabilities":[]}`
	switch {
	case strings.Contains(u, "/advisories"):
		corpo = w.ghsa
		if corpo == "" {
			corpo = "[]"
		}
	case strings.Contains(u, "/search/issues"):
		corpo = `{"items":[]}`
	}
	return json.Unmarshal([]byte(corpo), v)
}

type labEco struct{ exec int }

func (l *labEco) RodarPoC(ctx context.Context, p *lab.Pronto, ped lab.PedidoPoC) (*lab.ResultadoPoC, error) {
	l.exec++
	_ = os.MkdirAll(ped.Dir, 0o750)
	_ = os.WriteFile(filepath.Join(ped.Dir, "poc.php"), []byte(ped.Codigo), 0o640)
	_ = os.WriteFile(filepath.Join(ped.Dir, "saida.txt"), []byte(ped.Codigo), 0o640)
	return &lab.ResultadoPoC{Execucao: nucleo.Execucao{Estado: nucleo.ExecRodou, Marcadores: nucleo.LerMarcadores(ped.Codigo, ped.Nonce)}, Saida: ped.Codigo}, nil
}

var positivo = "EXECUCAO_NONCE: __NONCE__\nCONTROLE_POSITIVO_OK: __NONCE__\nEFEITO_OBSERVADO: __NONCE__ disparou\n"

func item(t *testing.T, dir string, n int, onde, como, poc string) *caca.Item {
	t.Helper()
	nonce := fmt.Sprintf("%016x", 0xabc000+n)
	p := filepath.Join(dir, "pocs", "Auth-"+nonce)
	_ = os.MkdirAll(p, 0o750)
	_ = os.WriteFile(filepath.Join(p, "poc.php"), []byte(poc), 0o640)
	_ = os.WriteFile(filepath.Join(p, "saida.txt"), []byte(strings.ReplaceAll(positivo, "__NONCE__", nonce)), 0o640)
	return &caca.Item{N: n, Parte: "Auth", Tag: "v13.28.0", Nonce: nonce, Estado: nucleo.ItemAvaliado, Veredito: nucleo.Comprovado,
		Hipotese: caca.Hipotese{Onde: onde, Classe: "CWE-287", Entrada: "e", Mecanismo: "m", Efeito: "ef", Precondicao: "p", ComoTestar: como},
		Autoria:  &llm.Alvo{Casa: "gpt", Modelo: "gpt-6.2-astra"},
		Modelos:  map[string]*caca.Quem{"comprovador": {Casa: "claude", Modelo: "opus"}}}
}

func montar(t *testing.T, web *webFalsa, comRede bool) (*Config, *caca.Estado, *labEco) {
	t.Helper()
	m, p, ig := manifesto(t)
	rt, err := llm.NovoRoteador(llm.PoliticaMista(), &caca.Duble{Controles: map[string]string{"positivo": positivo}, CampoPoC: "php"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	g := &gitFalso{commits: map[string][]fonte.CommitDatado{
		"src/Illuminate/Auth/TokenGuard.php":   {{Sha: "1234567890abcdef", Data: "2026-10-20", Assunto: "[13.x] Fix TokenGuard accepting non-string tokens"}},
		"src/Illuminate/Auth/SessionGuard.php": {{Sha: "fedcba0987654321", Data: "2026-10-21", Assunto: "Refactor guard helpers"}}},
		changelog: "## v13.29.0\n* Fix something in SessionGuard login\n"}
	l := &labEco{}
	c := &Config{Man: m, Integ: ig, Prompts: p, RT: rt, Git: g, Web: web, ComRede: comRede, Lab: l, Dir: dir, Rotulo: "teste",
		PrepararLab: func(ctx context.Context, tag string) (*lab.Pronto, error) {
			return &lab.Pronto{Tag: tag, Dir: dir}, nil
		}}
	dublê := "<?php\nclass RecordingGuardStore {}\n$store = new RecordingGuardStore();\n$g = new RequestGuard($store, $x);\n"
	e := &caca.Estado{Itens: []*caca.Item{
		item(t, dir, 1, "src/Illuminate/Auth/SessionGuard.php:120 (attempt)", "positivo", "<?php\necho 1;\n"),
		item(t, dir, 2, "src/Illuminate/Auth/Access/Gate.php:300 (inspect)", "conserto", "<?php\necho 2;\n"),
		item(t, dir, 3, "src/Illuminate/Auth/TokenGuard.php:60 (user)", "positivo", "<?php\necho 3;\n"),
		item(t, dir, 4, "src/Illuminate/Auth/RequestGuard.php:40 (user)", "positivo", dublê),
		{N: 5, Parte: "Auth", Veredito: nucleo.RefutadoPorExecucao, Nonce: "ffffffffffffffff"},
	}}
	return c, e, l
}

func TestEtapas8e9ComDubles(t *testing.T) {
	web := &webFalsa{}
	c, e, l := montar(t, web, true)
	r8 := c.Comprovar(context.Background(), e)
	r8.Aplicar(e)
	quer := map[int][2]string{1: {nucleo.CVECandidata, ""}, 2: {nucleo.NaoECVE, nucleo.PortaoModeloDeAmeaca},
		3: {nucleo.Conhecida, nucleo.PortaoIneditismo}, 4: {nucleo.NaoMedido, nucleo.PortaoIntegridade}}
	if r8.ComprovadosNaCaca != 4 || len(r8.Itens) != 4 {
		t.Fatalf("etapa 8: %+v", r8)
	}
	for _, it := range e.Itens[:4] {
		q := quer[it.N]
		if it.Comprovacao == nil || it.Comprovacao.Veredito != q[0] || it.Comprovacao.DecididoEm != q[1] {
			t.Fatalf("item %d: %+v", it.N, it.Comprovacao)
		}
	}
	if e.Itens[4].Comprovacao != nil {
		t.Fatal("REFUTADO não passa pela etapa 8")
	}
	// separação do portão 2: o autor é gpt → o modelo de ameaça roda em claude (forte)
	for _, x := range r8.Itens {
		p := x.Portoes[nucleo.PortaoModeloDeAmeaca]
		if p.Detalhe["nivel"] != "forte" || !strings.HasPrefix(fmt.Sprint(p.Detalhe["modelo"]), "claude/") {
			t.Fatalf("portão 2 sem separação: %+v", p.Detalhe)
		}
	}
	// o ineditismo do item 1 tem indício do changelog e passou
	p1 := r8.Itens[0].Portoes[nucleo.PortaoIneditismo]
	if r8.Itens[0].N != 1 || p1.Estado != nucleo.PortaoPassou || !strings.Contains(p1.Ressalva, "indício") {
		t.Fatalf("ineditismo do item 1: %+v", p1)
	}
	if _, err := os.Stat(filepath.Join(c.Dir, "comprovacao.json")); err != nil {
		t.Fatal(err)
	}
	for _, u := range web.urls {
		if !strings.HasPrefix(u, "https://api.github.com/") && !strings.HasPrefix(u, "https://services.nvd.nist.gov/") {
			t.Fatalf("consulta fora das fontes: %s", u)
		}
	}

	r9 := c.Reproduzir(context.Background(), e, r8, false)
	r9.Aplicar(e)
	if r9.Candidatas != 1 || r9.ProntosParaHumano != 1 || r9.Itens[0].Estado != nucleo.Conferido || l.exec != 1 {
		t.Fatalf("etapa 9: %+v (lab %d)", r9, l.exec)
	}
	if r9.Itens[0].Conferencia.Nonce == e.Itens[0].Nonce {
		t.Fatal("a conferência tem de usar nonce NOVO")
	}
	if !e.Itens[0].Reproducao.ProntoParaHumano {
		t.Fatal("pronto para humano não voltou ao item")
	}
	rot, err := os.ReadFile(filepath.Join(c.Dir, "reproducao", "Auth-"+r9.Itens[0].Conferencia.Nonce, "ROTEIRO.md"))
	if err != nil || !strings.Contains(string(rot), "CONFERIDO") {
		t.Fatalf("ROTEIRO.md: %v %s", err, rot)
	}
	// reaproveita o CONFERIDO numa segunda passada
	r9b := c.Reproduzir(context.Background(), e, r8, false)
	if r9b.Reaproveitados != 1 || l.exec != 1 {
		t.Fatalf("reaproveitamento: %+v", r9b)
	}
	md := r8.Markdown() + r9.Markdown()
	for _, s := range []string{"CVE_CANDIDATA", "CONHECIDA", "NAO_MEDIDO", "pronto p/ humano"} {
		if !strings.Contains(md, s) {
			t.Fatalf("capítulo sem %q", s)
		}
	}
	md2 := caca.Laudo(e, c.Man)
	if !strings.Contains(md2, "**etapa 8**: `CVE_CANDIDATA`") || !strings.Contains(md2, "Etapa 9") {
		t.Fatal("o laudo não mostra as etapas 8/9")
	}
}

// Sem rede: nenhuma consulta viva → portão 1 indisponível → INDISPONIVEL (o antigo dava "passou").
func TestSemRedeNaoViraCandidata(t *testing.T) {
	web := &webFalsa{}
	c, e, _ := montar(t, web, false)
	r8 := c.Comprovar(context.Background(), e)
	if len(web.urls) != 0 {
		t.Fatal("rede desligada consultou a web")
	}
	for _, x := range r8.Itens {
		if x.Veredito == nucleo.CVECandidata {
			t.Fatalf("CVE_CANDIDATA sem ineditismo medido: %+v", x)
		}
	}
	if r8.PorVeredito[nucleo.Indisponivel] != 1 || r8.PorVeredito[nucleo.Conhecida] != 1 {
		t.Fatalf("%v", r8.PorVeredito)
	}
}

// GHSA ao vivo que afeta a versão e descreve o ponto → CONHECIDA.
func TestGHSADescreveOPonto(t *testing.T) {
	web := &webFalsa{ghsa: `[{"ghsa_id":"GHSA-x","cve_id":"CVE-2026-1","summary":"SessionGuard bypass","description":"",
		"vulnerabilities":[{"package":{"name":"laravel/framework"},"vulnerable_version_range":">= 13.0.0, < 13.29.0"}]}]`}
	c, e, _ := montar(t, web, true)
	r8 := c.Comprovar(context.Background(), e)
	for _, x := range r8.Itens {
		if x.N == 1 && (x.Veredito != nucleo.Conhecida || !strings.Contains(x.PorQue, "CVE-2026-1")) {
			t.Fatalf("%+v", x)
		}
	}
	achou := false
	for _, u := range web.urls {
		if strings.Contains(u, "/advisories?") {
			achou = true
			if !strings.Contains(u, "affects=laravel%2Fframework%40") {
				t.Fatalf("a consulta GHSA não leva a versão: %s", u)
			}
		}
	}
	if !achou {
		t.Fatal("GHSA não foi consultado")
	}
}

func TestTermosERegex(t *testing.T) {
	m, _, ig := manifesto(t)
	ac := ig.Acusada("src/Illuminate/Auth/TokenGuard.php:60 (user)")
	ts := termos(ac, m.GenericasDoIneditismo(), m.Fonte.Extensoes)
	if strings.Join(ts, ",") != "TokenGuard" {
		t.Fatalf("termos: %v (%+v)", ts, ac)
	}
	for s, q := range map[string]bool{"[13.x] Fix guard": true, "Correção de segurança": true, "Refactor": false, "prefixed": false,
		"Hash the token in TokenGuard::validate() when hashing is enabled (#62336)": true,
		"Sanitize header names": true, "Fixtures for the cache": false, "invalidate cache": false} {
		if rxCorrecao.MatchString(s) != q {
			t.Fatalf("%q", s)
		}
	}
}

// O commit que cita o ponto acusado vem antes do que só casou a palavra de correção.
func TestGitCitaOPontoPrimeiro(t *testing.T) {
	g := &gitFalso{commits: map[string][]fonte.CommitDatado{"src/Illuminate/Auth/TokenGuard.php": {
		{Sha: "2d9330de8067aaaa", Data: "2026-12-07", Assunto: "Remove @param tags that duplicate native types in Validation, Auth"},
		{Sha: "1e10b7140486aaaa", Data: "2026-11-06", Assunto: "Hash the token in TokenGuard::validate() when hashing is enabled (#62336)"},
		{Sha: "ffff00000000aaaa", Data: "2026-11-01", Assunto: "Tidy up docblocks"},
	}}}
	c := porGit(context.Background(), g, "v13.28.0", "src/Illuminate/Auth/TokenGuard.php", []string{"TokenGuard"})
	if c.Estado != nucleo.ChecagemAchou || !strings.Contains(c.PorQue, "Hash the token") {
		t.Fatalf("%+v", c)
	}
	s := c.Detalhe["commits_suspeitos"].([]map[string]string)
	if len(s) != 2 || s[0]["cita_o_ponto"] != "sim" || s[1]["cita_o_ponto"] != "" {
		t.Fatalf("ordem: %+v", s)
	}
}

// Item que deixa de ser candidata perde o roteiro antigo; o reproducao.json velho é arquivado.
func TestEtapa8NovaLimpaReproducaoVelha(t *testing.T) {
	it := &caca.Item{N: 1, Nonce: "abc", Reproducao: &caca.ItemEtapa9{Estado: nucleo.Conferido, ProntoParaHumano: true}}
	e := &caca.Estado{Itens: []*caca.Item{it}}
	r8 := &Etapa8{Itens: []ItemEtapa8{{Nonce: "abc", DecisaoEtapa8: nucleo.DecisaoEtapa8{Veredito: nucleo.Conhecida}}}}
	r8.Aplicar(e)
	if it.Reproducao != nil || it.Comprovacao.Veredito != nucleo.Conhecida {
		t.Fatalf("%+v %+v", it.Reproducao, it.Comprovacao)
	}
	dir := t.TempDir()
	c := &Config{Dir: dir}
	if err := c.ArquivarReproducao(); err != nil {
		t.Fatal("sem arquivo não é erro:", err)
	}
	_ = os.WriteFile(filepath.Join(dir, "reproducao.json"), []byte(`{"itens":[]}`), 0o640)
	if err := c.ArquivarReproducao(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "reproducao.json")); !os.IsNotExist(err) {
		t.Fatal("reproducao.json ficou")
	}
	if _, err := os.Stat(filepath.Join(dir, "reproducao.anterior.json")); err != nil {
		t.Fatal(err)
	}
}

type webMapa map[string]string

func (w webMapa) JSON(ctx context.Context, u string, v any) error {
	for k, corpo := range w {
		if strings.Contains(u, k) {
			return json.Unmarshal([]byte(corpo), v)
		}
	}
	return fmt.Errorf("HTTP 404 %s", u)
}

// Portão 1 nos ecossistemas novos: advisories do próprio repositório (php-src) e índice do
// security-wg (núcleo do Node.js), com a mesma régua do GHSA global.
func TestIneditismoGHSARepoENode(t *testing.T) {
	ctx := context.Background()
	web := webMapa{
		"/repos/php/php-src/security-advisories": `[{"ghsa_id":"GHSA-a","cve_id":"CVE-2026-9","summary":"Heap overflow in php_url_parse_ex",
			"description":"","vulnerabilities":[{"package":{"name":""},"vulnerable_version_range":">= 8.4.0, < 8.4.15"}]}]`,
		"security-wg": `{"300":{"cve":["CVE-2026-7"],"vulnerable":"24.x","patched":"^24.22.1","description":"Permission Model bypass with fs.realpathSync","overview":""}}`,
	}
	if ch := porGHSARepo(ctx, web, "php/php-src", "8.4.14", []string{"php_url_parse_ex"}); ch.Estado != nucleo.ChecagemAchou {
		t.Fatalf("php-src afetado e citado: %+v", ch)
	}
	if ch := porGHSARepo(ctx, web, "php/php-src", "8.4.14", []string{"zend_hash"}); ch.Estado != nucleo.ChecagemIndicio {
		t.Fatalf("php-src afetado sem citar: %+v", ch)
	}
	if ch := porGHSARepo(ctx, web, "php/php-src", "8.4.15", []string{"php_url_parse_ex"}); ch.Estado != nucleo.ChecagemNaoAchou {
		t.Fatalf("php-src corrigido: %+v", ch)
	}
	if ch := porIndiceNode(ctx, web, "24.22.0", []string{"realpathSync"}); ch.Estado != nucleo.ChecagemAchou {
		t.Fatalf("node afetado e citado: %+v", ch)
	}
	if ch := porIndiceNode(ctx, web, "24.22.1", []string{"realpathSync"}); ch.Estado != nucleo.ChecagemNaoAchou {
		t.Fatalf("node corrigido: %+v", ch)
	}
	if ch := porGHSARepo(ctx, webMapa{}, "php/php-src", "8.4.14", nil); ch.Estado != nucleo.ChecagemIndisponivel {
		t.Fatalf("falha de rede tem de ser indisponível: %+v", ch)
	}
}

// Monorepo npm: o advisory está no pacote afetado (react-server-dom-webpack), não no primeiro.
func TestGHSAVariosPacotes(t *testing.T) {
	web := webMapa{
		"affects=react-server-dom-webpack%4019.2.0": `[{"ghsa_id":"GHSA-fv66","cve_id":"CVE-2025-55182","summary":"RCE in React Server Components (decodeReply)",
			"vulnerabilities":[{"package":{"name":"react-server-dom-webpack"},"vulnerable_version_range":">= 19.0.0, < 19.2.1"}]}]`,
		"affects=react%4019.2.0":     `[]`,
		"affects=react-dom%4019.2.0": `[]`,
	}
	ch := porGHSAPacotes(context.Background(), web, "NPM", []string{"react", "react-dom", "react-server-dom-webpack"}, "19.2.0", []string{"decodeReply"})
	if ch.Estado != nucleo.ChecagemAchou || !strings.Contains(ch.PorQue, "CVE-2025-55182") {
		t.Fatalf("%+v", ch)
	}
	ch = porGHSAPacotes(context.Background(), web, "NPM", []string{"react", "react-dom"}, "19.2.0", []string{"decodeReply"})
	if ch.Estado != nucleo.ChecagemNaoAchou || !strings.Contains(ch.PorQue, "react, react-dom") {
		t.Fatalf("%+v", ch)
	}
}
