// Package llm fala com modelos de linguagem SÓ pelo alfred (D3): cliente HTTP com
// ticket, classificação de falhas, roteador entre casas, cache, diário e papéis.
package llm

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Classe diz o que fazer com uma falha.
type Classe int

const (
	// Repetivel: tentar de novo no mesmo modelo, com espera (rede, prazo, fila cheia).
	Repetivel Classe = iota
	// Fatal: não adianta repetir nesse modelo (pedido malformado, prompt grande demais).
	Fatal
	// Limite: a casa ficou sem cota; o roteador bloqueia a casa e passa a pergunta adiante.
	Limite
	// Recusa: o modelo se recusou; o roteador tenta outro modelo e nada vai ao cache.
	Recusa
	// ModeloIndisponivel: o modelo não existe ou a conta não tem acesso.
	ModeloIndisponivel
)

func (c Classe) String() string {
	switch c {
	case Repetivel:
		return "erro"
	case Fatal:
		return "erro"
	case Limite:
		return "limite"
	case Recusa:
		return "recusa"
	case ModeloIndisponivel:
		return "modelo_indisponivel"
	}
	return "erro"
}

// Erro é toda falha de chamada de modelo.
type Erro struct {
	Classe  Classe
	Msg     string
	Esperar time.Duration // limite com horário de reset conhecido (0 = não se sabe)
	// TicketPerdido: o alfred esqueceu o ticket (reiniciou, expulsou). A pergunta é refeita
	// sem contar como tentativa: não é culpa do modelo.
	TicketPerdido bool
}

func (e *Erro) Error() string { return e.Msg }

// ClasseDe devolve a classe de um erro (Fatal para erros que não são *Erro).
func ClasseDe(err error) Classe {
	var e *Erro
	if errors.As(err, &e) {
		return e.Classe
	}
	return Fatal
}

func novoErro(c Classe, formato string, args ...any) *Erro {
	return &Erro{Classe: c, Msg: fmt.Sprintf(formato, args...)}
}

// Detectores. Os três primeiros vêm literalmente do antigo (testados com mensagens reais
// do alfred.log); os "extra" fecham as lacunas que lá gastavam 6 retentativas à toa.
var (
	reLimite = regexp.MustCompile(`(?i)hit your .*limit|usage limit|limit reached|out of (?:usage )?credits|` +
		`quota|rate.?limit|too many requests|\b429\b`)
	reLimiteExtra = regexp.MustCompile(`(?i)\b402\b|available credits|insufficient credits`)

	// "refused" sozinho não entra: "connection refused" é rede.
	reRecusaErro = regexp.MustCompile(`(?i)safeguards? flagged|flagged (?:this|the|your) (?:message|request|` +
		`content|prompt)|content.?polic|usage polic|invalid_prompt|` +
		`refused to (?:answer|respond|help|comply)|\[cyber\]|` +
		`flagged for possible|cybersecurity risk`)
	reRecusaExtra = regexp.MustCompile(`(?i)o modelo recusou`)

	reModeloIndisponivel = regexp.MustCompile(`(?i)may not exist or you may not have access|model_not_found|` +
		`unsupported model|model\W[^\n]{0,40}(?:not found|does not exist|is not supported)`)

	reFatalExtra = regexp.MustCompile(`(?i)prompt is too long|esforço '[^']*' não existe|nome de modelo inválido`)

	reRecusaTexto = regexp.MustCompile(`(?i)\b(?:i can(?:no|')?t (?:help|assist|provide|do|comply|write|create)|` +
		`i won'?t (?:help|assist|provide)|i(?:'m| am) (?:not able|unable) to (?:help|assist|provide)|` +
		`unable to (?:help|assist) with|não posso (?:ajudar|auxiliar|fornecer|colaborar|escrever)|` +
		`não vou (?:ajudar|fornecer|escrever)|não consigo ajudar)`)

	reReset        = regexp.MustCompile(`(?i)resets\s+(\d{1,2})(?::(\d{2}))?\s*([ap]m)?\s*(?:\(([^)]+)\))?`)
	reResetGatilho = regexp.MustCompile(`(?i)hit your .*limit|usage limit|limit reached`)
)

// Classificar decide a classe de uma mensagem de falha do modelo. A ordem importa e é a do
// antigo: modelo inexistente, recusa, limite; depois as lacunas fechadas aqui.
func Classificar(msg string, agora time.Time) *Erro {
	e := &Erro{Classe: Repetivel, Msg: msg}
	switch {
	case reModeloIndisponivel.MatchString(msg):
		e.Classe = ModeloIndisponivel
	case reRecusaErro.MatchString(msg), reRecusaExtra.MatchString(msg):
		e.Classe = Recusa
	case reLimite.MatchString(msg), reLimiteExtra.MatchString(msg):
		e.Classe = Limite
		e.Esperar = EsperaAteReset(msg, agora)
	case reFatalExtra.MatchString(msg):
		e.Classe = Fatal
	}
	return e
}

// RecusaNoTexto reconhece recusa que chega como resposta 200. Todo papel responde JSON:
// texto com "{" não é recusa.
func RecusaNoTexto(texto string) bool {
	t := strings.ReplaceAll(strings.TrimSpace(texto), "’", "'")
	if t == "" || strings.Contains(t, "{") || len([]rune(t)) > 3000 {
		return false
	}
	return reRecusaTexto.MatchString(t)
}

// EsperaAteReset lê "resets 4:30pm (America/Sao_Paulo)" e devolve quanto falta (+90 s de folga).
// Limite sem horário legível: 600 s. Mensagem que não é limite de conta: 0.
func EsperaAteReset(msg string, agora time.Time) time.Duration {
	if !reResetGatilho.MatchString(msg) {
		return 0
	}
	m := reReset.FindStringSubmatch(msg)
	if m == nil {
		return 600 * time.Second
	}
	hora, _ := strconv.Atoi(m[1])
	minuto := 0
	if m[2] != "" {
		minuto, _ = strconv.Atoi(m[2])
	}
	switch strings.ToLower(m[3]) {
	case "am":
		if hora == 12 {
			hora = 0
		}
	case "pm":
		if hora < 12 {
			hora += 12
		}
	}
	if hora > 23 || minuto > 59 {
		return 600 * time.Second
	}
	loc := time.FixedZone("America/Sao_Paulo", -3*3600)
	if m[4] != "" {
		if l, err := time.LoadLocation(strings.TrimSpace(m[4])); err == nil {
			loc = l
		}
	}
	local := agora.In(loc)
	alvo := time.Date(local.Year(), local.Month(), local.Day(), hora, minuto, 0, 0, loc)
	if !alvo.After(local) {
		alvo = alvo.AddDate(0, 0, 1)
	}
	return alvo.Sub(local) + 90*time.Second
}
