package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"batedor/internal/estados"
	"batedor/internal/fila"
	"batedor/internal/lab"
	"batedor/internal/nucleo"
)

// paramsEstabilidade: N execuções do controle "trivial" do acoplador no lab de uma tag.
type paramsEstabilidade struct {
	paramsLab
	Vezes int `json:"vezes"`
}

// ResultadoEstabilidade: critério da F8 ("0 quedas em 300 execuções triviais").
type ResultadoEstabilidade struct {
	Acoplador string      `json:"acoplador"`
	Tag       string      `json:"tag"`
	Lab       *lab.Pronto `json:"lab"`
	Vezes     int         `json:"vezes"`
	Rodaram   int         `json:"rodaram"`
	Quedas    int         `json:"quedas"`
	Exemplos  []string    `json:"exemplos,omitempty"` // até 5 quedas, com o motivo
	// NaoRodaram: execuções que o Docker nem começou (imagem sumiu, proxy caiu). Não são queda do
	// runtime — contá-las como queda acusaria o alvo pelo que é da infraestrutura —, mas o job
	// não passa sem as N execuções.
	NaoRodaram int         `json:"nao_rodaram,omitempty"`
	Infra      []string    `json:"infra,omitempty"` // até 5, com o erro
	Segundos   float64     `json:"segundos"`
	Limpeza    Verificacao `json:"limpeza"`
	Passou     bool        `json:"passou"`
	Sinais     []string    `json:"sinais_de_queda"`
	Criterio   string      `json:"criterio"`
	Erro       string      `json:"erro,omitempty"`
}

// MaxVezesEstabilidade: teto de execuções num job (cada uma é um container novo).
const MaxVezesEstabilidade = 1000

// quedaDoTrivial diz por que uma execução do PoC trivial conta como queda ("" = rodou limpo).
func quedaDoTrivial(res *lab.ResultadoPoC, sinais []string) string {
	switch {
	case res.Estado != nucleo.ExecRodou:
		return fmt.Sprintf("estado %s, código %d", res.Estado, res.CodigoDeSaida)
	case !res.TemNonce || !res.ControlePositivoOK:
		return fmt.Sprintf("o PoC trivial não chegou ao fim (nonce=%v positivo=%v, código %d)", res.TemNonce, res.ControlePositivoOK, res.CodigoDeSaida)
	case res.ErroHarness != "":
		return "ERRO_HARNESS: " + nucleo.Corte(res.ErroHarness, 160)
	}
	for _, s := range sinais {
		if s != "" && strings.Contains(res.Saida, s) {
			return fmt.Sprintf("a saída traz %q (código %d)", s, res.CodigoDeSaida)
		}
	}
	return ""
}

// LabEstabilidade roda o controle "trivial" N vezes no lab da tag: o runtime não pode cair nem
// acusar nada (sanitizer, sinal) num PoC que não faz nada de perigoso.
func LabEstabilidade(ctx context.Context, w *Worker, j *fila.Job) (any, error) {
	var pe paramsEstabilidade
	if err := json.Unmarshal(j.Parametros, &pe); err != nil {
		return nil, fmt.Errorf("parâmetros: %w", err)
	}
	if pe.Vezes <= 0 {
		pe.Vezes = 300
	}
	if pe.Vezes > MaxVezesEstabilidade {
		return nil, fmt.Errorf("vezes: no máximo %d", MaxVezesEstabilidade)
	}
	lb, a, p, err := w.labDoJob(ctx, j)
	if err != nil {
		return nil, err
	}
	rel := a.Man.Lab.Controles["trivial"]
	if rel == "" {
		return nil, fmt.Errorf("o acoplador %s não declara o controle \"trivial\" em lab.controles", a.Man.Nome)
	}
	controles := filepath.Join(w.Cfg.Dados, "acopladores", fmt.Sprint(a.Reg.ID), "autoteste", "controle")
	b, err := os.ReadFile(filepath.Join(controles, filepath.Base(rel)))
	if err != nil {
		return nil, fmt.Errorf("controle trivial ausente da cópia do autoteste (rode `batedor acoplador testar`): %w", err)
	}
	res := &ResultadoEstabilidade{Acoplador: a.Man.Nome, Tag: p.Tag, Vezes: pe.Vezes, Sinais: a.Man.Lab.SinaisDeQueda,
		Criterio: fmt.Sprintf("0 quedas em %d execuções do controle trivial", pe.Vezes)}
	t0 := time.Now()
	pronto, err := lb.Preparar(ctx, a.Repo, p.Tag, rodadaJob("lab", j), p.Refazer)
	if err != nil {
		res.Erro = err.Error()
		return res, nil
	}
	res.Lab = pronto
	dir := filepath.Join(lb.Dir(p.Tag), "estabilidade", fmt.Sprint(j.ID))
	var rodadas []string
	seguidas := 0 // falhas de infraestrutura em sequência
	for i := 1; i <= pe.Vezes; i++ {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		nonce := nucleo.NovoNonce()
		r := fmt.Sprintf("estab-%d-%d", j.ID, i)
		rodadas = append(rodadas, r)
		sub := filepath.Join(dir, fmt.Sprintf("%04d", i))
		out, err := lb.RodarPoC(ctx, pronto, lab.PedidoPoC{Dir: sub, Codigo: strings.ReplaceAll(string(b), "__NONCE__", nonce), Nonce: nonce, Rodada: r})
		if err != nil {
			res.NaoRodaram++
			if len(res.Infra) < 5 {
				res.Infra = append(res.Infra, fmt.Sprintf("#%d: %v", i, err))
			}
			if seguidas++; seguidas >= 3 {
				res.Erro = fmt.Sprintf("parado em %d/%d: %d execuções seguidas não rodaram (infraestrutura, não o alvo): %v", i, pe.Vezes, seguidas, err)
				break
			}
			continue
		}
		seguidas = 0
		res.Rodaram++
		motivo := quedaDoTrivial(out, a.Man.Lab.SinaisDeQueda)
		if len(out.Sobras) > 0 {
			motivo = strings.TrimSpace(motivo + " sobrou: " + strings.Join(out.Sobras, ", "))
		}
		if motivo != "" {
			res.Quedas++
			if len(res.Exemplos) < 5 {
				res.Exemplos = append(res.Exemplos, fmt.Sprintf("#%d: %s", i, motivo))
			}
		} else {
			_ = os.RemoveAll(sub) // só a evidência das quedas fica
		}
		if i%50 == 0 || i == pe.Vezes {
			w.registrar(ctx, j, "info", fmt.Sprintf("estabilidade %s: %d/%d, %d queda(s)", p.Tag, i, pe.Vezes, res.Quedas))
		}
	}
	res.Limpeza = w.conferirLimpeza(ctx, rodadas)
	res.Segundos = time.Since(t0).Seconds()
	res.Passou = res.Quedas == 0 && res.Rodaram == pe.Vezes && res.Limpeza.Resultado == estados.Passou
	_ = gravarJSON(filepath.Join(dir, "resultado.json"), res)
	return res, nil
}

// paramsPoC: um PoC arbitrário (ex.: o de um advisory conhecido, no retro-teste) no lab da tag.
type paramsPoC struct {
	paramsLab
	Codigo string `json:"codigo"`
	Nome   string `json:"nome"`
}

// MaxBytesPoC: teto do PoC mandado pela CLI.
const MaxBytesPoC = 256 << 10

// ResultadoLabPoC: a execução e o veredito que a tabela dá (sem refutador).
type ResultadoLabPoC struct {
	Acoplador string            `json:"acoplador"`
	Tag       string            `json:"tag"`
	Nome      string            `json:"nome"`
	Lab       *lab.Pronto       `json:"lab"`
	Execucao  *lab.ResultadoPoC `json:"execucao"`
	Veredito  string            `json:"veredito"`
	PorQue    string            `json:"por_que"`
	Pasta     string            `json:"pasta"`
}

// LabPoC roda um PoC (com __NONCE__ trocado por um nonce novo) no lab padrão da tag.
func LabPoC(ctx context.Context, w *Worker, j *fila.Job) (any, error) {
	var pp paramsPoC
	if err := json.Unmarshal(j.Parametros, &pp); err != nil {
		return nil, fmt.Errorf("parâmetros: %w", err)
	}
	if strings.TrimSpace(pp.Codigo) == "" || len(pp.Codigo) > MaxBytesPoC || !utf8.ValidString(pp.Codigo) {
		return nil, fmt.Errorf("codigo: obrigatório, UTF-8, até %d bytes", MaxBytesPoC)
	}
	lb, a, p, err := w.labDoJob(ctx, j)
	if err != nil {
		return nil, err
	}
	pronto, err := lb.Preparar(ctx, a.Repo, p.Tag, rodadaJob("lab", j), p.Refazer)
	if err != nil {
		return nil, err
	}
	nonce := nucleo.NovoNonce()
	dir := filepath.Join(lb.Dir(p.Tag), "pocs", fmt.Sprint(j.ID))
	out, err := lb.RodarPoC(ctx, pronto, lab.PedidoPoC{Dir: dir, Codigo: strings.ReplaceAll(pp.Codigo, "__NONCE__", nonce),
		Nonce: nonce, Rodada: rodadaJob("poc", j)})
	if err != nil {
		return nil, err
	}
	dec := nucleo.VereditoCiclo(out.Execucao, nucleo.Refutacao{})
	res := &ResultadoLabPoC{Acoplador: a.Man.Nome, Tag: p.Tag, Nome: pp.Nome, Lab: pronto, Execucao: out, Veredito: dec.Veredito,
		PorQue: dec.PorQue, Pasta: w.rel(dir)}
	_ = gravarJSON(filepath.Join(dir, "resultado.json"), res)
	return res, nil
}
