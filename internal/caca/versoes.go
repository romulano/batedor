package caca

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"batedor/internal/acoplador"
	"batedor/internal/mapa"
)

// AlvoVersao: uma versão que a rodada pode caçar.
type AlvoVersao struct {
	Versao         string `json:"versao"`
	Runtime        string `json:"runtime,omitempty"`
	SegurancaAte   string `json:"seguranca_ate,omitempty"`
	DiasRestantes  int    `json:"dias_restantes,omitempty"`
	TagsNoClone    int    `json:"tags_no_clone"`
	TagMaisNova    string `json:"tag_mais_nova,omitempty"`
	OQueCacar      string `json:"o_que_cacar,omitempty"`
	PedidaPeloDono bool   `json:"pedida_pelo_dono,omitempty"`
}

// Versoes: ETAPA 1 — o que tem suporte de SEGURANÇA, pela tabela capturada no manifesto.
// Não adivinha: captura velha vira aviso, não palpite.
type Versoes struct {
	Politica      string         `json:"politica"`
	Fonte         string         `json:"fonte,omitempty"`
	CapturadoEm   string         `json:"capturado_em,omitempty"`
	Hoje          string         `json:"hoje"`
	IdadeDias     int            `json:"idade_da_captura_em_dias,omitempty"`
	Envelhecida   bool           `json:"captura_envelhecida"`
	OrdemDeCaca   []string       `json:"ordem_de_caca"`
	Alvos         []AlvoVersao   `json:"alvos"`
	ForaDeSuporte []ForaSuporte  `json:"fora_de_suporte,omitempty"`
	SemDataExata  []SemDataExata `json:"sem_data_exata,omitempty"`
}

type ForaSuporte struct {
	Versao       string `json:"versao"`
	VenceuHaDias int    `json:"venceu_ha_dias"`
}

type SemDataExata struct {
	Versao string `json:"versao"`
	Ate    string `json:"seguranca_ate"`
}

// tagsEstaveis: as tags que casam com versoes.tag, em ordem de versão.
func tagsEstaveis(m *acoplador.Manifesto, tags []string) []string {
	rx, err := regexp.Compile(m.Versoes.Tag)
	if err != nil {
		return nil
	}
	var out []string
	for _, t := range tags {
		if rx.MatchString(t) {
			out = append(out, t)
		}
	}
	mapa.OrdenarTags(out)
	return out
}

func majorDe(m *acoplador.Manifesto, tag string) string {
	v := strings.TrimPrefix(tag, m.Corpus.PrefixoDaTag())
	return strings.SplitN(v, ".", 2)[0]
}

// VersoesSuportadas aplica a política do manifesto às tags do clone.
func VersoesSuportadas(m *acoplador.Manifesto, tags []string, hoje time.Time) Versoes {
	hoje = time.Date(hoje.Year(), hoje.Month(), hoje.Day(), 0, 0, 0, 0, time.UTC)
	v := Versoes{Politica: m.Versoes.Politica, Hoje: hoje.Format("2006-01-02"), OrdemDeCaca: []string{}, Alvos: []AlvoVersao{}}
	est := tagsEstaveis(m, tags)
	if m.Versoes.Politica != "majors_com_suporte" || m.Versoes.Suporte == nil {
		// ultima_estavel: a mais nova que casa com a regex
		if len(est) > 0 {
			t := est[len(est)-1]
			v.Alvos = append(v.Alvos, AlvoVersao{Versao: majorDe(m, t), TagsNoClone: len(est), TagMaisNova: t, OQueCacar: t})
			v.OrdemDeCaca = append(v.OrdemDeCaca, majorDe(m, t))
		}
		return v
	}
	s := m.Versoes.Suporte
	v.Fonte, v.CapturadoEm = s.Fonte, s.CapturadoEm
	if c, err := time.Parse("2006-01-02", s.CapturadoEm); err == nil {
		v.IdadeDias = int(hoje.Sub(c).Hours() / 24)
		lim := s.EnvelheceEmDias
		if lim <= 0 {
			lim = 90
		}
		v.Envelhecida = v.IdadeDias > lim
	}
	porMajor := map[string][]string{}
	for _, t := range est {
		porMajor[majorDe(m, t)] = append(porMajor[majorDe(m, t)], t)
	}
	type sup struct {
		l    acoplador.LinhaSuporte
		dias int
	}
	var sups []sup
	for _, l := range s.Tabela {
		f, err := time.Parse("2006-01-02", strings.TrimSpace(l.SegurancaAte))
		switch {
		case err != nil:
			v.SemDataExata = append(v.SemDataExata, SemDataExata{l.Versao, l.SegurancaAte})
		case !f.Before(hoje):
			sups = append(sups, sup{l, int(f.Sub(hoje).Hours() / 24)})
		default:
			v.ForaDeSuporte = append(v.ForaDeSuporte, ForaSuporte{l.Versao, int(hoje.Sub(f).Hours() / 24)})
		}
	}
	num := func(s string) float64 { f, _ := strconv.ParseFloat(s, 64); return f }
	sort.SliceStable(sups, func(i, j int) bool { return num(sups[i].l.Versao) < num(sups[j].l.Versao) })
	for _, x := range sups {
		a := AlvoVersao{Versao: x.l.Versao, Runtime: x.l.RuntimeExigido(), SegurancaAte: x.l.SegurancaAte, DiasRestantes: x.dias}
		ts := porMajor[x.l.Versao]
		a.TagsNoClone = len(ts)
		if len(ts) > 0 {
			a.TagMaisNova, a.OQueCacar = ts[len(ts)-1], ts[len(ts)-1]
		}
		v.Alvos = append(v.Alvos, a)
		v.OrdemDeCaca = append(v.OrdemDeCaca, x.l.Versao)
	}
	return v
}

// EscolherAlvos: qual versão caçar (decisão do dono em 24/11/2026).
//
//	nada                 → a mais recente da major mais nova ainda suportada
//	"12.2.1"             → exatamente essa tag, se existir no clone
//	"12"                 → a mais recente daquela major
//	desde_a_mais_antiga  → todas as suportadas, da mais antiga para a mais nova
//
// Versão fora do suporte de segurança é recusada: falha nela não vira CVE, vira "atualize".
func EscolherAlvos(m *acoplador.Manifesto, v Versoes, tags []string, pedido string, desdeAMaisAntiga bool) (string, []AlvoVersao, error) {
	var alvos []AlvoVersao
	for _, a := range v.Alvos {
		if a.OQueCacar != "" {
			alvos = append(alvos, a)
		}
	}
	if pedido == "" {
		if len(alvos) == 0 {
			return "", nil, fmt.Errorf("nenhuma versão com suporte de segurança tem tag no clone")
		}
		if desdeAMaisAntiga {
			return "todas as suportadas, da mais antiga", alvos, nil
		}
		a := alvos[len(alvos)-1]
		return "padrão: a mais recente (" + a.OQueCacar + ")", []AlvoVersao{a}, nil
	}
	pref := m.Corpus.PrefixoDaTag()
	pedido = strings.TrimPrefix(strings.TrimPrefix(pedido, pref), "v")
	major := strings.SplitN(pedido, ".", 2)[0]
	var base *AlvoVersao
	for i := range v.Alvos {
		if v.Alvos[i].Versao == major {
			base = &v.Alvos[i]
		}
	}
	if base == nil {
		var sup []string
		for _, a := range v.Alvos {
			sup = append(sup, a.Versao)
		}
		return "", nil, fmt.Errorf("a major %s não está na lista de suportadas (%s): falha em versão sem suporte de segurança não vira CVE, vira recomendação de atualizar",
			major, strings.Join(sup, ", "))
	}
	if !strings.Contains(pedido, ".") {
		if base.OQueCacar == "" {
			return "", nil, fmt.Errorf("a major %s não tem tag no clone", major)
		}
		return "a mais recente da major " + major + " (" + base.OQueCacar + ")", []AlvoVersao{*base}, nil
	}
	tag := pref + pedido
	achou := false
	var daMajor []string
	for _, t := range tagsEstaveis(m, tags) {
		if t == tag {
			achou = true
		}
		if majorDe(m, t) == major {
			daMajor = append(daMajor, t)
		}
	}
	if !achou {
		if len(daMajor) > 5 {
			daMajor = daMajor[len(daMajor)-5:]
		}
		return "", nil, fmt.Errorf("a tag %s não existe no clone (últimas desta major: %s)", tag, strings.Join(daMajor, ", "))
	}
	a := *base
	a.OQueCacar, a.PedidaPeloDono = tag, true
	return "tag exata pedida pelo dono (" + tag + ")", []AlvoVersao{a}, nil
}
