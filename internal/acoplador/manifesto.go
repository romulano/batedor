// Package acoplador é o contrato v1 entre o Batedor e as imagens de acoplador: o manifesto que a
// imagem declara, a validação dele, o registro no banco e o autoteste de conformidade.
//
// Regra de ouro (PLANO §3.5): o motor nunca decide pelo TIPO do acoplador. Todo comportamento
// vem dos campos do manifesto; o tipo só é conferido contra a lista habilitada na configuração.
package acoplador

import (
	"encoding/json"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"

	"batedor/internal/nucleo"
)

// Contrato é a versão do contrato que este Batedor entende.
const Contrato = 1

// Comandos que o contrato v1 conhece. `manifesto` e `autoteste` são obrigatórios.
var ComandosConhecidos = []string{"manifesto", "indexar", "alcance", "preparar-lab", "executar", "servidor", "autoteste"}

// PoliticasDeVersao conhecidas (uma terceira, p.ex. "releases do pacote", entra aqui — D11).
var PoliticasDeVersao = []string{"majors_com_suporte", "ultima_estavel"}

// TiposPadrao habilitados quando a configuração não diz nada.
var TiposPadrao = []string{"linguagem", "framework"}

type Manifesto struct {
	Contrato    int                       `json:"batedor_acoplador"`
	Nome        string                    `json:"nome"`
	Versao      string                    `json:"versao"`
	Tipo        string                    `json:"tipo"`
	Titulo      string                    `json:"titulo"`
	Linguagem   string                    `json:"linguagem"`
	Depende     []string                  `json:"depende"`
	Comandos    []string                  `json:"comandos"`
	Pendente    string                    `json:"pendente,omitempty"`
	Repositorio Repositorio               `json:"repositorio"`
	Ecossistema Ecossistema               `json:"ecossistema"`
	Versoes     Versoes                   `json:"versoes"`
	Fonte       Fonte                     `json:"fonte"`
	Particao    Particao                  `json:"particao"`
	Indice      Indice                    `json:"indice"`
	Alcance     Alcance                   `json:"alcance"`
	Mapa        Mapa                      `json:"mapa"`
	Grafo       Grafo                     `json:"grafo"`
	Corpus      Corpus                    `json:"corpus"`
	Integridade *nucleo.RegrasIntegridade `json:"integridade,omitempty"`
	Severidade  Severidade                `json:"severidade"`
	Sentinela   Sentinela                 `json:"sentinela"`
	Ineditismo  Ineditismo                `json:"ineditismo"`
	Lab         *Lab                      `json:"lab,omitempty"`
	Prompts     map[string]string         `json:"prompts,omitempty"`
}

type Repositorio struct {
	Nome    string   `json:"nome"`
	URL     string   `json:"url"`
	Pacotes []string `json:"pacotes"`
}

// Ecossistema: de onde vêm os advisories (corpus da etapa 0 e portão 1). `ghsa` é o ecossistema
// do GitHub Advisory Database (COMPOSER, NPM...) nos tipos de registro de pacotes, e o
// repositório dono/projeto em ghsa_repo.
type Ecossistema struct {
	Tipo string `json:"tipo"`
	GHSA string `json:"ghsa"`
}

// TiposEcossistema com fonte de advisories (internal/corpus/espelho.go).
var TiposEcossistema = []string{"packagist", "npm", "ghsa_repo", "nodejs_core"}

type LinhaSuporte struct {
	Versao       string `json:"versao"`
	PHP          string `json:"php,omitempty"`     // runtime exigido (nome do antigo, do Laravel)
	Runtime      string `json:"runtime,omitempty"` // runtime exigido, para qualquer linguagem
	SegurancaAte string `json:"seguranca_ate"`
}

// RuntimeExigido: `runtime`, ou `php` nos manifestos que vieram do antigo.
func (l LinhaSuporte) RuntimeExigido() string {
	if l.Runtime != "" {
		return l.Runtime
	}
	return l.PHP
}

type Suporte struct {
	Fonte           string         `json:"fonte"`
	CapturadoEm     string         `json:"capturado_em"`
	EnvelheceEmDias int            `json:"envelhece_em_dias"`
	Tabela          []LinhaSuporte `json:"tabela"`
}

type Versoes struct {
	Politica string   `json:"politica"`
	Tag      string   `json:"tag"`
	Suporte  *Suporte `json:"suporte,omitempty"`
}

type Fonte struct {
	Caminhos  []string `json:"caminhos"`
	Extensoes []string `json:"extensoes"`
}

type Particao struct {
	Raiz string `json:"raiz"`
	// Avulsas: pastas FORA da raiz que viram uma parte cada, com o nome do último segmento
	// (php-src: raiz "ext", uma parte por extensão, mais Zend, main e sapi/cli).
	Avulsas             []string `json:"avulsas,omitempty"`
	Extensoes           []string `json:"extensoes"`
	EntradasPublicas    string   `json:"entradas_publicas,omitempty"`
	MaxEntradasPublicas int      `json:"max_entradas_publicas,omitempty"`
}

type Indice struct {
	Ignorar       []string `json:"ignorar"`
	MaxBytes      int      `json:"max_bytes"`
	SinksDeFuncao []string `json:"sinks_de_funcao"`
}

type FonteAlcance struct {
	Arquivo string   `json:"arquivo,omitempty"`
	Metodo  string   `json:"metodo,omitempty"`
	Lista   []string `json:"lista,omitempty"`
	// Pasta: todo arquivo da fonte sob esta pasta recebe o nível (quem lê é o acoplador).
	Pasta string `json:"pasta,omitempty"`
	Nivel string `json:"nivel"`
}

type Alcance struct {
	Referencia      string            `json:"referencia"`
	ArquivoDaClasse string            `json:"arquivo_da_classe"`
	FimDoMetodo     string            `json:"fim_do_metodo,omitempty"`
	CorteSemFim     int               `json:"corte_sem_fim,omitempty"`
	Herda           bool              `json:"herda"`
	Fontes          []FonteAlcance    `json:"fontes"`
	Niveis          map[string]string `json:"niveis,omitempty"`
}

type PesosNota struct {
	DadoExterno     float64 `json:"dado_externo"`
	Sensivel        float64 `json:"sensivel"`
	HistoricoMax    int     `json:"historico_max"`
	SoContrato      float64 `json:"so_contrato"`
	NaoClassificado float64 `json:"nao_classificado"`
}

type Sink struct {
	Impacto string `json:"impacto"`
	Regex   string `json:"regex"`
}

type Classificador struct {
	Alvo              string `json:"alvo"`
	LoteMaxArquivos   int    `json:"lote_max_arquivos"`
	LoteMaxCaracteres int    `json:"lote_max_caracteres"`
}

type Mapa struct {
	PesosAlcance       map[string]float64 `json:"pesos_alcance"`
	Nota               PesosNota          `json:"nota"`
	SinaisExternos     []string           `json:"sinais_externos"`
	Sinais             map[string]string  `json:"sinais"`
	Sinks              []Sink             `json:"sinks"`
	Entradas           []string           `json:"entradas"`
	EntradasExternas   []string           `json:"entradas_externas"`
	Impactos           []string           `json:"impactos"`
	PesoImpacto        map[string]float64 `json:"peso_impacto"`
	Sensivel           string             `json:"sensivel"`
	SeparadorNamespace string             `json:"separador_namespace"`
	OrcamentoCodigo    int                `json:"orcamento_codigo"`
	Foco               map[string]string  `json:"foco"`
	Classificador      Classificador      `json:"classificador"`
}

type Grafo struct {
	AlcanceDeEntrada   []string          `json:"alcance_de_entrada"`
	SinalDeEntrada     string            `json:"sinal_de_entrada"`
	MetodoDeEntrada    string            `json:"metodo_de_entrada"`
	Utilitarios        []string          `json:"utilitarios"`
	Genericos          []string          `json:"genericos"`
	SinkImpacto        map[string]string `json:"sink_impacto"`
	SinkImpactoPadrao  string            `json:"sink_impacto_padrao"`
	AutoReferencia     map[string]string `json:"auto_referencia"`
	Este               string            `json:"este"`
	MaxAmbiguo         int               `json:"max_ambiguo"`
	Profundidade       int               `json:"profundidade"`
	MaxEntradas        int               `json:"max_entradas"`
	MaxPorEntrada      int               `json:"max_por_entrada"`
	MaxCadeias         int               `json:"max_cadeias"`
	ComponentesMinimos int               `json:"componentes_minimos"`
	TetoCorpo          int               `json:"teto_corpo"`
	TetoCorpoElo       int               `json:"teto_corpo_elo"`
}

type ClasseCorpus struct {
	Nome  string `json:"nome"`
	Regex string `json:"regex"`
}

type ExtraRetro struct {
	CVE             string `json:"cve"`
	Titulo          string `json:"titulo"`
	Arquivo         string `json:"arquivo"`
	VersoesAfetadas string `json:"versoes_afetadas"`
	Fonte           string `json:"fonte"`
}

type Corpus struct {
	// PrefixoTag: o que vem antes da versão na tag do repositório ("v" em v13.37.0; "php-" em
	// php-8.4.1). Ausente = "v".
	PrefixoTag           *string        `json:"prefixo_tag,omitempty"`
	PacoteComponente     string         `json:"pacote_componente"`
	ComponentesPorTitulo []string       `json:"componentes_por_titulo"`
	CaminhoComponente    string         `json:"caminho_componente"`
	PrefixoFonte         string         `json:"prefixo_fonte"`
	PrefixoTestes        string         `json:"prefixo_testes"`
	IgnorarCommits       []string       `json:"ignorar_commits"`
	PalavrasIgnoradas    []string       `json:"palavras_ignoradas"`
	Classes              []ClasseCorpus `json:"classes"`
	ExtrasRetro          []ExtraRetro   `json:"extras_retro"`
}

// Lab: o que o Batedor precisa saber para montar o lab do acoplador (F4). O catálogo de SERVIÇOS
// é do Batedor (genérico); o acoplador só diz quais deles fazem sentido para o alvo.
type Lab struct {
	Runtime      string   `json:"runtime"`
	LinguagemPoC string   `json:"linguagem_poc"` // também o campo do JSON do comprovador com o código
	ExtensaoPoC  string   `json:"extensao_poc"`
	InicioPoC    string   `json:"inicio_poc,omitempty"` // como o arquivo do PoC começa (ex.: "<?php"): recupera código fora do JSON
	FalhasPoC    []string `json:"falhas_poc,omitempty"` // prefixos de linha que explicam por que o PoC não mediu
	// SinaisDeQueda: textos que, na saída de um PoC TRIVIAL, provam que o próprio runtime caiu
	// (ex.: "AddressSanitizer", "Segmentation fault"). Só a prova de estabilidade os usa.
	SinaisDeQueda   []string          `json:"sinais_de_queda,omitempty"`
	CodigosRodou    []int             `json:"codigos_rodou"`
	TempoPreparoS   int               `json:"tempo_preparo_s"`
	TempoPoCS       int               `json:"tempo_poc_s"`
	Conferir        *ConferirLab      `json:"conferir,omitempty"`
	PortaHTTP       int               `json:"porta_http"`
	MaxWorkers      int               `json:"max_workers"`
	MaxServicos     int               `json:"max_servicos"`
	MaxExtensoes    int               `json:"max_extensoes"`
	Servicos        []string          `json:"servicos"`
	Extensoes       map[string]string `json:"extensoes"`
	Pacotes         *PacotesLab       `json:"pacotes,omitempty"`
	IntocaveisTexto string            `json:"intocaveis_texto"`
	Controles       map[string]string `json:"controles"`
	// ControleSobMedida: o PEDIDO (no formato que o comprovador usa) do controle do lab sob medida.
	ControleSobMedida map[string]any `json:"controle_sob_medida,omitempty"`
}

type ConferirLab struct {
	Classe    string `json:"classe"`
	Constante string `json:"constante"`
}

type PacotesLab struct {
	Gerenciador string `json:"gerenciador"`
	Max         int    `json:"max"`
	Nome        string `json:"nome"`
	Versao      string `json:"versao"`
	Intocaveis  string `json:"intocaveis"`
}

// ControlesObrigatorios: sem eles o autoteste não prova o lab.
var ControlesObrigatorios = []string{"positivo", "negativo", "harness"}

type Severidade struct {
	PartesRebaixadas []string `json:"partes_rebaixadas"`
}

type Sentinela struct {
	Tags      map[string]string `json:"tags"`
	TagVersao string            `json:"tag_versao"`
	// VersaoLinguagem: de onde sai a tag "linguagem-version" (ex.: composer.json → require.php).
	// Lido do fonte da tag; a menor versão x.y da restrição vira ">=x.y". Vazio = não informa.
	VersaoLinguagem *VersaoLinguagem `json:"versao_linguagem,omitempty"`
}

type VersaoLinguagem struct {
	Arquivo string   `json:"arquivo"`
	Chave   []string `json:"chave"` // caminho no JSON
}

// Ineditismo: o que o portão 1 da etapa 8 consulta. Tudo tem padrão; o acoplador só ajusta.
type Ineditismo struct {
	Pacote     string   `json:"pacote,omitempty"`      // pacote do ecossistema (GHSA affects); padrão: repositorio.pacotes[0]
	RepoGitHub string   `json:"repo_github,omitempty"` // dono/repo para issues/PRs; padrão: da repositorio.url
	TermoNVD   string   `json:"termo_nvd,omitempty"`   // palavra da busca no NVD; padrão: último segmento do pacote
	Changelogs []string `json:"changelogs,omitempty"`  // arquivos de nota de release, na ordem
	Genericas  []string `json:"genericas,omitempty"`   // palavras que não identificam o ponto acusado
}

var changelogsPadrao = []string{"CHANGELOG.md", "CHANGELOG", "CHANGES.md", "HISTORY.md", "UPGRADE.md"}

var genericasPadrao = []string{"get", "set", "handle", "parse", "process", "run", "call", "__construct", "http",
	"https", "server", "client", "driver", "core", "base", "util", "utils", "helper", "common", "src", "lib", "test",
	"tests", "index", "main", "app", "data", "value", "internal", "support", "contracts", "abstract", "interface",
	"trait", "component", "components"}

var (
	reNomePacote = regexp.MustCompile(`^[A-Za-z0-9@][A-Za-z0-9@._/-]{0,120}$`)
	reDonoRepo   = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
)

var reRepoGitHub = regexp.MustCompile(`^https://github\.com/([A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+?)(?:\.git)?/?$`)

// PacoteDoIneditismo, RepoGitHubDoIneditismo, TermoNVDDoIneditismo, ChangelogsDoIneditismo e
// GenericasDoIneditismo resolvem os padrões.
func (m *Manifesto) PacoteDoIneditismo() string {
	if m.Ineditismo.Pacote != "" {
		return m.Ineditismo.Pacote
	}
	for _, p := range m.Repositorio.Pacotes {
		if !strings.Contains(p, "*") {
			return p
		}
	}
	return m.Repositorio.Nome
}

// PacotesDoIneditismo: todos os pacotes sem curinga (no máximo 8), para o ecossistema que
// publica um monorepo em vários pacotes. Com `ineditismo.pacote`, só ele.
func (m *Manifesto) PacotesDoIneditismo() []string {
	if m.Ineditismo.Pacote != "" {
		return []string{m.Ineditismo.Pacote}
	}
	var out []string
	for _, p := range m.Repositorio.Pacotes {
		if !strings.Contains(p, "*") && len(out) < 8 {
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		out = []string{m.Repositorio.Nome}
	}
	return out
}

func (m *Manifesto) RepoGitHubDoIneditismo() string {
	if m.Ineditismo.RepoGitHub != "" {
		return m.Ineditismo.RepoGitHub
	}
	if mm := reRepoGitHub.FindStringSubmatch(m.Repositorio.URL); mm != nil {
		return mm[1]
	}
	return ""
}

func (m *Manifesto) TermoNVDDoIneditismo() string {
	if m.Ineditismo.TermoNVD != "" {
		return m.Ineditismo.TermoNVD
	}
	p := m.PacoteDoIneditismo()
	return p[strings.LastIndex(p, "/")+1:]
}

func (m *Manifesto) ChangelogsDoIneditismo() []string {
	if len(m.Ineditismo.Changelogs) > 0 {
		return m.Ineditismo.Changelogs
	}
	return changelogsPadrao
}

func (m *Manifesto) GenericasDoIneditismo() map[string]bool {
	out := map[string]bool{}
	for _, l := range [][]string{genericasPadrao, m.Ineditismo.Genericas} {
		for _, g := range l {
			out[strings.ToLower(g)] = true
		}
	}
	return out
}

// PrefixoDaTag devolve o prefixo das tags de versão (padrão "v").
func (c Corpus) PrefixoDaTag() string {
	if c.PrefixoTag == nil {
		return "v"
	}
	return *c.PrefixoTag
}

// Declara responde se o acoplador declarou o comando.
// ArquivoDaFonte diz se `rel` (relativo à tag) é fonte caçável: dentro de fonte.caminhos e fora
// de indice.ignorar (substring, conferida também com "/" na frente, para "/tests/" pegar uma pasta
// de topo). A partição usa isto para não contar dependências, testes e benchmarks.
func (m *Manifesto) ArquivoDaFonte(rel string) bool {
	dentro := len(m.Fonte.Caminhos) == 0
	for _, c := range m.Fonte.Caminhos {
		c = strings.TrimSuffix(c, "/")
		if c == "" || rel == c || strings.HasPrefix(rel, c+"/") {
			dentro = true
			break
		}
	}
	if !dentro {
		return false
	}
	for _, ig := range m.Indice.Ignorar {
		if ig != "" && strings.Contains("/"+rel, ig) {
			return false
		}
	}
	return true
}

func (m *Manifesto) Declara(comando string) bool {
	for _, c := range m.Comandos {
		if c == comando {
			return true
		}
	}
	return false
}

// LerManifesto decodifica sem aceitar lixo depois do objeto. Campos desconhecidos são aceitos
// (um contrato v1 mais novo pode trazer opcionais), mas o original fica guardado no banco.
func LerManifesto(b []byte) (*Manifesto, error) {
	var m Manifesto
	dec := json.NewDecoder(strings.NewReader(string(b)))
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("manifesto não é JSON válido: %w", err)
	}
	if dec.More() {
		return nil, fmt.Errorf("manifesto com conteúdo depois do objeto JSON")
	}
	return &m, nil
}

var (
	nomeValido   = regexp.MustCompile(`^[a-z][a-z0-9-]{1,40}$`)
	versaoValida = regexp.MustCompile(`^\d+\.\d+\.\d+([.-][0-9A-Za-z.-]+)?$`)
	repoValido   = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
)

func contem(lista []string, v string) bool {
	for _, x := range lista {
		if x == v {
			return true
		}
	}
	return false
}

// CaminhoRelativoSeguro: relativo, sem "..", sem barra inicial. Vazio é aceito (raiz do alvo).
func CaminhoRelativoSeguro(p string) bool {
	if p == "" {
		return true
	}
	if strings.HasPrefix(p, "/") || strings.Contains(p, "\\") || strings.ContainsRune(p, 0) {
		return false
	}
	for _, s := range strings.Split(p, "/") {
		if s == ".." || s == "." {
			return false
		}
	}
	return path.Clean(p) == strings.TrimSuffix(p, "/")
}

type validador struct{ erros []string }

func (v *validador) falha(f string, a ...any) { v.erros = append(v.erros, fmt.Sprintf(f, a...)) }

func (v *validador) regex(campo, padrao string, obrigatorio bool) {
	if padrao == "" {
		if obrigatorio {
			v.falha("%s é obrigatório", campo)
		}
		return
	}
	if _, err := regexp.Compile(padrao); err != nil {
		v.falha("%s não compila: %v", campo, err)
	}
}

// Validar confere o manifesto contra o contrato v1. `tipos` é a lista habilitada na configuração.
// Devolve todos os problemas de uma vez (o site mostra a lista inteira).
func Validar(m *Manifesto, tipos []string) error {
	if len(tipos) == 0 {
		tipos = TiposPadrao
	}
	v := &validador{}
	if m.Contrato != Contrato {
		v.falha("batedor_acoplador = %d; este Batedor entende só a versão %d do contrato", m.Contrato, Contrato)
	}
	if !nomeValido.MatchString(m.Nome) {
		v.falha("nome %q inválido (minúsculas, dígitos e hífen; 2 a 41)", m.Nome)
	}
	if !versaoValida.MatchString(m.Versao) {
		v.falha("versao %q não é semver", m.Versao)
	}
	if !contem(tipos, m.Tipo) {
		v.falha("tipo %q não está habilitado (habilitados: %s)", m.Tipo, strings.Join(tipos, ", "))
	}
	if strings.TrimSpace(m.Titulo) == "" {
		v.falha("titulo é obrigatório")
	}
	for _, d := range m.Depende {
		if !nomeValido.MatchString(d) || d == m.Nome {
			v.falha("dependência %q inválida", d)
		}
	}
	vistos := map[string]bool{}
	for _, c := range m.Comandos {
		if !contem(ComandosConhecidos, c) {
			v.falha("comando %q não existe no contrato v1", c)
		}
		if vistos[c] {
			v.falha("comando %q repetido", c)
		}
		vistos[c] = true
	}
	for _, c := range []string{"manifesto", "autoteste"} {
		if !vistos[c] {
			v.falha("comando obrigatório %q não declarado", c)
		}
	}
	if !repoValido.MatchString(m.Repositorio.Nome) {
		v.falha("repositorio.nome %q inválido (dono/projeto)", m.Repositorio.Nome)
	}
	if u, err := url.Parse(m.Repositorio.URL); err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		v.falha("repositorio.url precisa ser https://host/... sem credenciais")
	}
	switch t := m.Ecossistema.Tipo; {
	case t == "":
	case !contem(TiposEcossistema, t):
		v.falha("ecossistema.tipo %q sem fonte de advisories (conhecidos: %s)", t, strings.Join(TiposEcossistema, ", "))
	case t == "ghsa_repo" && m.Ecossistema.GHSA != "" && !reDonoRepo.MatchString(m.Ecossistema.GHSA):
		v.falha("ecossistema.ghsa %q: em ghsa_repo é o repositório dono/projeto", m.Ecossistema.GHSA)
	case t == "npm":
		for _, p := range m.Repositorio.Pacotes {
			if strings.ContainsAny(p, "*?[") {
				v.falha("repositorio.pacotes: %q tem curinga, e o ecossistema npm pede os pacotes um a um", p)
			}
		}
	}
	if !contem(PoliticasDeVersao, m.Versoes.Politica) {
		v.falha("versoes.politica %q desconhecida (conhecidas: %s)", m.Versoes.Politica, strings.Join(PoliticasDeVersao, ", "))
	}
	v.regex("versoes.tag", m.Versoes.Tag, true)
	if m.Versoes.Politica == "majors_com_suporte" && (m.Versoes.Suporte == nil || len(m.Versoes.Suporte.Tabela) == 0) {
		v.falha("versoes.suporte.tabela é obrigatória na política majors_com_suporte")
	}
	for _, c := range m.Fonte.Caminhos {
		if !CaminhoRelativoSeguro(c) || c == "" {
			v.falha("fonte.caminhos: %q não é caminho relativo seguro", c)
		}
	}
	nomesAvulsas := map[string]bool{}
	for _, a := range m.Particao.Avulsas {
		nome := a[strings.LastIndex(a, "/")+1:]
		switch {
		case a == "" || !CaminhoRelativoSeguro(a):
			v.falha("particao.avulsas: %q não é caminho relativo seguro", a)
		case m.Particao.Raiz == "" || a == m.Particao.Raiz || strings.HasPrefix(a, m.Particao.Raiz+"/"):
			v.falha("particao.avulsas: %q precisa ficar fora de particao.raiz (e a raiz não pode ser vazia)", a)
		case nomesAvulsas[nome]:
			v.falha("particao.avulsas: duas pastas com o mesmo nome de parte %q", nome)
		}
		nomesAvulsas[nome] = true
	}
	if !CaminhoRelativoSeguro(m.Particao.Raiz) {
		v.falha("particao.raiz %q não é caminho relativo seguro", m.Particao.Raiz)
	}
	v.regex("particao.entradas_publicas", m.Particao.EntradasPublicas, false)
	if m.Declara("indexar") {
		if len(m.Fonte.Caminhos) == 0 || len(m.Fonte.Extensoes) == 0 {
			v.falha("indexar declarado: fonte.caminhos e fonte.extensoes são obrigatórios")
		}
		v.validarMapa(m)
	}
	if m.Declara("alcance") {
		v.validarAlcance(m)
	}
	if m.Declara("preparar-lab") || m.Declara("executar") || m.Declara("servidor") {
		v.validarLab(m)
	}
	validarPromptsDoManifesto(m, v.falha)
	if m.Integridade != nil {
		if _, err := nucleo.CompilarIntegridade(*m.Integridade); err != nil {
			v.falha("integridade: %v", err)
		}
	}
	v.regex("corpus.pacote_componente", m.Corpus.PacoteComponente, false)
	v.regex("corpus.caminho_componente", m.Corpus.CaminhoComponente, false)
	for i, c := range m.Corpus.Classes {
		v.regex(fmt.Sprintf("corpus.classes[%d]", i), c.Regex, true)
	}
	for k := range m.Sentinela.Tags {
		if k == "" {
			v.falha("sentinela.tags com chave vazia")
		}
	}
	if vl := m.Sentinela.VersaoLinguagem; vl != nil && (!CaminhoRelativoSeguro(vl.Arquivo) || len(vl.Chave) == 0) {
		v.falha("sentinela.versao_linguagem: arquivo seguro e chave são obrigatórios")
	}
	in := m.Ineditismo
	if in.Pacote != "" && !reNomePacote.MatchString(in.Pacote) {
		v.falha("ineditismo.pacote inválido: %q", in.Pacote)
	}
	if in.RepoGitHub != "" && !reDonoRepo.MatchString(in.RepoGitHub) {
		v.falha("ineditismo.repo_github deve ser dono/repo: %q", in.RepoGitHub)
	}
	if in.TermoNVD != "" && (len(in.TermoNVD) > 60 || strings.ContainsAny(in.TermoNVD, "&?#/\\\n")) {
		v.falha("ineditismo.termo_nvd inválido: %q", in.TermoNVD)
	}
	for _, c := range in.Changelogs {
		if !CaminhoRelativoSeguro(c) {
			v.falha("ineditismo.changelogs: caminho inseguro %q", c)
		}
	}
	if len(v.erros) > 0 {
		return fmt.Errorf("manifesto inválido:\n- %s", strings.Join(v.erros, "\n- "))
	}
	return nil
}

func (v *validador) validarMapa(m *Manifesto) {
	mp := m.Mapa
	if len(mp.PesosAlcance) == 0 {
		v.falha("mapa.pesos_alcance é obrigatório com indexar")
	}
	if len(mp.Impactos) == 0 {
		v.falha("mapa.impactos é obrigatório com indexar")
	}
	for imp := range mp.PesoImpacto {
		if !contem(mp.Impactos, imp) {
			v.falha("mapa.peso_impacto: %q não está em mapa.impactos", imp)
		}
	}
	for i, s := range mp.Sinks {
		if !contem(mp.Impactos, s.Impacto) {
			v.falha("mapa.sinks[%d]: impacto %q não está em mapa.impactos", i, s.Impacto)
		}
		// Os sinks também rodam no Batedor (corpo dos métodos nas cadeias): precisam ser RE2.
		v.regex(fmt.Sprintf("mapa.sinks[%d].regex", i), s.Regex, true)
	}
	for k := range mp.Foco {
		if !contem(mp.Impactos, k) {
			v.falha("mapa.foco: %q não está em mapa.impactos", k)
		}
	}
	for _, e := range mp.EntradasExternas {
		if !contem(mp.Entradas, e) {
			v.falha("mapa.entradas_externas: %q não está em mapa.entradas", e)
		}
	}
	for _, s := range mp.SinaisExternos {
		if _, ok := mp.Sinais[s]; !ok {
			v.falha("mapa.sinais_externos: %q não está em mapa.sinais", s)
		}
	}
	v.regex("mapa.sensivel", mp.Sensivel, false)
	if mp.OrcamentoCodigo <= 0 {
		v.falha("mapa.orcamento_codigo precisa ser positivo")
	}
	for imp, alvo := range m.Grafo.SinkImpacto {
		if !contem(mp.Impactos, alvo) {
			v.falha("grafo.sink_impacto[%s]: %q não está em mapa.impactos", imp, alvo)
		}
	}
	for _, n := range m.Grafo.AlcanceDeEntrada {
		if _, ok := mp.PesosAlcance[n]; !ok {
			v.falha("grafo.alcance_de_entrada: nível %q sem peso em mapa.pesos_alcance", n)
		}
	}
}

func (v *validador) validarAlcance(m *Manifesto) {
	a := m.Alcance
	if len(a.Fontes) == 0 {
		v.falha("alcance declarado: alcance.fontes é obrigatório")
	}
	if a.Referencia == "" || !strings.Contains(a.ArquivoDaClasse, "{caminho}") {
		v.falha("alcance.referencia e alcance.arquivo_da_classe (com {caminho}) são obrigatórios")
	}
	for i, f := range a.Fontes {
		if _, ok := m.Mapa.PesosAlcance[f.Nivel]; !ok {
			v.falha("alcance.fontes[%d]: nível %q sem peso em mapa.pesos_alcance", i, f.Nivel)
		}
		if f.Arquivo == "" && len(f.Lista) == 0 && f.Pasta == "" {
			v.falha("alcance.fontes[%d]: precisa de arquivo, lista ou pasta", i)
		}
		for _, p := range append([]string{f.Arquivo, f.Pasta}, f.Lista...) {
			if !CaminhoRelativoSeguro(p) {
				v.falha("alcance.fontes[%d]: caminho %q inseguro", i, p)
			}
		}
	}
}

var extensaoPoCValida = regexp.MustCompile(`^\.[a-z0-9]{1,8}$`)
var nomeSimples = regexp.MustCompile(`^[a-z][a-z0-9_]{0,30}$`)

func (v *validador) validarLab(m *Manifesto) {
	if !m.Declara("preparar-lab") || !m.Declara("executar") {
		v.falha("lab: preparar-lab e executar andam juntos")
	}
	l := m.Lab
	if l == nil {
		v.falha("lab declarado nos comandos, mas o manifesto não tem a seção lab")
		return
	}
	if !extensaoPoCValida.MatchString(l.ExtensaoPoC) {
		v.falha("lab.extensao_poc %q inválida (ex.: .php)", l.ExtensaoPoC)
	}
	if !nomeSimples.MatchString(l.LinguagemPoC) {
		v.falha("lab.linguagem_poc %q inválida (minúsculas, ex.: php): é também o campo do código no JSON do comprovador", l.LinguagemPoC)
	}
	if len(l.CodigosRodou) == 0 {
		v.falha("lab.codigos_rodou é obrigatório (códigos de saída que contam como 'o PoC rodou')")
	}
	for _, c := range ControlesObrigatorios {
		if l.Controles[c] == "" {
			v.falha("lab.controles.%s é obrigatório", c)
		}
	}
	for k, c := range l.Controles {
		if !nomeSimples.MatchString(k) || !CaminhoRelativoSeguro(c) || c == "" {
			v.falha("lab.controles.%s: caminho %q inseguro", k, c)
		}
	}
	if m.Declara("servidor") && (l.PortaHTTP <= 0 || l.PortaHTTP > 65535 || l.MaxWorkers <= 0) {
		v.falha("servidor declarado: lab.porta_http e lab.max_workers são obrigatórios")
	}
	for _, s := range l.Servicos {
		if !nomeSimples.MatchString(s) {
			v.falha("lab.servicos: %q inválido", s)
		}
	}
	for e := range l.Extensoes {
		if !nomeSimples.MatchString(e) {
			v.falha("lab.extensoes: %q inválido", e)
		}
	}
	if p := l.Pacotes; p != nil {
		v.regex("lab.pacotes.nome", p.Nome, true)
		v.regex("lab.pacotes.versao", p.Versao, true)
		v.regex("lab.pacotes.intocaveis", p.Intocaveis, true)
		if p.Max < 0 || p.Max > 10 {
			v.falha("lab.pacotes.max fora de 0–10")
		}
	}
	if c := l.Conferir; c != nil && (c.Classe == "" || c.Constante == "") {
		v.falha("lab.conferir precisa de classe e constante")
	}
}

// TempoPoC devolve o tempo máximo de um PoC (padrão 120 s).
func (l *Lab) TempoPoC() int {
	if l == nil || l.TempoPoCS <= 0 {
		return 120
	}
	return l.TempoPoCS
}

// TempoPreparo devolve o tempo máximo do preparo do lab (padrão 40 min).
func (l *Lab) TempoPreparo() int {
	if l == nil || l.TempoPreparoS <= 0 {
		return 2400
	}
	return l.TempoPreparoS
}

// Niveis devolve os níveis de alcance em ordem de peso (maior primeiro), para exibição.
func (m *Manifesto) Niveis() []string {
	var n []string
	for k := range m.Mapa.PesosAlcance {
		n = append(n, k)
	}
	sort.Slice(n, func(i, j int) bool {
		if m.Mapa.PesosAlcance[n[i]] != m.Mapa.PesosAlcance[n[j]] {
			return m.Mapa.PesosAlcance[n[i]] > m.Mapa.PesosAlcance[n[j]]
		}
		return n[i] < n[j]
	})
	return n
}
