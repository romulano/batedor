// Package comprovacao: etapas 8 e 9 de uma rodada — de "comportamento reproduzido" a "candidata a
// CVE" (portões 0/1/2, decididos pela tabela do núcleo) e o roteiro de reprodução conferido por
// execução com nonce novo. Fora do relógio da caça. Nenhum LLM escreve o rótulo final.
package comprovacao

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"batedor/internal/acoplador"
	"batedor/internal/caca"
	"batedor/internal/lab"
	"batedor/internal/llm"
	"batedor/internal/nucleo"
)

// Config: o que as etapas 8 e 9 usam. Git, Web e o lab são interfaces para o teste trocar.
type Config struct {
	Man     *acoplador.Manifesto
	Integ   *nucleo.Integridade // nil = o acoplador não declara regras: portão 0 indisponível
	Prompts *acoplador.Prompts
	RT      *llm.Roteador
	Git     Git // nil = git e changelog indisponíveis
	Web     Web // nil ou sem rede = checagens vivas indisponíveis
	ComRede bool
	// AtualizarEspelho traz o que o upstream tem antes de procurar correção silenciosa (o espelho é
	// do Batedor, então atualizar é permitido). nil = não atualiza.
	AtualizarEspelho func(ctx context.Context) error
	Lab              caca.Executor
	PrepararLab      func(ctx context.Context, tag string) (*lab.Pronto, error)
	Dir              string // pasta da rodada
	Rotulo           string // prefixo do rótulo Docker das conferências
	Paralelas        int
	Fase             func(string)
	Agora            func() time.Time
}

func (c *Config) fase(f string, a ...any) {
	if c.Fase != nil {
		c.Fase(fmt.Sprintf(f, a...))
	}
}

func (c *Config) agora() string {
	if c.Agora != nil {
		return c.Agora().Format("2006-01-02T15:04:05")
	}
	return time.Now().Format("2006-01-02T15:04:05")
}

func (c *Config) paralelas() int {
	if c.Paralelas <= 0 {
		return 4
	}
	return c.Paralelas
}

// ItemEtapa8: o resultado de um item, com a evidência de cada portão.
type ItemEtapa8 struct {
	N              int    `json:"n"`
	Nonce          string `json:"nonce"`
	Parte          string `json:"parte"`
	Tag            string `json:"tag"`
	Classe         string `json:"classe"`
	Onde           string `json:"onde"`
	VereditoDaCaca string `json:"veredito_da_caca"`
	nucleo.DecisaoEtapa8
	Portoes map[string]nucleo.Portao `json:"portoes"`
	Quando  string                   `json:"quando"`
}

// Etapa8: comprovacao.json de uma rodada.
type Etapa8 struct {
	Quando            string         `json:"quando"`
	Tags              []string       `json:"tags"`
	ComRede           bool           `json:"com_rede"`
	ComprovadosNaCaca int            `json:"comprovados_na_caca"`
	PorVeredito       map[string]int `json:"por_veredito"`
	Alcance           *Alcance       `json:"alcance_do_espelho,omitempty"`
	Itens             []ItemEtapa8   `json:"itens"`
	Regra             string         `json:"regra"`
}

// RegraEtapa8 vai no fim do capítulo.
const RegraEtapa8 = "`CVE_CANDIDATA` é o teto da máquina: quem atribui CVE é o fornecedor, depois de um humano reportar. `NAO_MEDIDO` é ausência de medição, nunca 'não há falha'."

// FonteESaida: o PoC e a saída como estão em disco (a saída do estado é cortada; o fim dela é
// onde moram EFEITO_OBSERVADO e ERRO_HARNESS).
func FonteESaida(dir string, ext string, it *caca.Item) (string, string) {
	var cands []string
	if it.Execucao != nil && it.Execucao.Arquivo != "" {
		cands = append(cands, it.Execucao.Arquivo)
	}
	if it.PoC != nil && it.PoC.Arquivo != "" {
		cands = append(cands, it.PoC.Arquivo)
	}
	var pastas []string
	if it.Nonce != "" && len(it.Nonce) >= 12 {
		pastas, _ = filepath.Glob(filepath.Join(dir, "pocs", "*-"+it.Nonce))
		for _, p := range pastas {
			cands = append(cands, filepath.Join(p, "poc"+ext))
		}
	}
	fonte := ""
	for _, c := range cands {
		if !dentro(dir, c) {
			continue
		}
		if b, err := os.ReadFile(c); err == nil {
			fonte = string(b)
			break
		}
	}
	saida := ""
	for _, p := range pastas {
		if b, err := os.ReadFile(filepath.Join(p, "saida.txt")); err == nil {
			saida = string(b)
			break
		}
	}
	if saida == "" && it.Execucao != nil {
		saida = it.Execucao.Saida
	}
	return fonte, saida
}

// dentro: só lê arquivo da pasta da rodada (o caminho vem do estado, que é dado).
func dentro(dir, p string) bool {
	a, err1 := filepath.Abs(dir)
	b, err2 := filepath.Abs(p)
	return err1 == nil && err2 == nil && strings.HasPrefix(b, a+string(filepath.Separator))
}

// PortaoIntegridade (portão 0).
func (c *Config) PortaoIntegridade(onde, fonte, saida string) nucleo.Portao {
	if c.Integ == nil {
		return nucleo.Portao{Portao: nucleo.PortaoIntegridade, Estado: nucleo.PortaoIndisponivel,
			PorQue: "o acoplador não declara regras de integridade: não dá para dizer se o PoC mediu o alvo ou um dublê"}
	}
	return c.Integ.PortaoIntegridade(onde, fonte, saida)
}

// PortaoIneditismo (portão 1): a cascata, parando na primeira que ACHA.
func (c *Config) PortaoIneditismo(ctx context.Context, onde, tag string, alc *Alcance) nucleo.Portao {
	var ac nucleo.Acusada
	if c.Integ != nil {
		ac = c.Integ.Acusada(onde)
	}
	if ac.Arquivo == "" {
		return nucleo.Portao{Portao: nucleo.PortaoIneditismo, Estado: nucleo.PortaoIndisponivel,
			PorQue: fmt.Sprintf("a hipótese não aponta arquivo do alvo em `onde` (%q): sem lugar, não há o que procurar", onde)}
	}
	ts := termos(ac, c.Man.GenericasDoIneditismo(), c.Man.Fonte.Extensoes)
	versao := strings.TrimPrefix(tag, c.Man.Corpus.PrefixoDaTag())
	ordem := []func() nucleo.Checagem{
		func() nucleo.Checagem { return porGit(ctx, c.Git, tag, ac.Arquivo, ts) },
		func() nucleo.Checagem { return porChangelog(ctx, c.Git, c.Man.ChangelogsDoIneditismo(), ts) },
	}
	if c.ComRede && c.Web != nil {
		ordem = append(ordem,
			func() nucleo.Checagem {
				switch c.Man.Ecossistema.Tipo {
				case "ghsa_repo":
					repo := c.Man.Ecossistema.GHSA
					if repo == "" {
						repo = c.Man.RepoGitHubDoIneditismo()
					}
					return porGHSARepo(ctx, c.Web, repo, versao, ts)
				case "nodejs_core":
					return porIndiceNode(ctx, c.Web, versao, ts)
				}
				return porGHSAPacotes(ctx, c.Web, c.Man.Ecossistema.GHSA, c.Man.PacotesDoIneditismo(), versao, ts)
			},
			func() nucleo.Checagem { return porGitHub(ctx, c.Web, c.Man.RepoGitHubDoIneditismo(), ts) },
			func() nucleo.Checagem { return porNVD(ctx, c.Web, c.Man.TermoNVDDoIneditismo(), ts) })
	}
	var chs []nucleo.Checagem
	for _, f := range ordem {
		ch := f()
		chs = append(chs, ch)
		if ch.Estado == nucleo.ChecagemAchou {
			break // só prova interrompe a cascata; indício não
		}
	}
	if !c.ComRede || c.Web == nil {
		for _, n := range []string{"ghsa", "github", "cve"} {
			chs = append(chs, indisponivel(n+" (rede desligada)", n, "rede desligada nesta etapa", true))
		}
	}
	ressalva := ""
	if alc != nil {
		ressalva = alc.Ressalva
	}
	p := nucleo.AgregarIneditismo(chs, ressalva)
	p.Detalhe["arquivo"] = ac.Arquivo
	p.Detalhe["funcao"] = ac.Funcao
	p.Detalhe["termos"] = ts
	p.Detalhe["tag"] = tag
	p.Detalhe["consultas"] = chs
	return p
}

// PortaoAmeaca (portão 2): o papel `ameaca` na casa que NÃO levantou a hipótese; se ele não
// responde, o `refutador` responde no lugar e o portão sai marcado `ultimo_recurso`.
func (c *Config) PortaoAmeaca(ctx context.Context, it *caca.Item, fonte, saida, tag string, integ nucleo.Portao) nucleo.Portao {
	if c.Prompts == nil || !c.Prompts.Grupos["comprovacao"] {
		return nucleo.AmeacaIndisponivel([]string{"o acoplador não traz os prompts do modelo de ameaça (grupo comprovacao)"})
	}
	if c.RT == nil {
		return nucleo.AmeacaIndisponivel([]string{"sem modelo nesta execução"})
	}
	alerta := ""
	if integ.Estado == nucleo.PortaoIndicio {
		var cls []string
		if l, ok := integ.Detalhe["entra_sob_a_acusada"].([]nucleo.Substituto); ok {
			for _, s := range l {
				if s.Substituto != "" && !contem(cls, s.Substituto) {
					cls = append(cls, s.Substituto)
				}
			}
		}
		sort.Strings(cls)
		if len(cls) == 0 {
			cls = []string{"(não identificada)"}
		}
		a, err := c.Prompts.Montar("ameaca.alerta", map[string]string{"por_que": integ.PorQue, "classes": strings.Join(cls, ", ")})
		if err == nil {
			alerta = a
		}
	}
	if fonte == "" {
		fonte = "(código do PoC não encontrado)"
	}
	if saida == "" {
		saida = "(sem saída)"
	}
	ped, err := c.Prompts.Montar("ameaca.pedido", map[string]string{"tag": tag, "parte": it.Parte, "hipotese": it.Hipotese.JSON(),
		"poc": nucleo.Corte(fonte, 30000), "saida": nucleo.Fim(saida, 6000), "alerta": alerta})
	if err != nil {
		return nucleo.AmeacaIndisponivel([]string{err.Error()})
	}
	msgs := []llm.Mensagem{{Role: "system", Content: c.Prompts.Textos["ameaca.sistema"]}, {Role: "user", Content: ped}}
	var erros []string
	for _, t := range []struct{ papel, nivel string }{{"ameaca", ""}, {"refutador", "ultimo_recurso"}} {
		r, d, err := llm.Pedir(ctx, c.RT, t.papel, msgs, llm.Exigencia{Campo: "veredito", NaoVazio: true}, it.Autoria, nil)
		if err != nil {
			erros = append(erros, t.papel+": "+nucleo.Corte(err.Error(), 160))
			continue
		}
		nivel := t.nivel
		if nivel == "" {
			nivel = llm.NivelDeSeparacao(it.Autoria, r)
			if nivel == "" {
				nivel = "fraco" // roteado sem saber quem foi o autor: não dá para dizer forte
			}
		}
		p, ok := nucleo.ConverterAmeaca(d, nivel)
		if !ok {
			erros = append(erros, fmt.Sprintf("%s: veredito fora do vocabulário (%v)", t.papel, d["veredito"]))
			continue
		}
		p.Detalhe["papel"] = t.papel
		if r.Casa != "" {
			p.Detalhe["modelo"] = r.Casa + "/" + r.ModeloPedido
		} else {
			p.Detalhe["modelo"] = r.ModeloUsado
		}
		if t.nivel == "ultimo_recurso" && len(erros) > 0 {
			p.Detalhe["por_que_fraco"] = erros[0]
		}
		return p
	}
	return nucleo.AmeacaIndisponivel(erros)
}

// ComprovarItem: os três portões, do mais barato ao mais caro. Não para no primeiro reprovado:
// um NAO_MEDIDO que também tem CVE publicada é informação que o humano quer ter.
func (c *Config) ComprovarItem(ctx context.Context, it *caca.Item, alc *Alcance) ItemEtapa8 {
	ext := ""
	if c.Man.Lab != nil {
		ext = c.Man.Lab.ExtensaoPoC
	}
	fonte, saida := FonteESaida(c.Dir, ext, it)
	tag := it.Tag
	p0 := c.PortaoIntegridade(it.Hipotese.Onde, fonte, saida)
	p1 := c.PortaoIneditismo(ctx, it.Hipotese.Onde, tag, alc)
	p2 := c.PortaoAmeaca(ctx, it, fonte, saida, tag, p0)
	ps := []nucleo.Portao{p0, p1, p2}
	return ItemEtapa8{N: it.N, Nonce: it.Nonce, Parte: it.Parte, Tag: tag, Classe: it.Hipotese.Classe, Onde: it.Hipotese.Onde,
		VereditoDaCaca: it.Veredito, DecisaoEtapa8: nucleo.Decidir(ps), Quando: c.agora(),
		Portoes: map[string]nucleo.Portao{p0.Portao: p0, p1.Portao: p1, p2.Portao: p2}}
}

// Comprovar roda a etapa 8 sobre os COMPROVADO da rodada. Grava comprovacao.json e devolve o
// resultado; quem chama aplica nos itens (Aplicar) e regrava o estado.
func (c *Config) Comprovar(ctx context.Context, e *caca.Estado) *Etapa8 {
	var alvos []*caca.Item
	tags := []string{}
	for _, it := range e.Itens {
		if it.Veredito == nucleo.Comprovado {
			alvos = append(alvos, it)
			if !contem(tags, it.Tag) {
				tags = append(tags, it.Tag)
			}
		}
	}
	c.fase("etapa 8 — comprovando %d achado(s): integridade, ineditismo ao vivo e modelo de ameaça", len(alvos))
	out := &Etapa8{Quando: c.agora(), Tags: tags, ComRede: c.ComRede, ComprovadosNaCaca: len(alvos), PorVeredito: map[string]int{}, Regra: RegraEtapa8}
	if len(alvos) == 0 {
		return out
	}
	if c.ComRede && c.AtualizarEspelho != nil {
		c.fase("etapa 8 — atualizando o espelho do alvo para procurar correção silenciosa")
		if err := c.AtualizarEspelho(ctx); err != nil {
			out.Alcance = &Alcance{ErroDaAtualizacao: nucleo.Corte(err.Error(), 200)}
		}
	}
	alc := MedirAlcance(ctx, c.Git, tags[len(tags)-1], c.ComRede)
	if out.Alcance != nil {
		alc.ErroDaAtualizacao = out.Alcance.ErroDaAtualizacao
	} else {
		alc.AtualizadoAgora = c.ComRede && c.AtualizarEspelho != nil
	}
	out.Alcance = alc
	res := make([]ItemEtapa8, len(alvos))
	sem := make(chan struct{}, c.paralelas())
	var wg sync.WaitGroup
	for i, it := range alvos {
		wg.Add(1)
		go func(i int, it *caca.Item) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			defer func() {
				if x := recover(); x != nil {
					res[i] = ItemEtapa8{N: it.N, Nonce: it.Nonce, Parte: it.Parte, Tag: it.Tag, Onde: it.Hipotese.Onde, Classe: it.Hipotese.Classe,
						DecisaoEtapa8: nucleo.DecisaoEtapa8{Veredito: nucleo.Indisponivel, PorQue: fmt.Sprintf("a comprovação falhou: %v", x)}}
				}
			}()
			res[i] = c.ComprovarItem(ctx, it, alc)
		}(i, it)
	}
	wg.Wait()
	ordem := map[string]int{}
	for i, v := range nucleo.RotulosEtapa8 {
		ordem[v] = i
	}
	sort.SliceStable(res, func(a, b int) bool {
		oa, ok := ordem[res[a].Veredito]
		if !ok {
			oa = 9
		}
		ob, ok := ordem[res[b].Veredito]
		if !ok {
			ob = 9
		}
		if oa != ob {
			return oa < ob
		}
		return res[a].Parte < res[b].Parte
	})
	for _, r := range res {
		out.PorVeredito[r.Veredito]++
	}
	out.Itens = res
	_ = GravarJSON(filepath.Join(c.Dir, "comprovacao.json"), out)
	return out
}

// Aplicar devolve a etapa 8 aos itens do estado (o laudo e o painel enxergam).
func (r *Etapa8) Aplicar(e *caca.Estado) {
	por := map[string]ItemEtapa8{}
	for _, x := range r.Itens {
		por[x.Nonce] = x
	}
	for _, it := range e.Itens {
		x, ok := por[it.Nonce]
		if !ok || it.Nonce == "" {
			continue
		}
		sev := ""
		if p, ok := x.Portoes[nucleo.PortaoModeloDeAmeaca]; ok {
			if s, ok := p.Detalhe["severidade_estimada"].(string); ok {
				sev = s
			}
		}
		it.Comprovacao = &caca.ItemEtapa8{Veredito: x.Veredito, PorQue: x.PorQue, DecididoEm: x.DecididoEm,
			Incompleto: x.Incompleto, Ressalvas: x.Ressalvas, SeveridadeEstimada: sev}
		if x.Veredito != nucleo.CVECandidata {
			// roteiro de uma execução anterior, quando o item ainda era candidata: não vale mais
			// (pronto_para_humano exige CVE_CANDIDATA)
			it.Reproducao = nil
		}
	}
	e.Comprovacao = r
}

// GravarJSON grava atômico (tmp + rename), indentado.
func GravarJSON(p string, v any) error {
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o640); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}
