package nucleo

import "strings"

// Vereditos do ciclo de caça.
const (
	Comprovado          = "COMPROVADO"
	Refutado            = "REFUTADO"
	RefutadoPorExecucao = "REFUTADO_POR_EXECUCAO"
	Invalido            = "INVALIDO"
	Indisponivel        = "INDISPONIVEL"
)

// Estados de um item da caça (o veredito só existe em "avaliado" e "ja_decidida_antes").
const (
	ItemCortadoNoRevisor = "cortado_no_revisor"
	ItemIndisponivel     = "indisponivel"
	ItemJaDecidida       = "ja_decidida_antes"
	ItemAvaliado         = "avaliado"
)

// Execucao é o que o lab devolveu, já com os marcadores lidos da saída completa.
type Execucao struct {
	Estado string `json:"estado"`            // rodou | estourou_tempo | erro | sem_lab
	PorQue string `json:"por_que,omitempty"` // motivo do sem_lab
	Marcadores
	CodigoDeSaida int    `json:"codigo_de_saida"`
	Arquivo       string `json:"arquivo,omitempty"`
}

// Refutacao é a resposta do refutador (agente que tenta derrubar a hipótese).
type Refutacao struct {
	Derrubou     bool   `json:"derrubou"`
	Como         string `json:"como,omitempty"`
	Ancora       string `json:"ancora,omitempty"`
	PorQue       string `json:"por_que,omitempty"`
	Indisponivel bool   `json:"indisponivel,omitempty"`
}

// RefutadorIndisponivel: o refutador caiu. Não impede COMPROVADO (paridade com o antigo); o
// fato fica registrado e aparece no laudo e no portão 2.
func RefutadorIndisponivel(motivo string) Refutacao {
	return Refutacao{Derrubou: false, Como: "nenhum", PorQue: "refutador indisponível: " + motivo, Indisponivel: true}
}

// Decisao do ciclo.
type Decisao struct {
	Veredito string `json:"veredito"`
	PorQue   string `json:"por_que"`
	Regra    string `json:"regra,omitempty"`
	Pista    string `json:"pista,omitempty"`
	Ancora   string `json:"ancora,omitempty"`
	Como     string `json:"como,omitempty"`
}

// VereditoCiclo: a tabela, na ordem exata (a primeira regra que casa vence).
func VereditoCiclo(e Execucao, r Refutacao) Decisao {
	switch {
	case e.Estado != ExecRodou:
		pq := e.PorQue
		if pq == "" {
			pq = "o PoC não rodou"
		}
		return Decisao{Veredito: Indisponivel, PorQue: pq, Regra: "PoC que não roda nunca vira 'não tem falha'"}
	case e.ErroHarness != "" && !e.ControlePositivoOK:
		return Decisao{Veredito: Invalido,
			PorQue: "o PoC parou antes de exercitar o ponto: " + e.ErroHarness,
			Pista:  "exceção do alvo aqui costuma ser a guarda funcionando — vale reescrever o PoC para medir isso de propósito"}
	case !e.ControlePositivoOK:
		return Decisao{Veredito: Invalido,
			PorQue: "o controle positivo não disparou: o experimento não exercitou o ponto",
			Regra:  "sem controle positivo, 'não disparou' não significa nada"}
	case e.ErroHarness != "" && !e.Disparou:
		return Decisao{Veredito: Invalido,
			PorQue: "o experimento parou depois do controle positivo, antes de medir o efeito: " + e.ErroHarness,
			Pista:  "se a exceção é a guarda do alvo barrando a entrada, o PoC tem de medir isso de propósito (capturar e não imprimir ERRO_HARNESS)"}
	case e.Disparou && !r.Derrubou:
		return Decisao{Veredito: Comprovado, PorQue: "efeito observado com o nonce da execução e o refutador não derrubou"}
	case e.Disparou && r.Derrubou:
		return Decisao{Veredito: Refutado, PorQue: r.PorQue, Ancora: r.Ancora, Como: r.Como,
			Regra: "o PoC disparou, mas há âncora no código que explica — vence a âncora"}
	}
	return Decisao{Veredito: RefutadoPorExecucao, PorQue: "o PoC rodou, os controles bateram e o efeito NÃO ocorreu"}
}

// PedeConserto: só INVALIDO e INDISPONIVEL voltam ao comprovador ("consertar até dar positivo
// seria pescaria"), até o orçamento de consertos.
func PedeConserto(veredito string, execucoes, maxConsertos int) bool {
	if maxConsertos < 0 {
		maxConsertos = 0
	}
	return (veredito == Invalido || veredito == Indisponivel) && execucoes < 1+maxConsertos
}

// Memória entre rodadas.
var (
	decisoesFinais = map[string]bool{Comprovado: true, Refutado: true, RefutadoPorExecucao: true}
	naoMedidas     = map[string]bool{"indisponivel": true, Indisponivel: true, Invalido: true, "nao_revisada": true}
)

// MaxRetestes de uma hipótese não medida.
const MaxRetestes = 2

// DecisaoFinal diz se a hipótese já foi decidida (não se repete em rodada seguinte).
func DecisaoFinal(veredito string) bool { return decisoesFinais[veredito] }

// VoltaComoPendente: hipótese não medida volta, até MaxRetestes vezes, se tiver onde e entrada.
func VoltaComoPendente(estadoOuVeredito string, retestes int, onde, entrada string) bool {
	return naoMedidas[estadoOuVeredito] && retestes < MaxRetestes && Strip(onde) != "" && Strip(entrada) != ""
}

// ChaveMemoria identifica a hipótese: classe + onde.
func ChaveMemoria(classe, onde string) string {
	return strings.ToLower(strings.ToUpper(Strip(classe)) + "|" + Strip(onde))
}

// PrimeiraFalha da saída, para o registro da tentativa. Os prefixos vêm do acoplador.
func PrimeiraFalha(saida string, prefixos []string) string {
	for _, l := range Linhas(saida) {
		s := Strip(l)
		for _, p := range prefixos {
			if strings.HasPrefix(s, p) {
				return Corte(s, 300)
			}
		}
	}
	return ""
}
