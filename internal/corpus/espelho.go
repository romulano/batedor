package corpus

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// FonteEspelho baixa a lista de advisories de um ecossistema e a devolve no formato do espelho
// (o da API do Packagist). Tipos: packagist; npm (GitHub Advisory Database, por pacote);
// ghsa_repo (advisories publicados no próprio repositório, ex.: php/php-src); nodejs_core
// (índice do Node.js security-wg). Outro ecossistema entra aqui sem mudar o resto.
type FonteEspelho struct {
	HTTP *http.Client
	URL  string // troca a URL base da fonte (testes)
}

const (
	urlPackagist  = "https://packagist.org/api/security-advisories/?updatedSince=100"
	urlGitHubAPI  = "https://api.github.com"
	urlNodeIndice = "https://raw.githubusercontent.com/nodejs/security-wg/main/vuln/core/index.json"
)

// TiposDeEcossistema que têm fonte de advisories.
var TiposDeEcossistema = []string{"packagist", "npm", "ghsa_repo", "nodejs_core"}

// Baixar devolve o espelho FILTRADO pelos pacotes do acoplador (nome do repositório + padrões),
// no formato {"advisories": {...}}, pronto para gravar. `repoGHSA` só vale para ghsa_repo.
func (f *FonteEspelho) Baixar(ctx context.Context, ecossistema, repositorio string, pacotes []string, repoGHSA ...string) ([]byte, error) {
	var esp *Espelho
	var err error
	switch ecossistema {
	case "packagist":
		var b []byte
		if b, err = f.baixar(ctx, f.url(urlPackagist)); err == nil {
			esp, err = LerEspelho(b)
		}
	case "npm":
		esp, err = f.npm(ctx, pacotes)
	case "ghsa_repo":
		r := repositorio
		if len(repoGHSA) > 0 && repoGHSA[0] != "" {
			r = repoGHSA[0]
		}
		esp, err = f.ghsaRepo(ctx, r, repositorio)
	case "nodejs_core":
		esp, err = f.nodeCore(ctx, repositorio, pacotes)
	default:
		return nil, fmt.Errorf("ecossistema %q sem fonte de advisories implementada", ecossistema)
	}
	if err != nil {
		return nil, err
	}
	return FiltrarEspelho(esp, repositorio, pacotes)
}

func (f *FonteEspelho) url(padrao string) string {
	if f.URL != "" {
		return f.URL
	}
	return padrao
}

func (f *FonteEspelho) cliente() *http.Client {
	if f.HTTP != nil {
		return f.HTTP
	}
	return &http.Client{Timeout: 2 * time.Minute}
}

func (f *FonteEspelho) pedir(ctx context.Context, u string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "batedor")
	if strings.Contains(u, "api.github.com") {
		req.Header.Set("Accept", "application/vnd.github+json")
	}
	resp, err := f.cliente().Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("advisories: HTTP %d em %s", resp.StatusCode, u)
	}
	return resp, nil
}

func (f *FonteEspelho) baixar(ctx context.Context, u string) ([]byte, error) {
	resp, err := f.pedir(ctx, u)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return io.ReadAll(io.LimitReader(resp.Body, 64<<20))
}

var rxProxima = regexp.MustCompile(`<([^>]+)>;\s*rel="next"`)

// paginas segue o cabeçalho Link do GitHub (no máximo 10 páginas de 100).
func (f *FonteEspelho) paginas(ctx context.Context, u string) ([]json.RawMessage, error) {
	var todos []json.RawMessage
	for i := 0; u != "" && i < 10; i++ {
		resp, err := f.pedir(ctx, u)
		if err != nil {
			return nil, err
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
		resp.Body.Close()
		if err != nil {
			return nil, err
		}
		var pag []json.RawMessage
		if err := json.Unmarshal(b, &pag); err != nil {
			return nil, fmt.Errorf("advisories: resposta ilegível de %s: %w", u, err)
		}
		todos = append(todos, pag...)
		u = ""
		if m := rxProxima.FindStringSubmatch(resp.Header.Get("Link")); m != nil {
			u = m[1]
		}
	}
	return todos, nil
}

// advisoryGitHub: o que interessa do formato do GitHub (global e de repositório).
type advisoryGitHub struct {
	GHSA       string  `json:"ghsa_id"`
	CVE        *string `json:"cve_id"`
	Link       string  `json:"html_url"`
	Resumo     string  `json:"summary"`
	Severidade *string `json:"severity"`
	Publicado  string  `json:"published_at"`
	Retirado   *string `json:"withdrawn_at"`
	Vulns      []struct {
		Pacote struct {
			Nome string `json:"name"`
		} `json:"package"`
		Faixa string `json:"vulnerable_version_range"`
	} `json:"vulnerabilities"`
}

func (a advisoryGitHub) paraEspelho(pacote, faixa, titulo string) Advisory {
	cve := ""
	if a.CVE != nil {
		cve = *a.CVE
	}
	return Advisory{AdvisoryID: a.GHSA, PackageName: pacote, RemoteID: a.GHSA, Title: titulo, Link: a.Link, CVE: cve,
		AffectedVersions: faixa, Source: "GitHub", ReportedAt: a.Publicado, Severity: a.Severidade}
}

// faixaDoGitHub: ">= 8.3.0, < 8.3.38" já é o dialeto do comparador (vírgula = e); faixas de
// vulnerabilidades diferentes viram alternativas com "|".
func faixaDoGitHub(faixas []string) string {
	var out []string
	for _, f := range faixas {
		f = strings.TrimSpace(f)
		if f != "" && !contem(out, f) {
			out = append(out, f)
		}
	}
	return strings.Join(out, "|")
}

// npm: um pedido por pacote (o GitHub filtra pelo `affects`); padrão com * não serve aqui.
func (f *FonteEspelho) npm(ctx context.Context, pacotes []string) (*Espelho, error) {
	esp := &Espelho{Por: map[string][]Advisory{}}
	for _, p := range pacotes {
		if strings.ContainsAny(p, "*?[") {
			return nil, fmt.Errorf("npm: o pacote %q tem curinga; liste os pacotes um a um", p)
		}
		u := f.url(urlGitHubAPI) + "/advisories?ecosystem=npm&per_page=100&affects=" + url.QueryEscape(p)
		brutos, err := f.paginas(ctx, u)
		if err != nil {
			return nil, err
		}
		lista := []Advisory{}
		for _, b := range brutos {
			var a advisoryGitHub
			if json.Unmarshal(b, &a) != nil || a.Retirado != nil {
				continue
			}
			var faixas []string
			for _, v := range a.Vulns {
				if v.Pacote.Nome == p {
					faixas = append(faixas, v.Faixa)
				}
			}
			if len(faixas) == 0 {
				continue
			}
			lista = append(lista, a.paraEspelho(p, faixaDoGitHub(faixas), a.Resumo))
		}
		esp.Pacotes = append(esp.Pacotes, p)
		esp.Por[p] = lista
	}
	return esp, nil
}

// ghsaRepo: advisories publicados no repositório. O nome de pacote que o projeto põe em cada um
// é irregular (no php-src: vazio, "ext-soap", "php-src", "engine"…), então todos ficam sob o
// nome do repositório e o pacote vai na frente do título, onde o corpus acha o componente.
func (f *FonteEspelho) ghsaRepo(ctx context.Context, repoGHSA, repositorio string) (*Espelho, error) {
	u := f.url(urlGitHubAPI) + "/repos/" + repoGHSA + "/security-advisories?state=published&per_page=100"
	brutos, err := f.paginas(ctx, u)
	if err != nil {
		return nil, err
	}
	lista := []Advisory{}
	for _, b := range brutos {
		var a advisoryGitHub
		if json.Unmarshal(b, &a) != nil || a.Retirado != nil {
			continue
		}
		var faixas, nomes []string
		for _, v := range a.Vulns {
			faixas = append(faixas, v.Faixa)
			if n := strings.TrimSpace(v.Pacote.Nome); n != "" && !contem(nomes, n) {
				nomes = append(nomes, n)
			}
		}
		titulo := a.Resumo
		if len(nomes) > 0 {
			titulo = strings.Join(nomes, ", ") + ": " + titulo
		}
		lista = append(lista, a.paraEspelho(repositorio, faixaDoGitHub(faixas), titulo))
	}
	return &Espelho{Pacotes: []string{repositorio}, Por: map[string][]Advisory{repositorio: lista}}, nil
}

// nodeCore: índice do Node.js security-wg ({id: {cve, vulnerable, patched, ...}}).
func (f *FonteEspelho) nodeCore(ctx context.Context, repositorio string, pacotes []string) (*Espelho, error) {
	b, err := f.baixar(ctx, f.url(urlNodeIndice))
	if err != nil {
		return nil, err
	}
	var idx map[string]struct {
		CVE        []string `json:"cve"`
		Vulneravel string   `json:"vulnerable"`
		Corrigido  string   `json:"patched"`
		Descricao  string   `json:"description"`
		Visao      string   `json:"overview"`
		Ref        string   `json:"ref"`
		Severidade string   `json:"severity"`
		Publicado  string   `json:"publish_date"`
	}
	if err := json.Unmarshal(b, &idx); err != nil {
		return nil, fmt.Errorf("nodejs_core: índice ilegível: %w", err)
	}
	ids := make([]string, 0, len(idx))
	for id := range idx {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return numero(ids[i]) < numero(ids[j]) })
	nome := repositorio
	if len(pacotes) > 0 && !strings.ContainsAny(pacotes[0], "*?[") {
		nome = pacotes[0]
	}
	lista := []Advisory{}
	for _, id := range ids {
		v := idx[id]
		faixa := FaixaNode(v.Vulneravel, v.Corrigido)
		if faixa == "" {
			continue
		}
		titulo := v.Descricao
		if titulo == "" {
			titulo = v.Visao
		}
		if i := strings.IndexAny(titulo, "\n"); i > 0 {
			titulo = titulo[:i]
		}
		if len(titulo) > 300 {
			titulo = titulo[:300]
		}
		cve := ""
		if len(v.CVE) > 0 {
			cve = v.CVE[0]
		}
		var sev *string
		if s := strings.ToLower(strings.TrimSpace(v.Severidade)); s != "" && s != "unknown" {
			sev = &s
		}
		lista = append(lista, Advisory{AdvisoryID: "nodejs-core-" + id, PackageName: nome, RemoteID: id, Title: titulo,
			Link: v.Ref, CVE: cve, AffectedVersions: faixa, Source: "nodejs/security-wg", ReportedAt: v.Publicado, Severity: sev})
	}
	return &Espelho{Pacotes: []string{nome}, Por: map[string][]Advisory{nome: lista}}, nil
}

func numero(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return 1 << 30
		}
		n = n*10 + int(c-'0')
	}
	return n
}

var (
	rxMajorX  = regexp.MustCompile(`^v?(\d+)\.x$`)
	rxCircun  = regexp.MustCompile(`^\^v?(\d+)\.(\d+)\.(\d+)$`)
	rxCondSem = regexp.MustCompile(`^(<=|>=|<|>|=)?\s*v?(\d+(?:\.\d+){0,2})$`)
)

// FaixaNode traduz o par semver do security-wg ("20.x || 22.x", "^20.19.2 || ^22.15.1") para o
// dialeto do comparador (">=20.0.0,<20.19.2|>=22.0.0,<22.15.1"). Linha vulnerável sem correção
// (fim de vida) fica vulnerável na linha inteira. Termo que não se entende é ignorado.
func FaixaNode(vulneravel, corrigido string) string {
	corr := map[string]string{}
	for _, t := range strings.Split(corrigido, "||") {
		if m := rxCircun.FindStringSubmatch(strings.TrimSpace(t)); m != nil {
			corr[m[1]] = m[1] + "." + m[2] + "." + m[3]
		}
	}
	var alts []string
	for _, t := range strings.Split(vulneravel, "||") {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		if m := rxMajorX.FindStringSubmatch(t); m != nil {
			maj := m[1]
			if c, ok := corr[maj]; ok {
				alts = append(alts, ">="+maj+".0.0,<"+c)
			} else {
				alts = append(alts, ">="+maj+".0.0,<"+strconv.Itoa(numero(maj)+1)+".0.0")
			}
			continue
		}
		var conds []string
		ok := true
		for _, c := range strings.Fields(strings.ReplaceAll(t, ",", " ")) {
			if m := rxCondSem.FindStringSubmatch(c); m != nil {
				op := m[1]
				if op == "" {
					op = "="
				}
				conds = append(conds, op+m[2])
			} else {
				ok = false
			}
		}
		if ok && len(conds) > 0 {
			alts = append(alts, strings.Join(conds, ","))
		}
	}
	return strings.Join(alts, "|")
}

func contem(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// FiltrarEspelho mantém só os pacotes do alvo, na ordem do original.
func FiltrarEspelho(esp *Espelho, repositorio string, pacotes []string) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString(`{"advisories":{`)
	n := 0
	for _, p := range esp.Pacotes {
		dele := p == repositorio
		for _, padrao := range pacotes {
			if ok, _ := path.Match(padrao, p); ok {
				dele = true
			}
		}
		if !dele {
			continue
		}
		if n > 0 {
			buf.WriteByte(',')
		}
		k, _ := json.Marshal(p)
		v, err := json.Marshal(esp.Por[p])
		if err != nil {
			return nil, err
		}
		buf.Write(k)
		buf.WriteByte(':')
		buf.Write(v)
		n++
	}
	buf.WriteString(`}}`)
	return buf.Bytes(), nil
}

// UltimoEspelho acha o espelho mais recente gravado numa pasta (nomes AAAA-MM-DD.json).
func UltimoEspelho(dir string) (string, error) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	var nomes []string
	for _, e := range ents {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			nomes = append(nomes, e.Name())
		}
	}
	if len(nomes) == 0 {
		return "", os.ErrNotExist
	}
	sort.Strings(nomes)
	return filepath.Join(dir, nomes[len(nomes)-1]), nil
}
