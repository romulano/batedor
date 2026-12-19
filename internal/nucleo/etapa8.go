package nucleo

import (
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
)

// Rótulos finais da etapa 8. CVE_CANDIDATA é o teto da máquina: CVE quem atribui é o fornecedor.
const (
	CVECandidata = "CVE_CANDIDATA"
	NaoECVE      = "NAO_E_CVE"
	Conhecida    = "CONHECIDA"
	NaoMedido    = "NAO_MEDIDO"
)

// RotulosEtapa8 na ordem de exibição.
var RotulosEtapa8 = []string{CVECandidata, NaoECVE, Conhecida, NaoMedido, Indisponivel}

// Estados de portão. "indicio" não reprova: vira dúvida/ressalva do laudo.
const (
	PortaoPassou       = "passou"
	PortaoReprovado    = "reprovado"
	PortaoIndicio      = "indicio"
	PortaoIndisponivel = "indisponivel"
)

// Nomes dos portões, na ordem em que decidem.
const (
	PortaoIntegridade    = "integridade"
	PortaoIneditismo     = "ineditismo"
	PortaoModeloDeAmeaca = "modelo_de_ameaca"
)

// Portao é o resultado de um portão. Detalhe guarda a evidência de cada um.
type Portao struct {
	Portao   string         `json:"portao"`
	Estado   string         `json:"estado"`
	Veredito string         `json:"veredito,omitempty"` // só quando reprovado
	PorQue   string         `json:"por_que,omitempty"`
	Ressalva string         `json:"ressalva,omitempty"`
	Detalhe  map[string]any `json:"detalhe,omitempty"`
}

// DecisaoEtapa8 é o rótulo final e de onde ele veio.
type DecisaoEtapa8 struct {
	Veredito   string   `json:"veredito"`
	PorQue     string   `json:"por_que"`
	DecididoEm string   `json:"decidido_em,omitempty"`
	Incompleto []string `json:"incompleto"`
	Duvidas    []string `json:"duvidas,omitempty"`
	Ressalvas  []string `json:"ressalvas,omitempty"`
	Limite     string   `json:"limite,omitempty"`
}

// LimiteDaMaquina acompanha toda CVE_CANDIDATA.
const LimiteDaMaquina = "CVE_CANDIDATA é o teto da máquina. CVE quem atribui é o fornecedor, depois de um humano reportar."

// Decidir: portões só reprovam. A primeira reprovação (na ordem integridade → ineditismo →
// modelo de ameaça) manda; reprovação vence indisponibilidade; portão que não rodou não
// aprova nem reprova (INDISPONIVEL); indício não impede CVE_CANDIDATA.
func Decidir(portoes []Portao) DecisaoEtapa8 {
	incompleto := []string{}
	for _, p := range portoes {
		if p.Estado == PortaoIndisponivel {
			incompleto = append(incompleto, p.Portao)
		}
	}
	for _, p := range portoes {
		if p.Estado == PortaoReprovado && p.Veredito != "" {
			return DecisaoEtapa8{Veredito: p.Veredito, PorQue: p.PorQue, DecididoEm: p.Portao, Incompleto: incompleto}
		}
	}
	if len(incompleto) > 0 {
		return DecisaoEtapa8{Veredito: Indisponivel, Incompleto: incompleto,
			PorQue: "portão(ões) que não rodaram: " + strings.Join(incompleto, ", ") + ". Portão que não rodou não aprova nem reprova"}
	}
	d := DecisaoEtapa8{Veredito: CVECandidata, Incompleto: []string{}, Limite: LimiteDaMaquina,
		PorQue: "passou pelos três portões: o experimento mediu o alvo, nenhuma checagem achou registro do ponto e o modelo de ameaça do fornecedor aceitaria"}
	for _, p := range portoes {
		if p.Estado == PortaoIndicio && p.PorQue != "" {
			d.Duvidas = append(d.Duvidas, p.PorQue)
		}
		if p.Ressalva != "" || p.Estado == PortaoIndicio {
			r := p.Ressalva
			if r == "" {
				r = p.PorQue
			}
			if r != "" {
				d.Ressalvas = append(d.Ressalvas, r)
			}
		}
	}
	return d
}

// ---------- Portão 0: integridade do experimento ----------

// RegrasIntegridade vêm do manifesto do acoplador (o que é "classe", "construção", "dublê"
// numa linguagem). Os padrões usam a sintaxe RE2; as Construcao* recebem o nome já escapado.
type RegrasIntegridade struct {
	ArquivoFonte     string `json:"arquivo_fonte"`      // 1 grupo: caminho do arquivo em `onde`
	Metodo           string `json:"metodo"`             // 1 grupo: método depois do arquivo
	ClasseDeclarada  string `json:"classe_declarada"`   // 1 grupo
	ClasseDuble      string `json:"classe_duble"`       // 1 grupo: classe com nome de dublê
	Atribuicao       string `json:"atribuicao"`         // 2 grupos: variável, classe
	SaidaDuble       string `json:"saida_duble"`        // a saída confessa um substituto
	ConstroiAcusada  string `json:"constroi_acusada"`   // %s = classe acusada; 1 grupo: argumentos
	UsaVariavel      string `json:"usa_variavel"`       // %s = variável
	ConstroiDeclarad string `json:"constroi_declarada"` // %s = classe declarada no PoC
}

// Integridade compilada.
type Integridade struct {
	arquivo, metodo, declarada, duble, atribui, saidaDuble *regexp.Regexp
	constroiAcusada, usaVariavel, constroiDeclarada        string
}

// CompilarIntegridade valida as regras do manifesto.
func CompilarIntegridade(r RegrasIntegridade) (*Integridade, error) {
	c := &Integridade{constroiAcusada: r.ConstroiAcusada, usaVariavel: r.UsaVariavel, constroiDeclarada: r.ConstroiDeclarad}
	for _, x := range []struct {
		dst  **regexp.Regexp
		nome string
		pad  string
	}{{&c.arquivo, "arquivo_fonte", r.ArquivoFonte}, {&c.metodo, "metodo", r.Metodo},
		{&c.declarada, "classe_declarada", r.ClasseDeclarada}, {&c.duble, "classe_duble", r.ClasseDuble},
		{&c.atribui, "atribuicao", r.Atribuicao}, {&c.saidaDuble, "saida_duble", r.SaidaDuble}} {
		re, err := regexp.Compile(x.pad)
		if err != nil || x.pad == "" {
			return nil, fmt.Errorf("integridade.%s inválido: %v", x.nome, err)
		}
		*x.dst = re
	}
	for nome, t := range map[string]string{"constroi_acusada": r.ConstroiAcusada, "usa_variavel": r.UsaVariavel, "constroi_declarada": r.ConstroiDeclarad} {
		if strings.Count(t, "%s") != 1 {
			return nil, fmt.Errorf("integridade.%s precisa de exatamente um %%s", nome)
		}
		if _, err := regexp.Compile(fmt.Sprintf(t, "X")); err != nil {
			return nil, fmt.Errorf("integridade.%s inválido: %v", nome, err)
		}
	}
	if c.atribui.NumSubexp() < 2 {
		return nil, fmt.Errorf("integridade.atribuicao precisa de 2 grupos")
	}
	return c, nil
}

// Acusada é o ponto que a hipótese acusa.
type Acusada struct {
	Arquivo string `json:"arquivo"`
	Classe  string `json:"classe"`
	Metodo  string `json:"metodo"`
	Funcao  string `json:"funcao"`
}

// Acusada extrai arquivo, classe (nome do arquivo sem extensão) e método de `onde`.
// Paridade: o método é o primeiro "`:` palavra" depois do arquivo, mesmo que seja texto
// livre (ex.: "Dispatcher.php:~291 (dispatch: o teste" → método "o").
func (c *Integridade) Acusada(onde string) Acusada {
	var a Acusada
	m := c.arquivo.FindStringSubmatchIndex(onde)
	if m == nil {
		return a
	}
	a.Arquivo = onde[m[2]:m[3]]
	base := path.Base(a.Arquivo)
	a.Classe = strings.TrimSuffix(base, path.Ext(base))
	if i := strings.Index(onde, a.Arquivo); i >= 0 {
		resto := onde[i+len(a.Arquivo):]
		if mm := c.metodo.FindStringSubmatch(resto); mm != nil && !soDigitos(mm[1]) {
			a.Metodo = mm[1]
		}
	}
	a.Funcao = a.Classe
	if a.Classe != "" && a.Metodo != "" {
		a.Funcao = a.Classe + "::" + a.Metodo
	}
	return a
}

func soDigitos(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func conjunto(re *regexp.Regexp, s string) map[string]bool {
	out := map[string]bool{}
	for _, m := range re.FindAllStringSubmatch(s, -1) {
		out[m[1]] = true
	}
	return out
}

func ordenadas(m map[string]bool) []string {
	l := make([]string, 0, len(m))
	for k := range m {
		l = append(l, k)
	}
	sort.Strings(l)
	return l
}

// Substituto é uma classe do PoC que entra debaixo da classe acusada.
type Substituto struct {
	Como       string `json:"como"`
	Substituto string `json:"substituto"`
	PeloNome   bool   `json:"pelo_nome"`
}

// PortaoIntegridade: o experimento mediu o alvo ou um dublê? Não é o nome que reprova, é a
// posição + o nome: classe do PoC passada ao construtor da classe acusada E com nome de dublê
// → NAO_MEDIDO. Com nome neutro → indício, e o portão 2 decide.
func (c *Integridade) PortaoIntegridade(onde, fonte, saida string) Portao {
	p := Portao{Portao: PortaoIntegridade}
	if fonte == "" {
		p.Estado = PortaoIndisponivel
		p.PorQue = "o código do PoC não foi encontrado em disco"
		return p
	}
	ac := c.Acusada(onde)
	declaradas := conjunto(c.declarada, fonte)
	dubles := conjunto(c.duble, fonte)
	varsLocais := map[string]string{}
	for _, m := range c.atribui.FindAllStringSubmatch(fonte, -1) {
		if declaradas[m[2]] {
			varsLocais[m[1]] = m[2]
		}
	}
	var recebe []Substituto
	if ac.Classe != "" {
		re := regexp.MustCompile(fmt.Sprintf(c.constroiAcusada, regexp.QuoteMeta(ac.Classe)))
		nomesVars := make([]string, 0, len(varsLocais))
		for v := range varsLocais {
			nomesVars = append(nomesVars, v)
		}
		sort.Strings(nomesVars)
		for _, m := range re.FindAllStringSubmatch(fonte, -1) {
			args := m[1]
			for _, v := range nomesVars {
				cls := varsLocais[v]
				if regexp.MustCompile(fmt.Sprintf(c.usaVariavel, regexp.QuoteMeta(v))).MatchString(args) {
					recebe = append(recebe, Substituto{Como: "new " + ac.Classe + "(...$" + v + "...)", Substituto: cls, PeloNome: dubles[cls]})
				}
			}
			for _, d := range ordenadas(declaradas) {
				if regexp.MustCompile(fmt.Sprintf(c.constroiDeclarada, regexp.QuoteMeta(d))).MatchString(args) {
					recebe = append(recebe, Substituto{Como: "new " + ac.Classe + "(new " + d + "())", Substituto: d, PeloNome: dubles[d]})
				}
			}
		}
	}
	avisou := c.saidaDuble.MatchString(saida)
	var assumidos []Substituto
	for _, r := range recebe {
		if r.PeloNome {
			assumidos = append(assumidos, r)
		}
	}
	p.Detalhe = map[string]any{"dubles_declarados": ordenadas(dubles), "classes_declaradas": ordenadas(declaradas), "acusada": ac}
	switch {
	case len(recebe) > 0 && len(assumidos) == 0:
		p.Estado = PortaoIndicio
		p.PorQue = fmt.Sprintf("uma classe do PoC entra debaixo de %s, mas o nome não denuncia dublê: o portão 2 confere se o experimento mediu o alvo", ac.Classe)
		p.Detalhe["entra_sob_a_acusada"] = recebe
	case len(assumidos) > 0:
		p.Estado = PortaoReprovado
		p.Veredito = NaoMedido
		p.PorQue = fmt.Sprintf("o experimento não mediu o alvo: %s recebe um substituto declarado no próprio PoC", ac.Classe)
		p.Detalhe["entra_sob_a_acusada"] = assumidos
		p.Detalhe["avisou_na_saida"] = avisou
		p.Detalhe["como_resolver"] = "refazer o PoC com o componente real (ou o lab sob medida), sem dublê debaixo do código acusado"
	case len(dubles) > 0 && avisou:
		p.Estado = PortaoIndicio
		p.PorQue = "o PoC declara dublê e a saída menciona substituto, mas o dublê não entra debaixo da classe acusada"
	case len(declaradas) > 0:
		p.Estado = PortaoPassou
		p.PorQue = "o PoC declara classes que fazem o papel da aplicação, e nenhuma entra debaixo de " + ac.Classe
	default:
		p.Estado = PortaoPassou
		p.PorQue = "o PoC não declara classe nenhuma"
	}
	return p
}

// ---------- Portão 1: ineditismo ao vivo ----------

// Estados de uma checagem de ineditismo.
const (
	ChecagemAchou        = "achou"
	ChecagemIndicio      = "indicio"
	ChecagemNaoAchou     = "nao_achou"
	ChecagemIndisponivel = "indisponivel"
)

// Checagem de uma fonte (git, changelog, GHSA, issues, NVD...).
type Checagem struct {
	Nome     string         `json:"nome"`
	Viva     bool           `json:"viva"` // consulta de rede (não o clone local)
	Estado   string         `json:"estado"`
	Fonte    string         `json:"fonte,omitempty"`
	PorQue   string         `json:"por_que,omitempty"`
	Ressalva string         `json:"ressalva,omitempty"`
	Detalhe  map[string]any `json:"detalhe,omitempty"`
}

// AgregarIneditismo agrega as checagens na ordem em que rodaram: só prova ("achou")
// interrompe; indício não.
//
// Divergência DELIBERADA do antigo (regra "indisponível ≠ reprovado" levada a sério): lá, com
// a rede caída o portão "passava" e o item podia virar CVE_CANDIDATA sem nenhuma consulta viva.
// Aqui, se NENHUMA checagem viva rodou, o portão fica indisponível. Com ao menos uma viva, o
// comportamento é o do antigo (passou com o que faltou registrado na ressalva).
func AgregarIneditismo(checagens []Checagem, ressalvaAlcance string) Portao {
	p := Portao{Portao: PortaoIneditismo, Detalhe: map[string]any{}}
	estados := map[string]string{}
	var incompleto []string
	var indicios []map[string]string
	vivasRodaram := 0
	for _, c := range checagens {
		estados[c.Nome] = c.Estado
		if c.Estado == ChecagemAchou {
			p.Estado = PortaoReprovado
			p.Veredito = Conhecida
			p.PorQue = c.PorQue
			p.Detalhe["fonte"] = c.Fonte
			p.Detalhe["decisao"] = c.Detalhe
			p.Detalhe["checagens"] = estados
			return p
		}
		if c.Estado == ChecagemIndisponivel {
			incompleto = append(incompleto, c.Nome)
		} else if c.Viva {
			vivasRodaram++
		}
		if c.Estado == ChecagemIndicio {
			indicios = append(indicios, map[string]string{"fonte": c.Fonte, "por_que": c.PorQue, "ressalva": c.Ressalva})
		}
	}
	p.Detalhe["checagens"] = estados
	p.Detalhe["incompleto"] = incompleto
	p.Detalhe["indicios"] = indicios
	if vivasRodaram == 0 {
		p.Estado = PortaoIndisponivel
		p.PorQue = "nenhuma consulta viva de ineditismo rodou (rede ou fontes fora): ineditismo não medido"
		return p
	}
	p.Estado = PortaoPassou
	p.PorQue = "nenhuma das checagens que rodaram encontrou registro deste ponto"
	var r strings.Builder
	if len(incompleto) > 0 {
		r.WriteString("`inédito` com checagem faltando NÃO é ineditismo provado: " + strings.Join(incompleto, ", ") + " não rodou. ")
	}
	if len(indicios) > 0 {
		fmt.Fprintf(&r, "%d indício(s) de que o assunto já foi tocado no projeto. ", len(indicios))
	}
	r.WriteString(ressalvaAlcance)
	p.Ressalva = Strip(r.String())
	return p
}

// ---------- Portão 2: modelo de ameaça do fornecedor ----------

// VereditosAmeaca aceitos do LLM.
var VereditosAmeaca = map[string]bool{"cve_candidata": true, "nao_e_cve": true, "duvida": true}

// ConverterAmeaca transforma a resposta do papel "ameaca" em portão, por tabela:
// experimento_mede_o_alegado === false → NAO_MEDIDO; nao_e_cve → NAO_E_CVE; duvida → indício;
// cve_candidata → passou. ok=false: veredito fora do vocabulário (o papel conta como falha).
func ConverterAmeaca(d map[string]any, nivel string) (Portao, bool) {
	v := strings.ToLower(Strip(fmt.Sprint(valorOu(d["veredito"], ""))))
	if !VereditosAmeaca[v] {
		return Portao{}, false
	}
	p := Portao{Portao: PortaoModeloDeAmeaca, Detalhe: map[string]any{"nivel": nivel, "veredito_do_portao": v}}
	for _, k := range []string{"experimento_mede_o_alegado", "por_que_experimento", "uso_documentado", "precisa_de_uso_indevido", "severidade_estimada", "o_que_falta_para_reportar"} {
		if x, ok := d[k]; ok {
			p.Detalhe[k] = x
		}
	}
	porQue := fmt.Sprint(valorOu(d["por_que"], ""))
	if b, ok := d["experimento_mede_o_alegado"].(bool); ok && !b {
		p.Estado = PortaoReprovado
		p.Veredito = NaoMedido
		p.PorQue = "o portão 2 leu o PoC e concluiu que ele não mede o que a hipótese alega: " + Corte(fmt.Sprint(valorOu(d["por_que_experimento"], "")), 400)
	} else {
		switch v {
		case "nao_e_cve":
			p.Estado = PortaoReprovado
			p.Veredito = NaoECVE
		case "duvida":
			p.Estado = PortaoIndicio
		default:
			p.Estado = PortaoPassou
		}
		p.PorQue = porQue
	}
	switch nivel {
	case "fraco":
		p.Ressalva = "portão FRACO: rodou na mesma casa de quem levantou a hipótese (outro modelo)"
	case "invalido":
		p.Ressalva = "portão INVÁLIDO: o mesmo modelo que levantou a hipótese julgou o achado"
	case "ultimo_recurso":
		p.Ressalva = "portão em ÚLTIMO RECURSO: o papel do modelo de ameaça falhou e o refutador respondeu no lugar"
	}
	return p, true
}

func valorOu(v any, padrao any) any {
	if v == nil {
		return padrao
	}
	return v
}

// AmeacaIndisponivel quando nenhum papel respondeu dentro do contrato.
func AmeacaIndisponivel(erros []string) Portao {
	if len(erros) > 3 {
		erros = erros[:3]
	}
	return Portao{Portao: PortaoModeloDeAmeaca, Estado: PortaoIndisponivel,
		PorQue: "nenhum papel respondeu: " + strings.Join(erros, " | ")}
}
