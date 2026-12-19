package comprovacao

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"batedor/internal/corpus"
	"batedor/internal/fonte"
	"batedor/internal/mapa"
	"batedor/internal/nucleo"
)

// Portão 1 — ineditismo ao vivo: "isto já é conhecido?". A cascata é a do antigo (git →
// changelog → GHSA → issues/PRs → NVD) e só duas fontes decidem: commit de correção depois da tag
// no arquivo acusado e advisory/CVE que descreve o ponto. Changelog e issues dão indício. E
// checagem que não rodou é `indisponivel`, nunca `nao_achou`.

// Git: o que o portão lê do espelho do alvo (só leitura).
type Git interface {
	CommitDe(ctx context.Context, ref string) (string, error)
	CommitsAposNoArquivo(ctx context.Context, tag, arquivo string) ([]fonte.CommitDatado, []string, error)
	Mostrar(ctx context.Context, ref, caminho string) (string, error)
	HeadRemoto(ctx context.Context) string
	ContarApos(ctx context.Context, tag string) string
}

// Web: GET de JSON. Erro = a checagem fica indisponível.
type Web interface {
	JSON(ctx context.Context, url string, v any) error
}

// Agente: cliente genérico de propósito (nunca identifica o dono nem a máquina).
const Agente = "batedor"

// ClienteWeb: GET com cache por URL (o erro também fica em cache: repetir uma consulta barrada
// por limite de taxa só piora o bloqueio) e intervalo mínimo por host, mais lento que o limite
// sem autenticação (busca do GitHub 10/min, REST 60/h, NVD 5 a cada 30 s).
type ClienteWeb struct {
	HTTP      *http.Client
	Intervalo map[string]time.Duration

	mu     sync.Mutex
	cache  map[string]respostaWeb
	ultima map[string]time.Time
	travas map[string]*sync.Mutex
}

type respostaWeb struct {
	corpo []byte
	err   error
}

// NovoClienteWeb com os intervalos do antigo.
func NovoClienteWeb() *ClienteWeb {
	return &ClienteWeb{HTTP: &http.Client{Timeout: 20 * time.Second},
		Intervalo: map[string]time.Duration{"api.github.com": 7 * time.Second, "services.nvd.nist.gov": 6500 * time.Millisecond}}
}

func (c *ClienteWeb) trava(host string) *sync.Mutex {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.travas == nil {
		c.travas = map[string]*sync.Mutex{}
	}
	if c.travas[host] == nil {
		c.travas[host] = &sync.Mutex{}
	}
	return c.travas[host]
}

func (c *ClienteWeb) JSON(ctx context.Context, u string, v any) error {
	pu, err := url.Parse(u)
	if err != nil || pu.Scheme != "https" {
		return fmt.Errorf("URL recusada")
	}
	c.mu.Lock()
	if c.cache == nil {
		c.cache, c.ultima = map[string]respostaWeb{}, map[string]time.Time{}
	}
	r, ok := c.cache[u]
	c.mu.Unlock()
	if !ok {
		t := c.trava(pu.Host)
		t.Lock()
		c.mu.Lock()
		r, ok = c.cache[u]
		espera := c.Intervalo[pu.Host] - time.Since(c.ultima[pu.Host])
		c.mu.Unlock()
		if !ok {
			if espera > 0 {
				select {
				case <-ctx.Done():
					t.Unlock()
					return ctx.Err()
				case <-time.After(espera):
				}
			}
			r = c.buscar(ctx, u)
			c.mu.Lock()
			c.ultima[pu.Host] = time.Now()
			c.cache[u] = r
			c.mu.Unlock()
		}
		t.Unlock()
	}
	if r.err != nil {
		return r.err
	}
	if err := json.Unmarshal(r.corpo, v); err != nil {
		return fmt.Errorf("resposta em formato inesperado")
	}
	return nil
}

func (c *ClienteWeb) buscar(ctx context.Context, u string) respostaWeb {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return respostaWeb{err: err}
	}
	req.Header.Set("User-Agent", Agente)
	req.Header.Set("Accept", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return respostaWeb{err: fmt.Errorf("%s", nucleo.Corte(err.Error(), 120))}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return respostaWeb{err: fmt.Errorf("HTTP %d", resp.StatusCode)}
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return respostaWeb{err: err}
	}
	return respostaWeb{corpo: b}
}

// rxCorrecao: palavra no assunto que sugere correção (lista ampla de propósito: falso positivo
// custa uma leitura humana; falso negativo chama de inédito o que já foi corrigido em silêncio).
// Fronteira de palavra explícita porque \b do RE2 é só ASCII ("correção").
// Divergência deliberada do antigo: lá o `\b` final também valia para os RADICAIS (validat,
// sanitiz, escap, vulnerab, inject, unserializ, deserializ), que por isso nunca casavam
// ("validate", "sanitize"...). Aqui radical casa como prefixo; palavra inteira continua inteira.
var rxCorrecao = regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}_])(?:` +
	`(?:fix|fixes|fixed|security|exploit|bypass|traversal|overflow|xss|sqli|csrf|ssrf|rce|hardening|` +
	`corrige|correcao|correção|seguranca|segurança)(?:$|[^\p{L}\p{N}_])|` +
	`(?:vulnerab|sanitiz|escap|validat|inject|unserializ|deserializ))`)

// Termos que identificam o PONTO acusado para busca em texto livre: classe, método e nome do
// arquivo — nunca pedaço de namespace nem palavra genérica (medido no antigo: "Http OR Server"
// casou com um PR sem relação). Lista vazia é legítima: a checagem fica indisponível.
func termos(ac nucleo.Acusada, genericas map[string]bool, extensoes []string) []string {
	bruto := strings.Split(strings.ReplaceAll(ac.Funcao, "\\", "::"), "::")
	if len(bruto) > 2 {
		bruto = bruto[len(bruto)-2:]
	}
	var esp []string
	for _, p := range bruto {
		if p = strings.TrimSpace(p); p != "" {
			esp = append(esp, p)
		}
	}
	if ac.Arquivo != "" {
		b := path.Base(ac.Arquivo)
		for _, e := range extensoes {
			b = strings.TrimSuffix(b, e)
		}
		esp = append(esp, b)
	}
	var out []string
	for _, p := range esp {
		if utf8.RuneCountInString(p) > 4 && !genericas[strings.ToLower(p)] && !contem(out, p) {
			out = append(out, p)
		}
	}
	if len(out) > 3 {
		out = out[:3]
	}
	return out
}

func contem(l []string, v string) bool {
	for _, x := range l {
		if x == v {
			return true
		}
	}
	return false
}

func contemAlgum(texto string, ts []string) bool {
	t := strings.ToLower(texto)
	for _, x := range ts {
		if strings.Contains(t, strings.ToLower(x)) {
			return true
		}
	}
	return false
}

func indisponivel(nome, fonte, porque string, viva bool) nucleo.Checagem {
	return nucleo.Checagem{Nome: nome, Fonte: fonte, Viva: viva, Estado: nucleo.ChecagemIndisponivel, PorQue: porque}
}

// porGit: commit posterior à tag, no arquivo acusado, com assunto de correção.
// Os suspeitos que citam o ponto acusado (termos: classe, método) vêm primeiro: são os que um
// humano deve ler antes; os outros só casaram a palavra de correção.
func porGit(ctx context.Context, g Git, tag, arquivo string, ts []string) nucleo.Checagem {
	const f = "histórico do git"
	if g == nil {
		return indisponivel("git", f, "sem o espelho do alvo", false)
	}
	commit, err := g.CommitDe(ctx, tag)
	if err != nil || commit == "" {
		return indisponivel("git", f, "a tag "+tag+" não resolve no espelho", false)
	}
	cs, ramos, err := g.CommitsAposNoArquivo(ctx, tag, arquivo)
	if err != nil {
		return indisponivel("git", f, "git log falhou: "+nucleo.Corte(err.Error(), 160), false)
	}
	det := map[string]any{"commit_da_tag": corte12(commit), "ramos": ramos}
	if len(cs) == 0 {
		return nucleo.Checagem{Nome: "git", Fonte: f, Estado: nucleo.ChecagemNaoAchou, Detalhe: det,
			PorQue: fmt.Sprintf("nenhum commit depois de %s toca %s", corte12(commit), arquivo)}
	}
	var post, susp, outros []map[string]string
	for _, c := range cs {
		x := map[string]string{"commit": corte12(c.Sha), "data": c.Data, "assunto": nucleo.Corte(c.Assunto, 160)}
		post = append(post, x)
		switch {
		case !rxCorrecao.MatchString(c.Assunto):
		case contemAlgum(c.Assunto, ts):
			x["cita_o_ponto"] = "sim"
			susp = append(susp, x)
		default:
			outros = append(outros, x)
		}
	}
	susp = append(susp, outros...)
	if len(susp) == 0 {
		det["commits_posteriores"] = primeiros(post, 10)
		return nucleo.Checagem{Nome: "git", Fonte: f, Estado: nucleo.ChecagemNaoAchou, Detalhe: det,
			PorQue: fmt.Sprintf("%d commit(s) depois tocam o arquivo, nenhum com assunto de correção", len(post))}
	}
	det["commits_suspeitos"] = primeiros(susp, 10)
	return nucleo.Checagem{Nome: "git", Fonte: f, Estado: nucleo.ChecagemAchou, Detalhe: det,
		PorQue:   fmt.Sprintf("%d commit(s) com assunto de correção depois de %s em %s: %s", len(susp), corte12(commit), arquivo, susp[0]["assunto"]),
		Ressalva: "assunto de commit é indício, não prova: o commit pode tratar de outra coisa no mesmo arquivo. Confirmar lendo o diff antes de reportar."}
}

func primeiros(l []map[string]string, n int) []map[string]string {
	if len(l) > n {
		return l[:n]
	}
	return l
}

func corte12(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

// porChangelog: nota de release (no HEAD do espelho) que menciona o ponto num contexto de correção.
func porChangelog(ctx context.Context, g Git, arquivos, ts []string) nucleo.Checagem {
	const f = "CHANGELOG"
	if len(ts) == 0 {
		return indisponivel("changelog", f, "sem termo de busca (função e arquivo não deram palavra útil)", false)
	}
	if g == nil {
		return indisponivel("changelog", f, "sem o espelho do alvo", false)
	}
	for _, nome := range arquivos {
		texto, err := g.Mostrar(ctx, "HEAD", nome)
		if err != nil {
			continue
		}
		var achados []map[string]any
		for i, l := range strings.Split(texto, "\n") {
			if contemAlgum(l, ts) && rxCorrecao.MatchString(l) {
				achados = append(achados, map[string]any{"arquivo": nome, "linha": i + 1, "texto": nucleo.Corte(strings.TrimSpace(l), 200)})
			}
		}
		if len(achados) > 0 {
			if len(achados) > 5 {
				achados = achados[:5]
			}
			return nucleo.Checagem{Nome: "changelog", Fonte: f, Estado: nucleo.ChecagemIndicio,
				PorQue:   fmt.Sprintf("%s menciona o ponto num contexto de correção: %s", nome, achados[0]["texto"]),
				Ressalva: "menção em CHANGELOG não prova que é o MESMO defeito nem em que versão entrou. Indício para o humano ler, não veredito.",
				Detalhe:  map[string]any{"linhas": achados, "termos": ts}}
		}
		return nucleo.Checagem{Nome: "changelog", Fonte: f, Estado: nucleo.ChecagemNaoAchou, Detalhe: map[string]any{"termos": ts},
			PorQue: fmt.Sprintf("%s existe e não menciona %v em contexto de correção", nome, ts)}
	}
	return indisponivel("changelog", f, "o repositório não tem "+strings.Join(arquivos, "/"), false)
}

type advisoryGHSA struct {
	GHSA          string  `json:"ghsa_id"`
	CVE           *string `json:"cve_id"`
	Resumo        string  `json:"summary"`
	Descricao     string  `json:"description"`
	Link          string  `json:"html_url"`
	RetiradoEm    *string `json:"withdrawn_at"`
	Vulnerabities []struct {
		Pacote struct {
			Nome string `json:"name"`
		} `json:"package"`
		Faixa string `json:"vulnerable_version_range"`
	} `json:"vulnerabilities"`
}

// porGHSA: GitHub Advisory Database ao vivo. Advisory que afeta a versão e menciona o ponto →
// achou; afeta e não menciona → indício (há falha conhecida viva nesta versão, mas é outra).
func porGHSA(ctx context.Context, w Web, ecossistema, pacote, versao string, ts []string) nucleo.Checagem {
	const f = "GHSA ao vivo"
	// Com a versão no `affects`, o GitHub já filtra: a resposta cabe numa página (sem a versão, um
	// pacote com mais de 100 advisories deixaria os mais antigos de fora). A faixa ainda é
	// conferida aqui, com o mesmo comparador do mapa.
	alvo := pacote
	if versao != "" {
		alvo += "@" + versao
	}
	u := "https://api.github.com/advisories?ecosystem=" + url.QueryEscape(strings.ToLower(ecossistema)) +
		"&per_page=100&affects=" + url.QueryEscape(alvo)
	var dado []advisoryGHSA
	if err := w.JSON(ctx, u, &dado); err != nil {
		return indisponivel("ghsa", f, "consulta não completou ("+err.Error()+")", true)
	}
	return avaliarAdvisories(f, alvo, pacote, versao, dado, ts)
}

// porGHSAPacotes: um monorepo publica vários pacotes (react, react-dom, react-server-dom-webpack…)
// e o advisory sai no pacote afetado. Consulta cada um; vence achou, depois indício, depois não
// achou. Indisponível só se nenhuma consulta completou.
func porGHSAPacotes(ctx context.Context, w Web, ecossistema string, pacotes []string, versao string, ts []string) nucleo.Checagem {
	if len(pacotes) == 1 {
		return porGHSA(ctx, w, ecossistema, pacotes[0], versao, ts)
	}
	peso := map[string]int{nucleo.ChecagemAchou: 3, nucleo.ChecagemIndicio: 2, nucleo.ChecagemNaoAchou: 1}
	var melhor nucleo.Checagem
	var falhas, consultados []string
	for i, p := range pacotes {
		ch := porGHSA(ctx, w, ecossistema, p, versao, ts)
		if ch.Estado == nucleo.ChecagemIndisponivel {
			falhas = append(falhas, p+": "+ch.PorQue)
		} else {
			consultados = append(consultados, p)
		}
		if i == 0 || peso[ch.Estado] > peso[melhor.Estado] {
			melhor = ch
		}
		if ch.Estado == nucleo.ChecagemAchou {
			break
		}
	}
	if melhor.Estado == nucleo.ChecagemNaoAchou && len(consultados) > 0 {
		melhor.PorQue = fmt.Sprintf("nenhum advisory de %s cobre %s", strings.Join(consultados, ", "), versao)
	}
	if len(falhas) > 0 && melhor.Estado != nucleo.ChecagemIndisponivel && melhor.Estado != nucleo.ChecagemAchou {
		melhor.Ressalva = strings.TrimSpace(melhor.Ressalva + " consulta incompleta: " + strings.Join(falhas, "; "))
	}
	return melhor
}

// porGHSARepo: advisories publicados no próprio repositório (ex.: php/php-src), que não entram no
// banco global sob um ecossistema. O nome de pacote ali é irregular: vale qualquer um.
func porGHSARepo(ctx context.Context, w Web, repo, versao string, ts []string) nucleo.Checagem {
	const f = "GHSA do repositório ao vivo"
	if repo == "" {
		return indisponivel("ghsa", f, "o manifesto não diz o repositório dos advisories", true)
	}
	u := "https://api.github.com/repos/" + repo + "/security-advisories?state=published&per_page=100"
	var dado []advisoryGHSA
	if err := w.JSON(ctx, u, &dado); err != nil {
		return indisponivel("ghsa", f, "consulta não completou ("+err.Error()+")", true)
	}
	ch := avaliarAdvisories(f, repo+"@"+versao, "", versao, dado, ts)
	if len(dado) >= 100 && ch.Estado != nucleo.ChecagemAchou {
		ch.Ressalva = strings.TrimSpace("a lista do repositório veio com a página cheia (100): advisories mais antigos ficaram de fora. " + ch.Ressalva)
	}
	return ch
}

// URLIndiceNode: o índice de vulnerabilidades do núcleo do Node.js (security-wg).
const URLIndiceNode = "https://raw.githubusercontent.com/nodejs/security-wg/main/vuln/core/index.json"

// porIndiceNode: o índice do security-wg, ao vivo. Mesma régua do GHSA: afeta a versão e descreve
// o ponto → achou; afeta e não descreve → indício.
func porIndiceNode(ctx context.Context, w Web, versao string, ts []string) nucleo.Checagem {
	const f = "Node.js security-wg ao vivo"
	var idx map[string]struct {
		CVE        []string `json:"cve"`
		Vulneravel string   `json:"vulnerable"`
		Corrigido  string   `json:"patched"`
		Descricao  string   `json:"description"`
		Visao      string   `json:"overview"`
		Ref        string   `json:"ref"`
	}
	if err := w.JSON(ctx, URLIndiceNode, &idx); err != nil {
		return indisponivel("ghsa", f, "consulta não completou ("+err.Error()+")", true)
	}
	ids := make([]string, 0, len(idx))
	for id := range idx {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var dado []advisoryGHSA
	for _, id := range ids {
		v := idx[id]
		a := advisoryGHSA{GHSA: "nodejs-core-" + id, Resumo: v.Descricao, Descricao: v.Visao, Link: v.Ref}
		if a.Resumo == "" {
			a.Resumo = v.Visao
		}
		if len(v.CVE) > 0 {
			c := v.CVE[0]
			a.CVE = &c
		}
		a.Vulnerabities = append(a.Vulnerabities, struct {
			Pacote struct {
				Nome string `json:"name"`
			} `json:"package"`
			Faixa string `json:"vulnerable_version_range"`
		}{Faixa: corpus.FaixaNode(v.Vulneravel, v.Corrigido)})
		dado = append(dado, a)
	}
	return avaliarAdvisories(f, "node@"+versao, "", versao, dado, ts)
}

// avaliarAdvisories aplica a régua comum: `pacote` vazio aceita faixa de qualquer pacote.
func avaliarAdvisories(f, alvo, pacote, versao string, dado []advisoryGHSA, ts []string) nucleo.Checagem {
	cheia := ""
	if len(dado) >= 100 {
		cheia = "a resposta veio com a página cheia (100): pode haver advisory além dela. "
	}
	var afetam, nomeiam []map[string]any
	for _, a := range dado {
		if a.RetiradoEm != nil && *a.RetiradoEm != "" {
			continue
		}
		var faixas []string
		for _, v := range a.Vulnerabities {
			if (pacote == "" || strings.EqualFold(v.Pacote.Nome, pacote)) && v.Faixa != "" {
				faixas = append(faixas, v.Faixa)
			}
		}
		afeta := false
		for _, fx := range faixas {
			if versao != "" && mapa.Afetada(versao, fx) {
				afeta = true
			}
		}
		if !afeta {
			continue
		}
		id := a.GHSA
		if a.CVE != nil && *a.CVE != "" {
			id = *a.CVE
		}
		x := map[string]any{"ghsa": a.GHSA, "cve": a.CVE, "resumo": nucleo.Corte(a.Resumo, 160), "link": a.Link,
			"faixas": faixas, "identificador": id, "retirado_em": a.RetiradoEm}
		afetam = append(afetam, x)
		if len(ts) > 0 && contemAlgum(a.Resumo+" "+a.Descricao, ts) {
			nomeiam = append(nomeiam, x)
		}
	}
	if len(afetam) == 0 {
		return nucleo.Checagem{Nome: "ghsa", Fonte: f, Viva: true, Estado: nucleo.ChecagemNaoAchou, Ressalva: strings.TrimSpace(cheia),
			PorQue: fmt.Sprintf("%d advisory(s) devolvidos para %s, nenhum cobre %s", len(dado), alvo, versao)}
	}
	if len(nomeiam) > 0 {
		return nucleo.Checagem{Nome: "ghsa", Fonte: f, Viva: true, Estado: nucleo.ChecagemAchou, Detalhe: map[string]any{"advisories": nomeiam},
			PorQue: fmt.Sprintf("advisory vivo nesta versão descreve o ponto: %v — %v", nomeiam[0]["identificador"], nomeiam[0]["resumo"])}
	}
	return nucleo.Checagem{Nome: "ghsa", Fonte: f, Viva: true, Estado: nucleo.ChecagemIndicio, Detalhe: map[string]any{"advisories": afetam},
		PorQue:   fmt.Sprintf("%d advisory(s) afetam %s sem mencionar o ponto acusado: %v — %v", len(afetam), versao, afetam[0]["identificador"], afetam[0]["resumo"]),
		Ressalva: cheia + "a versão analisada TEM falha conhecida em aberto, mas é outra. Vale dizer ao humano; não arquiva o candidato."}
}

// porGitHub: issues e PRs por termo do ponto acusado. Casamento por título é indício, nunca prova.
func porGitHub(ctx context.Context, w Web, repo string, ts []string) nucleo.Checagem {
	const f = "GitHub issues/PRs"
	if len(ts) == 0 {
		return indisponivel("github", f, "sem termo de busca", true)
	}
	if repo == "" {
		return indisponivel("github", f, "o alvo não está no GitHub", true)
	}
	q := "repo:" + repo + " " + strings.Join(ts, " OR ")
	u := "https://api.github.com/search/issues?per_page=10&q=" + url.QueryEscape(q)
	var dado struct {
		Itens []struct {
			Numero int    `json:"number"`
			Titulo string `json:"title"`
			Estado string `json:"state"`
			Link   string `json:"html_url"`
			PR     any    `json:"pull_request"`
		} `json:"items"`
	}
	if err := w.JSON(ctx, u, &dado); err != nil {
		return indisponivel("github", f, "consulta não completou ("+err.Error()+")", true)
	}
	if len(dado.Itens) == 0 {
		return nucleo.Checagem{Nome: "github", Fonte: f, Viva: true, Estado: nucleo.ChecagemNaoAchou, Detalhe: map[string]any{"consulta": q},
			PorQue: fmt.Sprintf("nenhuma issue/PR casa com %v", ts)}
	}
	var lista, relevantes []map[string]any
	for i, it := range dado.Itens {
		if i >= 10 {
			break
		}
		x := map[string]any{"numero": it.Numero, "titulo": nucleo.Corte(it.Titulo, 160), "estado": it.Estado, "link": it.Link, "e_pr": it.PR != nil}
		lista = append(lista, x)
		if rxCorrecao.MatchString(it.Titulo) {
			relevantes = append(relevantes, x)
		}
	}
	if len(relevantes) == 0 {
		return nucleo.Checagem{Nome: "github", Fonte: f, Viva: true, Estado: nucleo.ChecagemNaoAchou, Detalhe: map[string]any{"consulta": q, "itens": lista},
			PorQue: fmt.Sprintf("%d issue(s)/PR(s) mencionam o lugar, nenhuma com título de correção", len(lista))}
	}
	return nucleo.Checagem{Nome: "github", Fonte: f, Viva: true, Estado: nucleo.ChecagemIndicio, Detalhe: map[string]any{"consulta": q, "itens": relevantes},
		PorQue:   fmt.Sprintf("issue/PR pode tratar do ponto: #%v %v", relevantes[0]["numero"], relevantes[0]["titulo"]),
		Ressalva: "casamento por TÍTULO: pode ser outro assunto no mesmo arquivo. O humano lê a thread; o portão não decide por aqui."}
}

// porNVD: busca por palavra no NVD; CVE cuja descrição menciona o ponto → achou. 503 do NVD
// (frequente sem chave) é indisponível, não "não existe CVE".
func porNVD(ctx context.Context, w Web, termo string, ts []string) nucleo.Checagem {
	const f = "NVD (CVE por produto)"
	u := "https://services.nvd.nist.gov/rest/json/cves/2.0?resultsPerPage=20&keywordSearch=" + url.QueryEscape(termo)
	var dado struct {
		Vulns []struct {
			CVE struct {
				ID   string `json:"id"`
				Desc []struct {
					Valor string `json:"value"`
				} `json:"descriptions"`
			} `json:"cve"`
		} `json:"vulnerabilities"`
	}
	if err := w.JSON(ctx, u, &dado); err != nil {
		return indisponivel("cve", f, "consulta não completou ("+err.Error()+")", true)
	}
	if len(dado.Vulns) == 0 {
		return nucleo.Checagem{Nome: "cve", Fonte: f, Viva: true, Estado: nucleo.ChecagemNaoAchou, PorQue: fmt.Sprintf("nenhuma CVE com a palavra '%s'", termo)}
	}
	var casou []map[string]string
	var ids []string
	for _, v := range dado.Vulns {
		var d []string
		for _, x := range v.CVE.Desc {
			d = append(d, x.Valor)
		}
		desc := strings.Join(d, " ")
		if len(ids) < 10 {
			ids = append(ids, v.CVE.ID)
		}
		if len(ts) > 0 && contemAlgum(desc, ts) {
			casou = append(casou, map[string]string{"cve": v.CVE.ID, "descricao": nucleo.Corte(desc, 240)})
		}
	}
	if len(casou) == 0 {
		return nucleo.Checagem{Nome: "cve", Fonte: f, Viva: true, Estado: nucleo.ChecagemNaoAchou, Detalhe: map[string]any{"cves_do_produto": ids},
			PorQue: fmt.Sprintf("%d CVE(s) citam '%s', nenhuma menciona %v", len(dado.Vulns), termo, ts)}
	}
	if len(casou) > 5 {
		casou = casou[:5]
	}
	return nucleo.Checagem{Nome: "cve", Fonte: f, Viva: true, Estado: nucleo.ChecagemAchou, Detalhe: map[string]any{"cves": casou},
		PorQue:   "CVE existente descreve o ponto: " + casou[0]["cve"],
		Ressalva: "casamento por palavra na descrição. Ler a CVE antes de arquivar o candidato como conhecido."}
}

// Alcance: até onde a checagem de correção silenciosa enxerga (medido uma vez por rodada).
type Alcance struct {
	HeadDoEspelho      string `json:"head_do_espelho"`
	CommitDaTag        string `json:"commit_da_tag"`
	CommitsAposATag    string `json:"commits_apos_a_tag_no_espelho"`
	HeadDoUpstream     string `json:"head_do_upstream,omitempty"`
	Alcance            string `json:"alcance"`
	Ressalva           string `json:"ressalva,omitempty"`
	AtualizadoAgora    bool   `json:"espelho_atualizado_agora"`
	ErroDaAtualizacao  string `json:"erro_da_atualizacao,omitempty"`
	ConsultadoUpstream bool   `json:"consultado_upstream"`
}

// MedirAlcance compara o HEAD do espelho com o do upstream (ls-remote, sem baixar nada).
func MedirAlcance(ctx context.Context, g Git, tag string, comRede bool) *Alcance {
	if g == nil {
		return &Alcance{Alcance: "desconhecido", Ressalva: "sem o espelho do alvo: a correção silenciosa não foi procurada."}
	}
	head, _ := g.CommitDe(ctx, "HEAD")
	base, _ := g.CommitDe(ctx, tag)
	a := &Alcance{HeadDoEspelho: corte12(head), CommitDaTag: corte12(base), CommitsAposATag: g.ContarApos(ctx, tag)}
	up := ""
	if comRede {
		up = g.HeadRemoto(ctx)
		a.ConsultadoUpstream = true
	}
	a.HeadDoUpstream = corte12(up)
	switch {
	case up == "":
		a.Alcance = "desconhecido"
		a.Ressalva = "não consegui consultar o upstream: não sei se o espelho está em dia. `CONHECIDA por correção silenciosa` pode ter escapado."
	case strings.HasPrefix(up, corte12(head)) || strings.HasPrefix(head, corte12(up)):
		a.Alcance = "em dia"
	default:
		a.Alcance = "atrasado"
		a.Ressalva = fmt.Sprintf("o espelho está ATRASADO: o HEAD dele é %s e o do upstream é %s. A checagem de correção silenciosa enxergou só os %s commit(s) entre %s e o espelho — `inédito` aqui é 'inédito até onde o espelho alcança'.",
			corte12(head), corte12(up), a.CommitsAposATag, tag)
	}
	return a
}
