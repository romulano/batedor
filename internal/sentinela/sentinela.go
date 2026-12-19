// Package sentinela monta o documento `sentinela_integracao: "1"` — o MESMO formato do antigo
// (D8): só os valores mudam (fonte.id = batedor; as tags vêm do manifesto do acoplador).
//
// O que entra: item COMPROVADO de rodada pronta (não está no ar e tem laudo). O que a etapa 8
// reprovou (NAO_E_CVE, NAO_MEDIDO) fica de fora, salvo `todos`. O mesmo achado em várias rodadas
// vira UM item, pela chave CWE + arquivo:linha; `framework-version` vai da menor à maior tag em
// que ele foi COMPROVADO (versões TESTADAS, não faixa afetada medida). Nada inventado: `correcao`
// sai vazia.
package sentinela

import (
	"crypto/sha1"
	"encoding/hex"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"batedor/internal/acoplador"
	"batedor/internal/caca"
	"batedor/internal/comprovacao"
	"batedor/internal/mapa"
	"batedor/internal/nucleo"
)

// ReprovadosEtapa8 ficam de fora sem `todos`.
var ReprovadosEtapa8 = map[string]bool{nucleo.NaoECVE: true, nucleo.NaoMedido: true}

// Rodada: uma rodada pronta, já lida do disco.
type Rodada struct {
	ID       int64
	Execucao string // nome da pasta
	Dir      string // pasta absoluta (o PoC é lido daqui)
	Man      *acoplador.Manifesto
	Estado   *caca.Estado
	Etapa8   map[string]comprovacao.ItemEtapa8 // por nonce
	Etapa9   map[string]comprovacao.ItemEtapa9 // por nonce
}

// Opcoes da montagem.
type Opcoes struct {
	BaseURL         string
	Todos           bool
	ComPoC          bool
	VersaoLinguagem func(r *Rodada, tag string) string // "linguagem-version" da tag (nil = não informa)
}

var rxTag = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)$`)

func ehTag(t string) bool { return rxTag.MatchString(t) }

func semV(t string) string { return strings.TrimPrefix(t, "v") }

// Faixa das tags testadas: ">=13.40.0 <=13.48.0".
func Faixa(tags []string) string {
	var ts []string
	for _, t := range tags {
		if ehTag(t) && !contem(ts, t) {
			ts = append(ts, t)
		}
	}
	if len(ts) == 0 {
		return ""
	}
	mapa.OrdenarTags(ts)
	return ">=" + semV(ts[0]) + " <=" + semV(ts[len(ts)-1])
}

func contem(l []string, v string) bool {
	for _, x := range l {
		if x == v {
			return true
		}
	}
	return false
}

var rxNaoDigito = regexp.MustCompile(`[^\d]`)

// ArquivoLinha: ("src/.../X.php", "244") de um `onde` que pode trazer descrição depois.
func ArquivoLinha(onde string) (string, string) {
	f := strings.Fields(onde)
	if len(f) == 0 {
		return "", ""
	}
	arq, linha, _ := strings.Cut(f[0], ":")
	linha = strings.SplitN(strings.SplitN(linha, "-", 2)[0], ",", 2)[0]
	return arq, rxNaoDigito.ReplaceAllString(linha, "")
}

// Componente: as pastas do arquivo sem "src" e ".".
func Componente(arq string) string {
	var ps []string
	for _, p := range strings.Split(path.Dir(arq), "/") {
		if p != "src" && p != "." && p != "" {
			ps = append(ps, p)
		}
	}
	return strings.Join(ps, "/")
}

// Chave de mesclagem: CWE + arquivo:linha.
func Chave(it *caca.Item) string {
	arq, linha := ArquivoLinha(it.Hipotese.Onde)
	c := strings.ToUpper(strings.TrimSpace(it.Hipotese.Classe))
	if c == "" {
		c = "?"
	}
	return c + "|" + strings.ToLower(arq) + ":" + linha
}

// IDExterno estável (não depende da ordem das rodadas).
func IDExterno(acop, k string) string {
	h := sha1.Sum([]byte(k))
	return "batedor-" + acop + "-" + hex.EncodeToString(h[:])[:16]
}

var locaisRx = []struct {
	nome string
	rx   *regexp.Regexp
}{
	{"query", regexp.MustCompile(`query|querystring|query string|\?[a-z_]+=|parâmetro(?:s)? de url|get\b`)},
	{"body", regexp.MustCompile(`\bjson\b|corpo|body|\bpost\b|formulário|form-data|payload|input\b|campos?\b`)},
	{"cookie", regexp.MustCompile(`cookie`)},
	{"header", regexp.MustCompile(`header|cabeçalho|x-forwarded|user-agent|host\b`)},
	{"upload", regexp.MustCompile(`upload|arquivo enviado|multipart|uploadedfile|files?\b`)},
	{"rota", regexp.MustCompile(`parâmetro de rota|route param|segmento|path\b|\burl\b|uri\b`)},
	{"sessao", regexp.MustCompile(`sess[aã]o|session`)},
}

var rxRequisicao = regexp.MustCompile(`(?i)requisi[cç][aã]o|request|http|cliente|atacante remoto|rota`)

// Locais: onde o dado do atacante entra, lido do texto da `entrada`.
func Locais(entrada string) []string {
	t := strings.ToLower(entrada)
	var achados []string
	for _, l := range locaisRx {
		if l.rx.MatchString(t) {
			achados = append(achados, l.nome)
		}
	}
	if len(achados) > 0 || rxRequisicao.MatchString(t) {
		return append([]string{"requests"}, achados...)
	}
	return []string{}
}

var rxCWE = regexp.MustCompile(`^CWE-(\d+)$`)

type ocorrencia struct {
	r  *Rodada
	it *caca.Item
	e8 *comprovacao.ItemEtapa8
	e9 *comprovacao.ItemEtapa9
}

func (o ocorrencia) veredito8() string {
	if o.it.Comprovacao != nil {
		return o.it.Comprovacao.Veredito
	}
	if o.e8 != nil {
		return o.e8.Veredito
	}
	return ""
}

func (o ocorrencia) poc() any {
	ext := ".txt"
	if o.r.Man.Lab != nil {
		ext = o.r.Man.Lab.ExtensaoPoC
	}
	if o.it.Nonce == "" || o.r.Dir == "" {
		return nil
	}
	ps, _ := filepath.Glob(filepath.Join(o.r.Dir, "pocs", "*-"+o.it.Nonce, "poc"+ext))
	for _, p := range ps {
		if b, err := os.ReadFile(p); err == nil {
			return string(b)
		}
	}
	return nil
}

func nulo(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// Montar o documento. A ordem das rodadas não importa (id_externo e referências são estáveis).
func Montar(rs []*Rodada, o Opcoes) map[string]any {
	grupos := map[string][]ocorrencia{}
	var ordemChaves []string
	acopDe := map[string]*acoplador.Manifesto{}
	for _, r := range rs {
		for _, it := range r.Estado.Itens {
			if it.Veredito != nucleo.Comprovado || it.Hipotese.Onde == "" {
				continue
			}
			oc := ocorrencia{r: r, it: it}
			if x, ok := r.Etapa8[it.Nonce]; ok {
				oc.e8 = &x
			}
			if x, ok := r.Etapa9[it.Nonce]; ok {
				oc.e9 = &x
			}
			if ReprovadosEtapa8[oc.veredito8()] && !o.Todos {
				continue
			}
			k := r.Man.Nome + "\x00" + Chave(it)
			if _, ok := grupos[k]; !ok {
				ordemChaves = append(ordemChaves, k)
			}
			grupos[k] = append(grupos[k], oc)
			acopDe[r.Man.Nome] = r.Man
		}
	}
	var itens []map[string]any
	var todasTags []string
	for _, k := range ordemChaves {
		oc := grupos[k]
		// referência: a da tag mais nova; empate → a rodada mais recente
		sort.SliceStable(oc, func(a, b int) bool {
			ta, tb := mapa.VersaoTupla(oc[a].it.Tag), mapa.VersaoTupla(oc[b].it.Tag)
			if ta != tb {
				for i := 0; i < 3; i++ {
					if ta[i] != tb[i] {
						return ta[i] < tb[i]
					}
				}
			}
			return oc[a].r.Execucao < oc[b].r.Execucao
		})
		ref := oc[len(oc)-1]
		it, r := ref.it, ref.r
		var tags []string
		for _, x := range oc {
			if x.it.Tag != "" && !contem(tags, x.it.Tag) {
				tags = append(tags, x.it.Tag)
			}
		}
		mapa.OrdenarTags(tags)
		todasTags = append(todasTags, tags...)
		tagRef := ""
		if len(tags) > 0 {
			tagRef = tags[len(tags)-1]
		}
		arq, linha := ArquivoLinha(it.Hipotese.Onde)
		sev := caca.SeveridadeDe(it, r.Man)
		v8 := ref.veredito8()
		cwe := strings.ToUpper(strings.TrimSpace(it.Hipotese.Classe))
		mesmo := false
		for _, q := range it.Modelos {
			if q != nil && q.Separacao == "mesmo_modelo" {
				mesmo = true
			}
		}
		laudo := o.BaseURL + "#/rodada/" + itoa(r.ID)
		var refs []string
		if m := rxCWE.FindStringSubmatch(cwe); m != nil {
			refs = append(refs, "https://cwe.mitre.org/data/definitions/"+m[1]+".html")
		}
		for i := len(oc) - 1; i >= 0; i-- {
			u := o.BaseURL + "#/rodada/" + itoa(oc[i].r.ID)
			if !contem(refs, u) {
				refs = append(refs, u)
			}
		}
		tg := map[string]any{}
		for kk, vv := range r.Man.Sentinela.Tags {
			tg[kk] = vv
		}
		if f := Faixa(tags); f != "" && r.Man.Sentinela.TagVersao != "" {
			tg[r.Man.Sentinela.TagVersao] = f
		}
		if o.VersaoLinguagem != nil && r.Man.Sentinela.TagVersao != "linguagem-version" && tagRef != "" {
			if v := o.VersaoLinguagem(r, tagRef); v != "" {
				tg["linguagem-version"] = v
			}
		}
		if l := Locais(it.Hipotese.Entrada); len(l) > 0 {
			tg["local"] = l
		}
		if c := Componente(arq); c != "" {
			tg["componente"] = c
		}
		if cwe != "" {
			tg["cwe"] = cwe
		}
		titulo := cwe
		if titulo == "" {
			titulo = "falha"
		}
		base := path.Base(arq)
		if arq == "" {
			base = ""
		}
		titulo += " em " + base
		if linha != "" {
			titulo += ":" + linha
		}
		if c := Componente(arq); c != "" {
			titulo += " (" + c + ")"
		}
		var ocs []map[string]any
		for i := len(oc) - 1; i >= 0; i-- {
			x := oc[i]
			ocs = append(ocs, map[string]any{"execucao": x.r.Execucao, "tag": x.it.Tag, "nonce": x.it.Nonce, "parte": x.it.Parte,
				"etapa8": nulo(x.veredito8()), "laudo": o.BaseURL + "#/rodada/" + itoa(x.r.ID),
				"api_item": o.BaseURL + "api/rodadas/" + itoa(x.r.ID) + "/itens/" + itoa(int64(x.it.N))})
		}
		var poc any
		if o.ComPoC {
			poc = ref.poc()
		}
		sinal := any(nil)
		ev := map[string]any{"linha_do_efeito": nil, "controle_positivo": nil, "controle_negativo": nil, "consertos_do_poc": it.Consertos}
		if it.PoC != nil {
			sinal = nulo(it.PoC.OQueObservar)
			ev["controle_positivo"] = nulo(it.PoC.ControlePositivo)
			ev["controle_negativo"] = nulo(it.PoC.ControleNegativo)
		}
		if it.Execucao != nil {
			ev["linha_do_efeito"] = nulo(it.Execucao.LinhaDoEfeito)
		}
		refut := map[string]any{"derrubou": nil, "como": nil, "ancora": nil, "por_que": nil}
		if it.Refutador != nil {
			refut = map[string]any{"derrubou": it.Refutador.Derrubou, "como": it.Refutador.Como, "ancora": it.Refutador.Ancora, "por_que": it.Refutador.PorQue}
		}
		var e8 any
		if ref.e8 != nil || v8 != "" {
			x := map[string]any{"veredito": nulo(v8), "por_que": nil, "ressalvas": nil, "nivel_do_portao": nil,
				"ineditismo": map[string]any{"estado": nil, "checagens": nil, "indicios": nil}}
			if ref.e8 != nil {
				x["por_que"] = ref.e8.PorQue
				if len(ref.e8.Ressalvas) > 0 {
					x["ressalvas"] = ref.e8.Ressalvas
				}
				if p, ok := ref.e8.Portoes[nucleo.PortaoModeloDeAmeaca]; ok {
					x["nivel_do_portao"] = p.Detalhe["nivel"]
				}
				if p, ok := ref.e8.Portoes[nucleo.PortaoIneditismo]; ok {
					x["ineditismo"] = map[string]any{"estado": p.Estado, "checagens": p.Detalhe["checagens"], "indicios": p.Detalhe["indicios"]}
				}
			}
			e8 = x
		}
		var e9 any
		if ref.e9 != nil {
			e9 = map[string]any{"estado": ref.e9.Estado, "pronto_para_humano": ref.e9.ProntoParaHumano, "resumo": ref.e9.Resumo,
				"preparo": ref.e9.Preparo, "passos": ref.e9.Passos, "observar": ref.e9.Observar}
		}
		var aviso any
		if mesmo {
			aviso = "perfil de um modelo só: o validador é o mesmo modelo que levantou a hipótese"
		}
		situacao := v8
		if situacao == "" {
			situacao = nucleo.Comprovado
		}
		itens = append(itens, map[string]any{
			"id_externo":    IDExterno(r.Man.Nome, Chave(it)),
			"titulo":        titulo,
			"tags":          tg,
			"severidade":    sev.Nivel,
			"situacao":      situacao,
			"onde":          it.Hipotese.Onde,
			"entrada":       it.Hipotese.Entrada,
			"mecanismo":     it.Hipotese.Mecanismo,
			"efeito":        it.Hipotese.Efeito,
			"precondicao":   it.Hipotese.Precondicao,
			"como_testar":   it.Hipotese.ComoTestar,
			"sinal_externo": sinal,
			"poc":           poc,
			"correcao":      "",
			"referencias":   refs,
			"extra": map[string]any{
				"versoes_testadas": tags,
				"severidade":       sev,
				"ocorrencias":      ocs,
				"laudo":            laudo,
				"evidencia":        ev,
				"refutador":        refut,
				"etapa8":           e8,
				"etapa9":           e9,
				"revalidacao":      nil,
				"modelos":          map[string]any{"por_papel": it.Modelos, "autor_igual_validador": mesmo, "aviso": aviso},
			},
		})
	}
	ordem := map[string]int{nucleo.Critico: 0, nucleo.Alto: 1, nucleo.Medio: 2, nucleo.Baixo: 3}
	sort.SliceStable(itens, func(a, b int) bool {
		oa, ok := ordem[itens[a]["severidade"].(string)]
		if !ok {
			oa = 9
		}
		ob, ok := ordem[itens[b]["severidade"].(string)]
		if !ok {
			ob = 9
		}
		if oa != ob {
			return oa < ob
		}
		return itens[a]["titulo"].(string) < itens[b]["titulo"].(string)
	})
	if itens == nil {
		itens = []map[string]any{}
	}
	// tags_padrao: as tags fixas comuns a todos os acopladores presentes + a faixa geral
	padrao := map[string]any{}
	var nomes []string
	for n := range acopDe {
		nomes = append(nomes, n)
	}
	sort.Strings(nomes)
	for i, n := range nomes {
		m := acopDe[n]
		for k, v := range m.Sentinela.Tags {
			if i == 0 {
				padrao[k] = v
			} else if padrao[k] != v {
				delete(padrao, k)
			}
		}
	}
	if len(nomes) == 1 {
		if f := Faixa(todasTags); f != "" && acopDe[nomes[0]].Sentinela.TagVersao != "" {
			padrao[acopDe[nomes[0]].Sentinela.TagVersao] = f
		}
	}
	nome, desc := "Batedor — caça de CVE em linguagens e frameworks", "Achados COMPROVADOS em laboratório (PoC com nonce, controle positivo e negativo) pelo Batedor. "+
		"COMPROVADO não é CVE: CVE_CANDIDATA é o teto da máquina e quem atribui CVE é o fornecedor."
	if len(nomes) == 1 {
		m := acopDe[nomes[0]]
		nome = "Batedor — caça de CVE em " + m.Titulo
		desc = "Achados COMPROVADOS em laboratório (PoC com nonce, controle positivo e negativo) pelo Batedor sobre " + m.Repositorio.Nome + ". " +
			"COMPROVADO não é CVE: CVE_CANDIDATA é o teto da máquina e quem atribui CVE é o fornecedor."
	}
	return map[string]any{
		"sentinela_integracao": "1",
		"fonte":                map[string]any{"id": "batedor", "nome": nome, "tipo": "analise-codigo", "url": o.BaseURL, "descricao": desc},
		"modo":                 "mesclar",
		"tags_padrao":          padrao,
		"itens":                itens,
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

var rxVersaoXY = regexp.MustCompile(`(\d+)\.(\d+)`)

// MenorVersao: de uma restrição ("^8.3|^8.4") a menor x.y como ">=8.3".
func MenorVersao(restricao string) string {
	ms := rxVersaoXY.FindAllStringSubmatch(restricao, -1)
	if len(ms) == 0 {
		return ""
	}
	melhor := ms[0]
	for _, m := range ms[1:] {
		if mapa.VersaoTupla(m[0])[0] < mapa.VersaoTupla(melhor[0])[0] ||
			(mapa.VersaoTupla(m[0])[0] == mapa.VersaoTupla(melhor[0])[0] && mapa.VersaoTupla(m[0])[1] < mapa.VersaoTupla(melhor[0])[1]) {
			melhor = m
		}
	}
	return ">=" + melhor[0]
}
