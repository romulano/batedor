package lab

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"batedor/internal/acoplador"
)

// ItemVersao: nome e versão (de serviço ou pacote).
type ItemVersao struct {
	Nome   string `json:"nome"`
	Versao string `json:"versao"`
}

// HTTP: servidor do lab com N processos.
type HTTP struct {
	Workers int `json:"workers"`
}

// Spec é o pedido de lab sob medida JÁ aceito pelo código (e, depois, cortado pelo juiz).
type Spec struct {
	Servicos  []ItemVersao `json:"servicos"`
	Extensoes []string     `json:"extensoes"`
	Pacotes   []ItemVersao `json:"pacotes"`
	HTTP      *HTTP        `json:"http,omitempty"`
}

// Resumo: uma linha curta, para log e verificação ("serviços redis:7-alpine; extensões redis; …").
func (s *Spec) Resumo() string {
	if s == nil || s.Vazia() {
		return "lab padrão"
	}
	var p []string
	lista := func(rot string, it []ItemVersao) {
		if len(it) == 0 {
			return
		}
		var x []string
		for _, i := range it {
			x = append(x, i.Nome+":"+i.Versao)
		}
		p = append(p, rot+" "+strings.Join(x, ", "))
	}
	lista("serviços", s.Servicos)
	if len(s.Extensoes) > 0 {
		p = append(p, "extensões "+strings.Join(s.Extensoes, ", "))
	}
	lista("pacotes", s.Pacotes)
	if s.HTTP != nil {
		p = append(p, fmt.Sprintf("http %d workers", s.HTTP.Workers))
	}
	return strings.Join(p, "; ")
}

// Vazia: nada a montar (o PoC roda no lab padrão).
func (s *Spec) Vazia() bool {
	return s == nil || (len(s.Servicos) == 0 && len(s.Extensoes) == 0 && len(s.Pacotes) == 0 && s.HTTP == nil)
}

// Recusa registra o que saiu do pedido e por quê.
type Recusa struct {
	Item   string `json:"item"`
	Motivo string `json:"motivo"`
}

type Normalizado struct {
	Aceito   *Spec    `json:"aceito"`
	Recusado []Recusa `json:"recusado"`
	Noop     []Recusa `json:"noop"`
}

// pares aceita {"redis": "7"} ou ["redis", {"nome": "redis", "versao": "7"}, "redis:7"].
func pares(v any) []ItemVersao {
	var out []ItemVersao
	str := func(x any) string {
		switch t := x.(type) {
		case string:
			return t
		case float64:
			return strconv.FormatFloat(t, 'f', -1, 64)
		case nil:
			return ""
		}
		return fmt.Sprint(x)
	}
	switch t := v.(type) {
	case map[string]any:
		var ks []string
		for k := range t {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		for _, k := range ks {
			out = append(out, ItemVersao{k, str(t[k])})
		}
	case []any:
		for _, x := range t {
			switch y := x.(type) {
			case map[string]any:
				nome := str(y["nome"])
				if nome == "" {
					nome = str(y["name"])
				}
				ver := ""
				for _, k := range []string{"versao", "version", "tag"} {
					if ver == "" {
						ver = str(y[k])
					}
				}
				out = append(out, ItemVersao{nome, ver})
			case string:
				if a, b, ok := strings.Cut(y, ":"); ok {
					out = append(out, ItemVersao{a, b})
				} else {
					out = append(out, ItemVersao{y, ""})
				}
			default:
				out = append(out, ItemVersao{str(y), ""})
			}
		}
	}
	return out
}

// NormVersao: "v1.2-beta" → "1.2.0.0" (compara versões de pacote ignorando prefixo e sufixo).
func NormVersao(v string) string {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	v, _, _ = strings.Cut(v, "-")
	p := strings.Split(v, ".")
	for len(p) < 4 {
		p = append(p, "0")
	}
	return strings.Join(p[:4], ".")
}

func contem(l []string, v string) bool {
	for _, x := range l {
		if x == v {
			return true
		}
	}
	return false
}

// chavesDeVersaoProibida: pedido para trocar o runtime ou o próprio alvo.
func chaveProibida(k string, m *acoplador.Manifesto) bool {
	k = strings.ToLower(k)
	if k == m.Nome || k == m.Linguagem || k == "runtime" || k == "framework" || k == m.Repositorio.Nome {
		return true
	}
	return strings.Contains(k, "versao") || strings.Contains(k, "version")
}

// Normalizar transforma o pedido do modelo na especificação que o código aceita. Tudo que sai fica
// registrado. `instalados` = o que o lab da tag já traz (nome → versão).
func Normalizar(pedido any, m *acoplador.Manifesto, instalados map[string]string, temServidor bool) Normalizado {
	out := Normalizado{Recusado: []Recusa{}, Noop: []Recusa{}}
	l := m.Lab
	ped, ok := pedido.(map[string]any)
	if !ok || l == nil {
		out.Recusado = append(out.Recusado, Recusa{"lab", "pedido não é objeto (ou o acoplador não tem lab)"})
		return out
	}
	intocavel := l.IntocaveisTexto
	if intocavel == "" {
		intocavel = "o runtime e o alvo são os da rodada e não mudam"
	}
	var ks []string
	for k := range ped {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	for _, k := range ks {
		if chaveProibida(k, m) {
			out.Recusado = append(out.Recusado, Recusa{k, intocavel})
		}
	}
	spec := &Spec{Servicos: []ItemVersao{}, Extensoes: []string{}, Pacotes: []ItemVersao{}}

	maxServ := l.MaxServicos
	if maxServ <= 0 {
		maxServ = 3
	}
	for _, p := range pares(ped["servicos"]) {
		nome := strings.ToLower(strings.TrimSpace(p.Nome))
		c, noCatalogo := Catalogo[nome]
		switch {
		case nome == m.Nome || nome == m.Linguagem || nome == "app" || nome == "runtime":
			out.Recusado = append(out.Recusado, Recusa{"servico:" + nome, "o runtime e o alvo são os da rodada; servidor HTTP se pede em `http`"})
		case !noCatalogo || !contem(l.Servicos, nome):
			out.Recusado = append(out.Recusado, Recusa{"servico:" + nome, "fora do catálogo"})
		case len(spec.Servicos) >= maxServ:
			out.Recusado = append(out.Recusado, Recusa{"servico:" + nome, fmt.Sprintf("mais de %d serviços", maxServ)})
		default:
			v := strings.TrimSpace(p.Versao)
			if v == "" || v == "latest" {
				v = c.Tag
			}
			if !regexp.MustCompile(`^(?:` + c.Rx + `)$`).MatchString(v) {
				out.Recusado = append(out.Recusado, Recusa{"servico:" + nome + ":" + v, fmt.Sprintf("versão fora do padrão aceito para %s (%s)", nome, c.Rx)})
			} else if !contemItem(spec.Servicos, nome) {
				spec.Servicos = append(spec.Servicos, ItemVersao{nome, v})
			}
		}
	}

	maxExt := l.MaxExtensoes
	if maxExt <= 0 {
		maxExt = 3
	}
	for _, p := range pares(ped["extensoes"]) {
		nome := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(p.Nome), "ext-"))
		_, ok := l.Extensoes[nome]
		switch {
		case !ok:
			out.Recusado = append(out.Recusado, Recusa{"extensao:" + nome, "fora do catálogo"})
		case len(spec.Extensoes) >= maxExt:
			out.Recusado = append(out.Recusado, Recusa{"extensao:" + nome, fmt.Sprintf("mais de %d extensões", maxExt)})
		default:
			if p.Versao != "" {
				out.Noop = append(out.Noop, Recusa{"extensao:" + nome + ":" + p.Versao,
					"a extensão vem compilada na imagem do acoplador, na versão do catálogo — pedido de versão ignorado"})
			}
			if !contem(spec.Extensoes, nome) {
				spec.Extensoes = append(spec.Extensoes, nome)
			}
		}
	}

	pedidos := pares(ped["pacotes"])
	if l.Pacotes != nil && l.Pacotes.Gerenciador != "" {
		pedidos = append(pedidos, pares(ped[l.Pacotes.Gerenciador])...)
	}
	if pk := l.Pacotes; pk != nil {
		rxNome := regexp.MustCompile(pk.Nome)
		rxVer := regexp.MustCompile(pk.Versao)
		rxInt := regexp.MustCompile(pk.Intocaveis)
		for _, p := range pedidos {
			nome := strings.ToLower(strings.TrimSpace(p.Nome))
			v := strings.TrimSpace(p.Versao)
			switch {
			case rxInt.MatchString(nome):
				out.Recusado = append(out.Recusado, Recusa{"pacote:" + nome, intocavel})
			case !rxNome.MatchString(nome):
				out.Recusado = append(out.Recusado, Recusa{"pacote:" + nome, "nome de pacote inválido"})
			case !rxVer.MatchString(v):
				q := v
				if q == "" {
					q = "?"
				}
				out.Recusado = append(out.Recusado, Recusa{"pacote:" + nome + ":" + q, "versão EXATA é obrigatória (ex.: 2.2.2) — o lab tem de ser reproduzível"})
			case instalados[nome] != "":
				if NormVersao(instalados[nome]) == NormVersao(v) {
					out.Noop = append(out.Noop, Recusa{"pacote:" + nome + ":" + v, "já vem com o alvo nesta versão"})
				} else {
					out.Recusado = append(out.Recusado, Recusa{"pacote:" + nome + ":" + v,
						fmt.Sprintf("o alvo já instala %s %s; trocar a versão mudaria o ambiente sob teste", nome, instalados[nome])})
				}
			case len(spec.Pacotes) >= pk.Max:
				out.Recusado = append(out.Recusado, Recusa{"pacote:" + nome, fmt.Sprintf("mais de %d pacotes", pk.Max)})
			case !contemItem(spec.Pacotes, nome):
				spec.Pacotes = append(spec.Pacotes, ItemVersao{nome, v})
			}
		}
	} else if len(pedidos) > 0 {
		out.Recusado = append(out.Recusado, Recusa{"pacotes", "este acoplador não instala pacotes extras"})
	}

	if h, ok := ped["http"]; ok && h != nil && h != false {
		w := 8
		switch t := h.(type) {
		case map[string]any:
			if x, ok := t["workers"].(float64); ok {
				w = int(x)
			} else if t["workers"] != nil {
				w = 0
			}
		case float64:
			w = int(t)
		case bool:
		default:
			w = 0
		}
		switch {
		case !m.Declara("servidor"):
			out.Recusado = append(out.Recusado, Recusa{"http", "este acoplador não sobe servidor HTTP"})
		case w < 1 || w > l.MaxWorkers:
			out.Recusado = append(out.Recusado, Recusa{"http", fmt.Sprintf("workers fora de 1–%d", l.MaxWorkers)})
		case !temServidor:
			out.Recusado = append(out.Recusado, Recusa{"http", "pediu servidor HTTP sem mandar o código do servidor"})
		default:
			spec.HTTP = &HTTP{Workers: w}
		}
	}
	if !spec.Vazia() {
		out.Aceito = spec
	}
	return out
}

func contemItem(l []ItemVersao, nome string) bool {
	for _, x := range l {
		if x.Nome == nome {
			return true
		}
	}
	return false
}

// Cortar aplica os cortes do juiz (`servico:redis`, `extensao:apcu`, `pacote:a/b`, `http`).
func Cortar(s *Spec, cortes []string) *Spec {
	if s == nil {
		return nil
	}
	n := &Spec{HTTP: s.HTTP, Extensoes: []string{}, Servicos: []ItemVersao{}, Pacotes: []ItemVersao{}}
	fora := map[string]bool{}
	for _, c := range cortes {
		c = strings.ToLower(strings.TrimSpace(c))
		if c == "http" {
			n.HTTP = nil
			continue
		}
		tipo, resto, _ := strings.Cut(c, ":")
		nome, _, _ := strings.Cut(resto, ":")
		if tipo != "servico" && tipo != "extensao" {
			tipo = "pacote" // "composer:<pacote>", "pip:<pacote>"…: o gerenciador do acoplador
		}
		fora[tipo+":"+nome] = true
	}
	for _, x := range s.Servicos {
		if !fora["servico:"+x.Nome] {
			n.Servicos = append(n.Servicos, x)
		}
	}
	for _, x := range s.Extensoes {
		if !fora["extensao:"+x] {
			n.Extensoes = append(n.Extensoes, x)
		}
	}
	for _, x := range s.Pacotes {
		if !fora["pacote:"+x.Nome] {
			n.Pacotes = append(n.Pacotes, x)
		}
	}
	if n.Vazia() {
		return nil
	}
	return n
}

// EnvDoPoC: o que o PoC (e o servidor) recebem no ambiente.
func EnvDoPoC(s *Spec, portaHTTP int) map[string]string {
	env := map[string]string{"LAB_SOB_MEDIDA": "1"}
	if s == nil {
		return env
	}
	for _, x := range s.Servicos {
		c := Catalogo[x.Nome]
		n := nomeEnv(x.Nome)
		env["LAB_"+n+"_HOST"] = x.Nome
		env["LAB_"+n+"_PORT"] = strconv.Itoa(c.Porta)
		for _, k := range c.ChavesPoC() {
			env["LAB_"+n+"_"+k] = c.PoC[k]
		}
	}
	if s.HTTP != nil {
		env["LAB_HTTP_URL"] = fmt.Sprintf("http://app:%d", portaHTTP)
	}
	return env
}

func envLista(env map[string]string) []string {
	var out []string
	for k, v := range env {
		out = append(out, k+"="+v)
	}
	sort.Strings(out)
	return out
}

// Descricao: o ambiente, em texto, para quem escreve código contra ele (comprovador, reprodutor).
func Descricao(s *Spec, tag string, m *acoplador.Manifesto) string {
	l := m.Lab
	rt := "o runtime do acoplador"
	if l != nil && l.Runtime != "" {
		rt = l.Runtime
	}
	if s.Vazia() {
		return fmt.Sprintf("(lab padrão: %s e %s %s em /app, sem rede)", rt, m.Titulo, tag)
	}
	var b []string
	b = append(b, fmt.Sprintf("- runtime e alvo: os da rodada (%s; %s %s em /app) — não mudam", rt, m.Titulo, tag))
	for _, x := range s.Servicos {
		c := Catalogo[x.Nome]
		var cred []string
		for _, k := range c.ChavesPoC() {
			cred = append(cred, strings.ToLower(k)+"="+c.PoC[k])
		}
		linha := fmt.Sprintf("- serviço %s `%s` em %s:%d", x.Nome, c.ImagemCompleta(x.Versao), x.Nome, c.Porta)
		if len(cred) > 0 {
			linha += " (" + strings.Join(cred, ", ") + ")"
		}
		b = append(b, linha)
	}
	for _, e := range s.Extensoes {
		b = append(b, "- extensão "+e+": "+l.Extensoes[e])
	}
	for _, p := range s.Pacotes {
		b = append(b, fmt.Sprintf("- pacote %s %s — autoload já carregado", p.Nome, p.Versao))
	}
	if s.HTTP != nil {
		b = append(b, fmt.Sprintf("- servidor HTTP com %d workers em http://app:%d, servindo o código do servidor", s.HTTP.Workers, l.PortaHTTP))
	}
	var ks []string
	for k := range EnvDoPoC(s, l.PortaHTTP) {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	b = append(b, "- variáveis no ambiente: "+strings.Join(ks, ", "))
	b = append(b, "- rede só entre os containers do lab: nada de internet")
	return strings.Join(b, "\n")
}

// CatalogoTexto: o que a hipótese pode pedir (vai para o prompt do comprovador).
func CatalogoTexto(m *acoplador.Manifesto) string {
	l := m.Lab
	if l == nil {
		return "(este acoplador não tem lab sob medida)"
	}
	b := []string{"  serviços (versão = tag da imagem oficial):"}
	for _, n := range l.Servicos {
		if c, ok := Catalogo[n]; ok {
			b = append(b, fmt.Sprintf("    - %s: %s — padrão `%s`, host `%s`, porta %d", n, c.Descricao, c.Tag, n, c.Porta))
		}
	}
	if len(l.Extensoes) > 0 {
		b = append(b, "  extensões:")
		var ks []string
		for k := range l.Extensoes {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		for _, k := range ks {
			b = append(b, "    - "+k+": "+l.Extensoes[k])
		}
	}
	if p := l.Pacotes; p != nil && p.Max > 0 {
		b = append(b, fmt.Sprintf("  %s: até %d pacotes, cada um com VERSÃO EXATA (ex.: \"2.2.2\")", p.Gerenciador, p.Max))
	}
	if m.Declara("servidor") {
		b = append(b, fmt.Sprintf("  http: servidor com 1–%d workers em http://app:%d, servindo o seu código de servidor", l.MaxWorkers, l.PortaHTTP))
	}
	return strings.Join(b, "\n")
}
