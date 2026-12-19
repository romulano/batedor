package nucleo

import (
	"regexp"
	"strconv"
	"strings"
)

// Níveis de severidade (triagem para o dono ler primeiro o que importa; não é CVSS).
const (
	Critico = "critico"
	Alto    = "alto"
	Medio   = "medio"
	Baixo   = "baixo"
)

// NiveisSeveridade do mais grave ao mais leve.
var NiveisSeveridade = []string{Critico, Alto, Medio, Baixo}

// RotuloSeveridade para exibição.
var RotuloSeveridade = map[string]string{Critico: "CRÍTICO", Alto: "ALTO", Medio: "MÉDIO", Baixo: "BAIXO"}

var cwePorNivel = map[string][]int{
	Critico: {77, 78, 94, 95, 96, 98, 502, 917, 1336},
	Alto:    {22, 23, 35, 36, 73, 89, 90, 91, 611, 918, 287, 288, 290, 294, 306, 345, 347, 384, 434, 639, 862, 863, 915, 1321, 798, 321, 330, 338, 327, 328},
	Medio:   {79, 80, 352, 601, 113, 93, 644, 348, 346, 441, 444, 1021, 524, 525, 400, 770, 1333, 407, 834, 674, 789, 1284, 190, 191, 369, 409, 776},
	Baixo:   {200, 203, 204, 209, 212, 532, 535, 20, 116, 117, 1188, 460, 703, 754, 755},
}

var tabelaCWE = func() map[int]string {
	t := map[int]string{}
	for n, l := range cwePorNivel {
		for _, c := range l {
			t[c] = n
		}
	}
	return t
}()

// Padrões sobre texto já em minúsculas (o crítico olha só o efeito).
var textoSeveridade = []struct {
	nivel string
	re    *regexp.Regexp
}{
	{Critico, regexp.MustCompile(`execu[çc][ãa]o (remota )?de c[óo]digo|\brce\b|executa c[óo]digo|unserialize|desserializa|gadget|comando arbitr[áa]rio|shell`)},
	{Alto, regexp.MustCompile(`sql|ssrf|bypass de autentica|sem autentica[çc][ãa]o.*(acesso|l[êe]|altera)|sess[ãa]o de outro|conta de outro|escala[çc][ãa]o|arquivo arbitr[áa]rio|l[êe] arquivo|leitura de arquivo|path traversal|xxe|assinatura|app_key|segredo`)},
	{Medio, regexp.MustCompile(`xss|csrf|redirect|redireciona|spoof|forj|x-forwarded|cabe[çc]alho|header|cache poison|envenena|nega[çc][ãa]o de servi[çc]o|\bdos\b|mem[óo]ria|fatal|esgota|lentid|segundos|cpu|quadr[áa]tic|exponencial|throttle|rate ?limit`)},
}

var (
	reCWE        = regexp.MustCompile(`(?i)CWE-(\d+)`)
	reForaPadrao = regexp.MustCompile(`(?i)n[ãa]o (é|e) (o )?padr[ãa]o|fora do padr[ãa]o|opt-?in|explicitamente|app_debug|modo debug|ambiente de teste|em testes|s[óo] em desenvolvimento|configura[çc][ãa]o (n[ãa]o|in)usual`)
)

var daEtapa8 = map[string]string{"critica": Critico, "critico": Critico, "alta": Alto, "alto": Alto, "media": Medio, "medio": Medio, "baixa": Baixo, "baixo": Baixo}

// Severidade calculada.
type Severidade struct {
	Nivel  string `json:"nivel"`
	Rotulo string `json:"rotulo"`
	Origem string `json:"origem"`
	Motivo string `json:"motivo"`
}

// EntradaSeveridade é o que a severidade lê de um item.
type EntradaSeveridade struct {
	Classe, Efeito, Mecanismo, Precondicao string
	Parte                                  string
	SeveridadeEtapa8                       string   // severidade_estimada do portão 2
	SeveridadeRevalidacao                  string   // nível da revalidação em lab, se houver
	PartesRebaixadas                       []string // do manifesto (ex.: Testing, Console)
}

func desce(n string) string {
	for i, x := range NiveisSeveridade {
		if x == n && i+1 < len(NiveisSeveridade) {
			return NiveisSeveridade[i+1]
		}
	}
	return Baixo
}

// PelaRegra: CWE fixa na tabela; fora dela, o texto do efeito/mecanismo sobe o nível; desce
// um nível para pré-condição fora do padrão e para partes que o acoplador marca como rebaixadas.
func PelaRegra(e EntradaSeveridade) Severidade {
	n := 0
	if m := reCWE.FindStringSubmatch(e.Classe); m != nil {
		n, _ = strconv.Atoi(m[1])
	}
	efeito := strings.ToLower(e.Efeito)
	texto := efeito + " " + strings.ToLower(e.Mecanismo)
	var nivel, motivo string
	if t, ok := tabelaCWE[n]; ok && n > 0 {
		nivel, motivo = t, "CWE-"+strconv.Itoa(n)
	} else {
		nivel = Baixo
		motivo = "sem CWE"
		if n > 0 {
			motivo = "CWE-" + strconv.Itoa(n)
		}
		for _, p := range textoSeveridade {
			alvo := texto
			if p.nivel == Critico {
				alvo = efeito
			}
			if p.re.MatchString(alvo) {
				nivel = p.nivel
				motivo += " + efeito (" + p.nivel + ")"
				break
			}
		}
	}
	if reForaPadrao.MatchString(e.Precondicao) {
		if d := desce(nivel); d != nivel {
			nivel = d
			motivo += ", -1 pré-condição fora do padrão"
		}
	}
	for _, p := range e.PartesRebaixadas {
		if e.Parte == p {
			if d := desce(nivel); d != nivel {
				nivel = d
				motivo += ", -1 parte " + e.Parte
			}
			break
		}
	}
	return Severidade{Nivel: nivel, Rotulo: RotuloSeveridade[nivel], Origem: "regra", Motivo: motivo}
}

// ClassificarSeveridade: revalidação em lab > portão 2 (etapa 8) > regra fixa.
func ClassificarSeveridade(e EntradaSeveridade) Severidade {
	regra := PelaRegra(e)
	nota := func(nivel string) string {
		if nivel != regra.Nivel {
			return " (a regra dava " + RotuloSeveridade[regra.Nivel] + ")"
		}
		return ""
	}
	e8 := daEtapa8[strings.ToLower(Strip(e.SeveridadeEtapa8))]
	if rv := strings.ToLower(Strip(e.SeveridadeRevalidacao)); RotuloSeveridade[rv] != "" && e8 == "" {
		return Severidade{Nivel: rv, Rotulo: RotuloSeveridade[rv], Origem: "revalidação", Motivo: "análise da revalidação em lab" + nota(rv)}
	}
	if e8 != "" {
		return Severidade{Nivel: e8, Rotulo: RotuloSeveridade[e8], Origem: "etapa 8", Motivo: "portão de modelo de ameaça" + nota(e8)}
	}
	return regra
}
