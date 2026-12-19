package acoplador

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// RegraPrompt: o que um bloco de prompt do acoplador pode e deve conter. Os nomes entre {{ }} são
// preenchidos pelo Batedor; os campos são os do JSON que o Batedor LÊ da resposta — prompt que
// não os pede produz resposta que o programa não entende.
type RegraPrompt struct {
	Exige  []string // marcadores {{...}} obrigatórios
	Pode   []string // marcadores {{...}} opcionais
	Campos []string // textos que o bloco tem de conter (campos do JSON de resposta, tokens)
	Grupo  string   // blocos do mesmo grupo vêm juntos ou não vêm
}

// Marcadores do protocolo de execução (o comprovador TEM de pedi-los; ver nucleo.LerMarcadores).
var MarcadoresDoPoC = []string{"EXECUCAO_NONCE:", "CONTROLE_POSITIVO_OK:", "EFEITO_OBSERVADO:", "CONTROLE_NEGATIVO_QUIETO:", "ERRO_HARNESS:"}

var camposHipotese = []string{`"hipoteses"`, `"onde"`, `"classe"`, `"entrada"`, `"mecanismo"`, `"efeito"`, `"precondicao"`, `"como_testar"`}

// PromptsConhecidos: as chaves do campo `prompts` do manifesto. Grupo "base" é obrigatório para
// caçar; os outros ligam subetapas (cadeias, lab sob medida, conserto de PoC).
var PromptsConhecidos = map[string]RegraPrompt{
	"hipotese.sistema": {Campos: camposHipotese, Grupo: "base"},
	"hipotese.pedido": {Exige: []string{"codigo"}, Grupo: "base",
		Pode: []string{"versao", "tag", "parte", "arquivos", "vocabulario", "conhecidas", "tentado", "mapa"}},
	"revisor.sistema":    {Campos: []string{`"segue"`, `"por_que"`}, Grupo: "base"},
	"revisor.pedido":     {Exige: []string{"hipotese", "codigo"}, Pode: []string{"conhecidas"}, Grupo: "base"},
	"comprovador.pedido": {Exige: []string{"hipotese", "nonce", "codigo"}, Grupo: "base"},
	// comprovador.sistema: além dos marcadores, o campo do código (lab.linguagem_poc) — conferido
	// em ValidarPrompts, que conhece o manifesto.
	"comprovador.sistema": {Exige: []string{"nonce"}, Campos: MarcadoresDoPoC, Grupo: "base"},
	"refutador.sistema":   {Campos: []string{`"derrubou"`, `"como"`, `"ancora"`, `"por_que"`}, Grupo: "base"},
	"refutador.pedido":    {Exige: []string{"hipotese", "codigo"}, Pode: []string{"conhecidas"}, Grupo: "base"},

	"hipotese_cadeia.sistema": {Campos: camposHipotese, Grupo: "cadeia"},
	"hipotese_cadeia.pedido": {Exige: []string{"codigo", "elos"}, Grupo: "cadeia",
		Pode: []string{"versao", "tag", "id", "resumo", "conhecidas", "tentado", "mapa"}},

	"comprovador.sob_medida": {Exige: []string{"catalogo"}, Pode: []string{"tag"}, Grupo: "sob_medida"},
	"juiz_lab.sistema":       {Campos: []string{`"aprova"`, `"cortar"`, `"por_que"`}, Grupo: "sob_medida"},
	"juiz_lab.pedido":        {Exige: []string{"hipotese", "pedido", "poc"}, Pode: []string{"por_que", "servidor"}, Grupo: "sob_medida"},

	// etapa 8, portão 2 (modelo de ameaça do fornecedor)
	"ameaca.sistema": {Grupo: "comprovacao", Campos: []string{`"experimento_mede_o_alegado"`, `"veredito"`, `"cve_candidata"`,
		`"nao_e_cve"`, `"duvida"`, `"uso_documentado"`, `"severidade_estimada"`, `"por_que"`}},
	"ameaca.pedido": {Exige: []string{"hipotese", "poc", "saida"}, Pode: []string{"tag", "parte", "alerta"}, Grupo: "comprovacao"},
	"ameaca.alerta": {Exige: []string{"por_que"}, Pode: []string{"classes"}, Grupo: "comprovacao"},

	// etapa 9 (roteiro de reprodução conferido por execução). reprodutor.sistema também pede o
	// campo do código (lab.linguagem_poc), conferido em CarregarPrompts.
	"reprodutor.sistema": {Exige: []string{"nonce"}, Grupo: "reproducao",
		Campos: []string{`"passos"`, "EXECUCAO_NONCE:", "CONTROLE_POSITIVO_OK:", "EFEITO_OBSERVADO:", "ERRO_HARNESS:"}},
	"reprodutor.pedido":   {Exige: []string{"hipotese", "nonce", "poc"}, Pode: []string{"tag", "decisao", "saida", "ambiente"}, Grupo: "reproducao"},
	"reprodutor.ambiente": {Exige: []string{"descricao"}, Pode: []string{"servidor", "tag"}, Grupo: "reproducao"},

	"conserto.sistema": {Pode: []string{"tag"}, Grupo: "conserto"},
	"conserto.pedido": {Exige: []string{"hipotese", "nonce", "poc", "saida", "codigo"}, Pode: []string{"n", "motivo", "lab"},
		Grupo: "conserto"},
}

var reMarcadorPrompt = regexp.MustCompile(`\{\{([^{}]*)\}\}`)

// MarcadoresDe lista os {{nomes}} de um bloco, na ordem em que aparecem, sem repetir.
func MarcadoresDe(texto string) []string {
	var out []string
	visto := map[string]bool{}
	for _, m := range reMarcadorPrompt.FindAllStringSubmatch(texto, -1) {
		if !visto[m[1]] {
			visto[m[1]] = true
			out = append(out, m[1])
		}
	}
	return out
}

// GruposDePrompt devolve os grupos completos que o manifesto declara.
func (m *Manifesto) GruposDePrompt() map[string]bool {
	tem := map[string]int{}
	total := map[string]int{}
	for k, r := range PromptsConhecidos {
		total[r.Grupo]++
		if _, ok := m.Prompts[k]; ok {
			tem[r.Grupo]++
		}
	}
	out := map[string]bool{}
	for g, n := range total {
		if tem[g] == n {
			out[g] = true
		}
	}
	return out
}

// validarPromptsDoManifesto: chaves conhecidas, caminhos seguros e grupos inteiros.
func validarPromptsDoManifesto(m *Manifesto, falha func(string, ...any)) {
	if len(m.Prompts) == 0 {
		return
	}
	tem := map[string]int{}
	total := map[string]int{}
	for k, r := range PromptsConhecidos {
		total[r.Grupo]++
		if _, ok := m.Prompts[k]; ok {
			tem[r.Grupo]++
		}
	}
	var ks []string
	for k := range m.Prompts {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	for _, k := range ks {
		if _, ok := PromptsConhecidos[k]; !ok {
			falha("prompts.%s: chave desconhecida", k)
			continue
		}
		if !CaminhoRelativoSeguro(m.Prompts[k]) {
			falha("prompts.%s: caminho inseguro %q", k, m.Prompts[k])
		}
	}
	var gs []string
	for g := range total {
		gs = append(gs, g)
	}
	sort.Strings(gs)
	for _, g := range gs {
		if tem[g] > 0 && tem[g] < total[g] {
			var faltam []string
			for k, r := range PromptsConhecidos {
				if _, ok := m.Prompts[k]; r.Grupo == g && !ok {
					faltam = append(faltam, k)
				}
			}
			sort.Strings(faltam)
			falha("prompts: o grupo %q está incompleto (faltam %s)", g, strings.Join(faltam, ", "))
		}
	}
	if tem["base"] > 0 && (m.Lab == nil || !m.Declara("executar")) {
		falha("prompts: caçar exige o lab (preparar-lab e executar)")
	}
	if (tem["comprovacao"] > 0 || tem["reproducao"] > 0) && tem["base"] == 0 {
		falha("prompts: comprovação e reprodução exigem o grupo base (sem caça não há o que comprovar)")
	}
	if tem["sob_medida"] > 0 && m.Lab != nil && len(m.Lab.Servicos) == 0 && len(m.Lab.Extensoes) == 0 && m.Lab.Pacotes == nil && !m.Declara("servidor") {
		falha("prompts: o grupo sob_medida não tem o que oferecer (lab sem serviços, extensões, pacotes ou servidor)")
	}
}

// Prompts carregados da saída do autoteste ($DADOS/acopladores/<id>/autoteste/prompts).
type Prompts struct {
	Textos map[string]string
	Grupos map[string]bool
}

// Tem diz se o bloco existe.
func (p *Prompts) Tem(chave string) bool { _, ok := p.Textos[chave]; return ok }

// Montar preenche os {{marcadores}} do bloco. Marcador sem valor é erro (nunca vai ao modelo um
// "{{codigo}}" literal); valor extra é ignorado.
func (p *Prompts) Montar(chave string, vars map[string]string) (string, error) {
	t, ok := p.Textos[chave]
	if !ok {
		return "", fmt.Errorf("o acoplador não tem o prompt %s", chave)
	}
	var falta []string
	out := reMarcadorPrompt.ReplaceAllStringFunc(t, func(s string) string {
		nome := s[2 : len(s)-2]
		v, ok := vars[nome]
		if !ok {
			falta = append(falta, nome)
			return s
		}
		return v
	})
	if len(falta) > 0 {
		return "", fmt.Errorf("prompt %s: sem valor para %s", chave, strings.Join(falta, ", "))
	}
	return out, nil
}

// CarregarPrompts lê e valida os blocos que o autoteste copiou. Devolve TODOS os problemas.
func CarregarPrompts(dir string, m *Manifesto) (*Prompts, []string) {
	p := &Prompts{Textos: map[string]string{}, Grupos: m.GruposDePrompt()}
	var erros []string
	var ks []string
	for k := range m.Prompts {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	for _, k := range ks {
		r, ok := PromptsConhecidos[k]
		if !ok {
			erros = append(erros, k+": chave desconhecida")
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, k+".txt"))
		if err != nil {
			erros = append(erros, k+": não foi copiado pelo autoteste")
			continue
		}
		t := string(b)
		if strings.TrimSpace(t) == "" {
			erros = append(erros, k+": vazio")
			continue
		}
		permitidos := map[string]bool{}
		for _, x := range append(append([]string{}, r.Exige...), r.Pode...) {
			permitidos[x] = true
		}
		achados := map[string]bool{}
		for _, x := range MarcadoresDe(t) {
			achados[x] = true
			if !permitidos[x] {
				erros = append(erros, fmt.Sprintf("%s: marcador {{%s}} desconhecido", k, x))
			}
		}
		for _, x := range r.Exige {
			if !achados[x] {
				erros = append(erros, fmt.Sprintf("%s: falta o marcador {{%s}}", k, x))
			}
		}
		campos := append([]string{}, r.Campos...)
		if (k == "comprovador.sistema" || k == "reprodutor.sistema") && m.Lab != nil {
			campos = append(campos, `"`+m.Lab.LinguagemPoC+`"`)
		}
		for _, c := range campos {
			if !strings.Contains(t, c) {
				erros = append(erros, fmt.Sprintf("%s: não pede %s", k, c))
			}
		}
		p.Textos[k] = t
	}
	return p, erros
}
