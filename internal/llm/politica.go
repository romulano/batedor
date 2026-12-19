package llm

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Níveis de peso de modelo (regra 1.2). "fraco" NÃO é nível: é grau de separação.
const (
	NivelForte       = "forte"
	NivelAlternativo = "alternativo"
	NivelSimples     = "simples"
)

var niveis = []string{NivelForte, NivelAlternativo, NivelSimples}

// reserva: dentro da mesma casa, que pesos servem de reserva para cada nível.
// "simples" nunca sobe para forte por reserva: troca-se de casa.
var reserva = map[string][]string{
	NivelForte:       {NivelForte, NivelAlternativo},
	NivelAlternativo: {NivelAlternativo, NivelForte},
	NivelSimples:     {NivelSimples},
}

var esforcos = map[string]bool{"": true, "low": true, "medium": true, "high": true, "xhigh": true, "max": true}

// EsforcosConhecidos: os valores de PapelCfg.Esforco, na ordem (vazio = o padrão do modelo).
var EsforcosConhecidos = []string{"low", "medium", "high", "xhigh", "max"}

// Casa é um conjunto de modelos servidos pelo alfred sob o mesmo dono (ex.: claude, gpt).
type Casa struct {
	Nome    string            `json:"nome"`
	Modelos map[string]string `json:"modelos"` // nível -> modelo
}

// PapelCfg é a configuração de uma etapa.
type PapelCfg struct {
	Nivel         string   `json:"nivel"`
	CasaPreferida string   `json:"casa_preferida,omitempty"` // regra 1.7: só muda a ORDEM
	Esforco       string   `json:"esforco,omitempty"`
	MaxTokens     int      `json:"max_tokens,omitempty"`
	JobSeconds    int      `json:"job_seconds,omitempty"`
	Fixos         []string `json:"fixos,omitempty"` // "casa/modelo" ou "modelo", em ordem
}

// Politica de roteamento: uma por instalação, editável no site, validada antes de salvar.
type Politica struct {
	Casas             []Casa              `json:"casas"`
	Modo              string              `json:"modo"` // sorteio | alternado | <casa>
	EsperaS           int                 `json:"espera_s"`
	MaxEsperas        int                 `json:"max_esperas"`
	MesmoModelo       bool                `json:"mesmo_modelo,omitempty"` // só política de um modelo só
	Semente           int64               `json:"semente,omitempty"`
	ReservaAutomatica bool                `json:"reserva_automatica"`
	MaxTentativas     int                 `json:"max_tentativas"` // repetições do mesmo modelo
	Concorrencia      int                 `json:"concorrencia"`
	Papeis            map[string]PapelCfg `json:"papeis"`
}

// Papéis do motor. A ordem é a das etapas.
var PapeisConhecidos = []string{"classificador", "hipotese", "revisor", "comprovador", "juiz_lab", "refutador", "ameaca", "reprodutor"}

// ModeloPadrao: o modelo que o dono escolheu para o Batedor (18/12/2026), servido pelo alfred
// através do OpenRouter. O prefixo "openrouter:" é como o alfred escolhe o provedor.
const ModeloPadrao = "openrouter:deepseek/deepseek-v4.1-flash-1017"

// PoliticaPadrao: política de UM modelo só (DeepSeek V4.1 Flash 1017 pelo OpenRouter), decisão do
// dono. Com um modelo só, quem valida é o mesmo modelo que levantou a hipótese: a regra 1.1 cai
// para "mesmo_modelo" e o laudo, o portão 2 e o export dizem isso em cada achado (separação
// INVÁLIDA). A política mista (Claude + GPT) continua em PoliticaMista, para quem quiser trocar
// pelo site.
func PoliticaPadrao() Politica {
	p := PoliticaMista()
	p.Casas = []Casa{{Nome: "openrouter", Modelos: map[string]string{
		NivelForte: ModeloPadrao, NivelAlternativo: ModeloPadrao, NivelSimples: ModeloPadrao}}}
	p.Modo = "openrouter"
	p.MesmoModelo = true
	for nome, c := range p.Papeis {
		c.CasaPreferida = ""
		p.Papeis[nome] = c
	}
	return p
}

// PoliticaMista reproduz o perfil "misto" do antigo (casas claude e gpt), com ticket em todo papel.
func PoliticaMista() Politica {
	return Politica{
		Casas: []Casa{
			{Nome: "claude", Modelos: map[string]string{NivelForte: "opus", NivelAlternativo: "fable", NivelSimples: "haiku"}},
			{Nome: "gpt", Modelos: map[string]string{NivelForte: "gpt-6.2-astra", NivelAlternativo: "gpt-6.2-sol", NivelSimples: "gpt-6-luna"}},
		},
		Modo:              "sorteio",
		EsperaS:           3600,
		MaxEsperas:        6,
		ReservaAutomatica: true,
		MaxTentativas:     3,
		Concorrencia:      6,
		Papeis: map[string]PapelCfg{
			"classificador": {Nivel: NivelSimples, CasaPreferida: "gpt", MaxTokens: 8192},
			"hipotese":      {Nivel: NivelForte, Esforco: "high", MaxTokens: 8192},
			"revisor":       {Nivel: NivelForte, Esforco: "medium", MaxTokens: 2048},
			"comprovador":   {Nivel: NivelForte, Esforco: "high", MaxTokens: 8192},
			"juiz_lab":      {Nivel: NivelAlternativo, CasaPreferida: "gpt", Esforco: "medium", MaxTokens: 2048},
			"refutador":     {Nivel: NivelForte, Esforco: "high", MaxTokens: 4096},
			"ameaca":        {Nivel: NivelForte, Esforco: "high", MaxTokens: 8192},
			"reprodutor":    {Nivel: NivelForte, Esforco: "high", MaxTokens: 16384},
		},
	}
}

var reNome = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,40}$`)

// Alvo é um par casa/modelo.
type Alvo struct {
	Casa   string `json:"casa"`
	Modelo string `json:"modelo"`
}

func (p *Politica) casa(nome string) *Casa {
	for i := range p.Casas {
		if p.Casas[i].Nome == nome {
			return &p.Casas[i]
		}
	}
	return nil
}

// modelosDistintos conta modelos diferentes em todas as casas.
func (p *Politica) modelosDistintos() int {
	vistos := map[string]bool{}
	for _, c := range p.Casas {
		for _, m := range c.Modelos {
			vistos[c.Nome+"/"+m] = true
		}
	}
	return len(vistos)
}

// resolverFixo transforma "casa/modelo" ou "modelo" num Alvo da política.
func (p *Politica) resolverFixo(s string) (Alvo, error) {
	s = strings.TrimSpace(s)
	if s == "" || strings.ContainsAny(s, " \t") {
		return Alvo{}, fmt.Errorf("modelo fixo inválido %q", s)
	}
	if casa, modelo, ok := strings.Cut(s, "/"); ok && p.casa(casa) != nil {
		return Alvo{Casa: casa, Modelo: modelo}, nil
	}
	var achou []Alvo
	for _, c := range p.Casas {
		for _, m := range c.Modelos {
			if m == s {
				achou = append(achou, Alvo{Casa: c.Nome, Modelo: m})
				break
			}
		}
	}
	switch len(achou) {
	case 0:
		return Alvo{}, fmt.Errorf("modelo %q não está em nenhuma casa: escreva casa/modelo", s)
	case 1:
		return achou[0], nil
	}
	return Alvo{}, fmt.Errorf("modelo %q está em mais de uma casa: escreva casa/modelo", s)
}

// Validar confere tudo antes de a política entrar em uso.
func (p *Politica) Validar() error {
	var erros []string
	add := func(f string, a ...any) { erros = append(erros, fmt.Sprintf(f, a...)) }
	if len(p.Casas) == 0 {
		add("nenhuma casa")
	}
	vistas := map[string]bool{}
	for _, c := range p.Casas {
		if !reNome.MatchString(c.Nome) {
			add("nome de casa inválido %q", c.Nome)
		}
		if vistas[c.Nome] {
			add("casa repetida %q", c.Nome)
		}
		vistas[c.Nome] = true
		if len(c.Modelos) == 0 {
			add("casa %q sem modelo", c.Nome)
		}
		for n, m := range c.Modelos {
			if _, ok := reserva[n]; !ok {
				add("casa %q: nível %q não existe (use forte, alternativo, simples)", c.Nome, n)
			}
			if strings.TrimSpace(m) == "" || strings.ContainsAny(m, " \t") {
				add("casa %q: modelo inválido %q", c.Nome, m)
			}
		}
	}
	if p.Modo != "sorteio" && p.Modo != "alternado" && p.casa(p.Modo) == nil {
		add("modo %q: use sorteio, alternado ou o nome de uma casa", p.Modo)
	}
	if p.EsperaS < 60 || p.EsperaS > 3600 {
		add("espera_s deve ficar entre 60 e 3600")
	}
	if p.MaxEsperas < 0 || p.MaxEsperas > 24 {
		add("max_esperas deve ficar entre 0 e 24")
	}
	if p.MaxTentativas < 0 || p.MaxTentativas > 10 {
		add("max_tentativas deve ficar entre 0 e 10")
	}
	if p.Concorrencia < 1 || p.Concorrencia > 32 {
		add("concorrencia deve ficar entre 1 e 32")
	}
	// Regra 1.1 não cai por configuração: o mesmo modelo só valida o próprio trabalho
	// quando a política tem um modelo só.
	if p.MesmoModelo && p.modelosDistintos() > 1 {
		add("mesmo_modelo só é permitido numa política de um modelo só (regra 1.1)")
	}
	nomes := make([]string, 0, len(p.Papeis))
	for nome := range p.Papeis {
		nomes = append(nomes, nome)
	}
	sort.Strings(nomes)
	for _, nome := range nomes {
		cfg := p.Papeis[nome]
		if _, ok := reserva[cfg.Nivel]; !ok {
			add("papel %s: nível %q não existe", nome, cfg.Nivel)
		}
		if cfg.CasaPreferida != "" && p.casa(cfg.CasaPreferida) == nil {
			add("papel %s: casa preferida %q não existe", nome, cfg.CasaPreferida)
		}
		if !esforcos[cfg.Esforco] {
			add("papel %s: esforço %q não existe (low, medium, high, xhigh, max)", nome, cfg.Esforco)
		}
		if cfg.MaxTokens < 0 || cfg.MaxTokens > 262144 {
			add("papel %s: max_tokens fora da faixa", nome)
		}
		if cfg.JobSeconds < 0 || cfg.JobSeconds > 3600 {
			add("papel %s: job_seconds fora da faixa (0..3600)", nome)
		}
		for _, f := range cfg.Fixos {
			if strings.EqualFold(strings.TrimSpace(f), "auto") {
				add("papel %s: 'auto' não entra em lista de modelos fixos", nome)
				continue
			}
			if _, err := p.resolverFixo(f); err != nil {
				add("papel %s: %v", nome, err)
			}
		}
	}
	for _, nome := range PapeisConhecidos {
		if _, ok := p.Papeis[nome]; !ok {
			add("falta o papel %s", nome)
		}
	}
	if len(erros) > 0 {
		return errors.New(strings.Join(erros, "; "))
	}
	return nil
}

// LerPolitica decodifica e valida.
func LerPolitica(dados []byte) (Politica, error) {
	var p Politica
	dec := json.NewDecoder(strings.NewReader(string(dados)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return p, fmt.Errorf("política: %w", err)
	}
	return p, p.Validar()
}

// NivelDeSeparacao entre autor e validador: forte (outra casa), fraco (mesma casa, outro
// modelo), invalido (mesmo modelo). Vazio quando não há autoria ou a resposta não foi roteada.
func NivelDeSeparacao(autor *Alvo, r *Resposta) string {
	if autor == nil || r == nil || r.Casa == "" {
		return ""
	}
	if r.Casa != autor.Casa {
		return "forte"
	}
	if r.ModeloPedido != autor.Modelo {
		return "fraco"
	}
	return "invalido"
}

// Autoria de uma resposta roteada (vai como "evitar" para quem valida).
func Autoria(r *Resposta) *Alvo {
	if r == nil || r.Casa == "" {
		return nil
	}
	m := r.ModeloPedido
	if m == "" {
		m = r.ModeloUsado
	}
	return &Alvo{Casa: r.Casa, Modelo: m}
}
