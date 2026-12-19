package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// RespostaInvalida: o modelo respondeu, mas fora do contrato do papel.
type RespostaInvalida struct{ Motivo string }

func (e *RespostaInvalida) Error() string { return e.Motivo }

// FormatoDeNovo é a re-pergunta única de formato (texto do antigo, sem citar linguagem).
const FormatoDeNovo = "A sua resposta anterior não pôde ser lida pelo programa: %s\n\n" +
	"Responda de novo SOMENTE com UM objeto JSON no formato pedido, com o campo `%s`, sem texto nem cerca de " +
	"código fora dele. Todo o conteúdo pedido — inclusive código — vai DENTRO do JSON, como string; dentro de " +
	"strings, quebra de linha é \\n e aspas são \\\"."

var reCercaInicio = regexp.MustCompile("(?s)^```[A-Za-z0-9_+-]*\\s*\n(.*?)\n?```\\s*$")

// ExtrairJSON lê um objeto JSON de uma resposta de modelo, com a tolerância do antigo:
// cerca de código, barra invertida sem escape válido (namespaces tipo Foo\Bar), quebra de
// linha crua dentro de string, texto antes/depois do objeto.
func ExtrairJSON(texto string) (map[string]any, error) {
	t := strings.TrimSpace(texto)
	if m := reCercaInicio.FindStringSubmatch(t); m != nil {
		t = strings.TrimSpace(m[1])
	}
	if t == "" {
		return nil, &RespostaInvalida{"sem JSON na resposta: (vazia)"}
	}
	var ultimoErr error
	for _, v := range []string{t, dobrarBarras(t)} {
		for _, cand := range []string{v, escaparControles(v)} {
			if d, err := objeto(cand); err == nil {
				return d, nil
			} else {
				ultimoErr = err
			}
		}
		// do primeiro "{" ao último "}"
		if i, j := strings.Index(v, "{"), strings.LastIndex(v, "}"); i >= 0 && j > i {
			trecho := v[i : j+1]
			for _, cand := range []string{trecho, escaparControles(trecho)} {
				if d, err := objeto(cand); err == nil {
					return d, nil
				}
			}
		}
		// o primeiro objeto completo a partir de cada "{"
		for i := 0; i < len(v); i++ {
			if v[i] != '{' {
				continue
			}
			for _, cand := range []string{v[i:], escaparControles(v[i:])} {
				dec := json.NewDecoder(strings.NewReader(cand))
				dec.UseNumber()
				var d map[string]any
				if dec.Decode(&d) == nil && d != nil {
					return normalizarNumeros(d).(map[string]any), nil
				}
			}
		}
	}
	if !strings.Contains(t, "{") {
		return nil, &RespostaInvalida{"sem JSON na resposta: " + corte(t, 200)}
	}
	return nil, &RespostaInvalida{fmt.Sprintf("JSON inválido: %v", ultimoErr)}
}

func objeto(s string) (map[string]any, error) {
	dec := json.NewDecoder(strings.NewReader(s))
	dec.UseNumber()
	var d map[string]any
	if err := dec.Decode(&d); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, errors.New("sobra texto depois do objeto")
	}
	if d == nil {
		return nil, errors.New("não é objeto")
	}
	return normalizarNumeros(d).(map[string]any), nil
}

// normalizarNumeros troca json.Number por int64 (quando inteiro) ou float64.
func normalizarNumeros(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			x[k] = normalizarNumeros(e)
		}
		return x
	case []any:
		for i, e := range x {
			x[i] = normalizarNumeros(e)
		}
		return x
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return i
		}
		f, _ := x.Float64()
		return f
	}
	return v
}

// dobrarBarras: "\" seguida de algo que não é escape JSON vira "\\".
func dobrarBarras(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != '\\' {
			b.WriteByte(c)
			continue
		}
		if i+1 < len(s) && strings.IndexByte(`"\/bfnrtu`, s[i+1]) >= 0 {
			b.WriteByte(c)
			b.WriteByte(s[i+1])
			i++
			continue
		}
		b.WriteString(`\\`)
	}
	return b.String()
}

// escaparControles: quebra de linha/tab crua dentro de string JSON vira escape (o strict=False do Python).
func escaparControles(s string) string {
	var b bytes.Buffer
	dentro, escape := false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if dentro {
			switch {
			case escape:
				escape = false
			case c == '\\':
				escape = true
			case c == '"':
				dentro = false
			case c == '\n':
				b.WriteString(`\n`)
				continue
			case c == '\r':
				b.WriteString(`\r`)
				continue
			case c == '\t':
				b.WriteString(`\t`)
				continue
			case c < 0x20:
				fmt.Fprintf(&b, `\u%04x`, c)
				continue
			}
		} else if c == '"' {
			dentro = true
		}
		b.WriteByte(c)
	}
	return b.String()
}

// Recuperar ajusta o objeto lido com o texto bruto (ex.: código fora do JSON).
type Recuperar func(texto string, d map[string]any) map[string]any

// Exigencia diz quando o campo obrigatório conta como presente.
type Exigencia struct {
	Campo    string
	NaoVazio bool // string não vazia / lista não vazia
}

func ler(r *Resposta, papel string, ex Exigencia, rec Recuperar) (map[string]any, error) {
	d, err := ExtrairJSON(r.Texto)
	if err != nil {
		if rec == nil {
			return nil, err
		}
		d = map[string]any{}
	}
	if rec != nil {
		d = rec(r.Texto, d)
	}
	v, ok := d[ex.Campo]
	if ok && ex.NaoVazio {
		switch x := v.(type) {
		case string:
			ok = strings.TrimSpace(x) != ""
		case []any:
			ok = len(x) > 0
		case nil:
			ok = false
		}
	}
	if !ok {
		chaves := make([]string, 0, len(d))
		for k := range d {
			chaves = append(chaves, k)
		}
		sort.Strings(chaves)
		if len(chaves) > 10 {
			chaves = chaves[:10]
		}
		return nil, &RespostaInvalida{fmt.Sprintf("papel %s sem campo '%s': %v", papel, ex.Campo, chaves)}
	}
	return d, nil
}

// Pedir faz a pergunta do papel; se a resposta vier fora do contrato, pede de novo UMA vez
// (pelo roteador, que pode trocar de modelo). Segunda falha = RespostaInvalida, e quem chamou
// marca o item como indisponível — nunca como "sem falha".
func Pedir(ctx context.Context, rt *Roteador, papel string, msgs []Mensagem, ex Exigencia, evitar *Alvo, rec Recuperar) (*Resposta, map[string]any, error) {
	r, err := rt.Chat(ctx, papel, msgs, evitar)
	if err != nil {
		return nil, nil, err
	}
	d, err := ler(r, papel, ex, rec)
	if err == nil {
		return r, d, nil
	}
	motivo := corte(err.Error(), 300)
	msgs2 := append(append([]Mensagem(nil), msgs...),
		Mensagem{Role: "assistant", Content: corte(r.Texto, 12000)},
		Mensagem{Role: "user", Content: fmt.Sprintf(FormatoDeNovo, motivo, ex.Campo)})
	r2, err := rt.Chat(ctx, papel, msgs2, evitar)
	if err != nil {
		return nil, nil, err
	}
	d2, err := ler(r2, papel, ex, rec)
	if err != nil {
		return r2, nil, err
	}
	d2["_formato_pedido_de_novo"] = motivo
	return r2, d2, nil
}
