package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"text/tabwriter"
	"time"

	"batedor/internal/acoplador"
	"batedor/internal/mapa"
	"batedor/internal/store"
	"batedor/internal/worker"
)

func abrirBanco(ctx context.Context) (*sql.DB, error) {
	cfg, err := base()
	if err != nil {
		return nil, err
	}
	return store.Abrir(ctx, cfg.Dados)
}

const usoAcoplador = `uso: batedor acoplador <subcomando>
  adicionar IMAGEM   integra um acoplador só pela imagem local (inspeciona, valida, autoteste)
  listar             lista os acopladores registrados
  testar ID          repete o autoteste
  aprovar ID         aprova (exige autoteste aprovado); desativa a versão anterior do mesmo nome
  desativar ID       tira de uso`

// cmdAcoplador: integração de acopladores (PLANO §3.1). Adicionar e testar viram job do worker
// (que fala com o Docker pelo proxy); aprovar e desativar são decisão humana, direto no banco.
func cmdAcoplador(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return saidaComCodigo{2, usoAcoplador}
	}
	sub, resto := args[0], args[1:]
	fs := flag.NewFlagSet("acoplador "+sub, flag.ContinueOnError)
	espera := fs.Duration("espera", 15*time.Minute, "quanto esperar o worker")
	if err := fs.Parse(resto); err != nil {
		return err
	}
	db, err := abrirBanco(ctx)
	if err != nil {
		return err
	}
	defer db.Close()
	id := func() (int64, error) {
		if fs.NArg() != 1 {
			return 0, saidaComCodigo{2, usoAcoplador}
		}
		return strconv.ParseInt(fs.Arg(0), 10, 64)
	}
	switch sub {
	case "adicionar":
		if fs.NArg() != 1 {
			return saidaComCodigo{2, usoAcoplador}
		}
		j, err := enfileirarEEsperar(ctx, db, "acoplador_adicionar", "integração", map[string]string{"imagem": fs.Arg(0)}, *espera)
		if err != nil {
			return err
		}
		return mostrarAutoteste(j.Resultado)
	case "testar":
		n, err := id()
		if err != nil {
			return err
		}
		j, err := enfileirarEEsperar(ctx, db, "acoplador_testar", "autoteste", map[string]int64{"id": n}, *espera)
		if err != nil {
			return err
		}
		return mostrarAutoteste(j.Resultado)
	case "listar":
		regs, err := acoplador.Listar(ctx, db)
		if err != nil {
			return err
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tNOME\tVERSÃO\tTIPO\tESTADO\tIMAGEM\tDIGEST")
		for _, r := range regs {
			d := r.Digest
			if len(d) > 19 {
				d = d[:19]
			}
			fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\t%s\t%s\n", r.ID, r.Nome, r.Versao, r.Tipo, r.Estado, r.Imagem, d)
		}
		return tw.Flush()
	case "aprovar":
		n, err := id()
		if err != nil {
			return err
		}
		r, err := acoplador.Aprovar(ctx, db, n)
		if err != nil {
			return err
		}
		fmt.Printf("acoplador %s %s (id %d) aprovado\n", r.Nome, r.Versao, r.ID)
		return nil
	case "desativar":
		n, err := id()
		if err != nil {
			return err
		}
		if err := acoplador.Desativar(ctx, db, n); err != nil {
			return err
		}
		fmt.Printf("acoplador %d desativado\n", n)
		return nil
	}
	return saidaComCodigo{2, usoAcoplador}
}

func mostrarAutoteste(b json.RawMessage) error {
	var r worker.ResultadoAutoteste
	if err := json.Unmarshal(b, &r); err != nil {
		return err
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "VERIFICAÇÃO\tRESULTADO\tDETALHE")
	for _, v := range r.Verificacoes {
		fmt.Fprintf(tw, "%s\t%s\t%s\n", v.Nome, v.Resultado, v.Detalhe)
	}
	tw.Flush()
	if !r.Passou {
		return saidaComCodigo{1, fmt.Sprintf("autoteste do acoplador %s (id %d) NÃO passou", r.Nome, r.Acoplador)}
	}
	fmt.Printf("autoteste passou: acoplador %s (id %d). Para usar: batedor acoplador aprovar %d\n", r.Nome, r.Acoplador, r.Acoplador)
	return nil
}

// cmdMapa: mapa de uma tag ou retro-teste em todas as tags com correção conhecida.
func cmdMapa(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("mapa", flag.ContinueOnError)
	nome := fs.String("acoplador", "", "nome do acoplador aprovado (ex.: laravel)")
	tag := fs.String("tag", "", "tag do repositório (ex.: v13.37.0)")
	todas := fs.Bool("retro-todas", false, "retro-teste em todas as tags anteriores a uma correção do corpus")
	atualizar := fs.Bool("atualizar", false, "buscar tags novas no remoto antes")
	baixar := fs.Bool("baixar-advisories", false, "baixar de novo o espelho de advisories")
	espera := fs.Duration("espera", 6*time.Hour, "quanto esperar o worker")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *nome == "" || (*tag == "") == !*todas {
		return saidaComCodigo{2, "uso: batedor mapa --acoplador NOME (--tag TAG | --retro-todas)"}
	}
	db, err := abrirBanco(ctx)
	if err != nil {
		return err
	}
	defer db.Close()
	p := map[string]any{"acoplador": *nome, "tag": *tag, "atualizar": *atualizar, "baixar_advisories": *baixar}
	if *todas {
		j, err := enfileirarEEsperar(ctx, db, "mapa_retro_todas", "retro-teste em todas as tags", p, *espera)
		if err != nil {
			return err
		}
		var rt mapa.RetroTodas
		if err := json.Unmarshal(j.Resultado, &rt); err != nil {
			return err
		}
		out, _ := json.MarshalIndent(rt, "", "  ")
		fmt.Println(string(out))
		return nil
	}
	j, err := enfileirarEEsperar(ctx, db, "mapa", "mapa de "+*tag, p, *espera)
	if err != nil {
		return err
	}
	var r worker.ResumoMapa
	if err := json.Unmarshal(j.Resultado, &r); err != nil {
		return err
	}
	fmt.Printf("%s %s: %d arquivos, %d com alcance padrão, %d partes, %d cadeias — %s\n", r.Acoplador, r.Tag, r.Arquivos, r.ComAlcancePadrao, r.Partes, r.Cadeias, r.Pasta)
	if r.Retro != nil {
		tw := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
		fmt.Println()
		fmt.Fprintln(tw, "CVE\tARQUIVO\tCICLO ANTIGO\tCICLO COM MAPA\tPOSIÇÃO")
		for _, l := range r.Retro.Alvos {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", l.CVE, l.Arquivo, cicloTxt(l.CicloAntigo), cicloTxt(l.CicloNovo), cicloTxt(l.Posicao))
		}
		tw.Flush()
	}
	return nil
}

func cicloTxt(c *int) string {
	if c == nil {
		return "-"
	}
	return strconv.Itoa(*c)
}

const usoLab = `uso: batedor lab <subcomando> --acoplador NOME --tag TAG
  preparar  [--refazer]          monta (ou reaproveita) o lab da tag
  controle  [--refazer] [--sem-sob-medida] [--servicos]
                                 prova o lab: controles positivo/negativo/harness/rede, lab sob medida, limpeza
  estabilidade [--vezes 300]     roda o controle "trivial" N vezes: o runtime não pode cair nenhuma vez
  poc --arquivo ARQ              roda um PoC (ex.: o de um advisory conhecido) no lab; __NONCE__ vira o nonce`

func cmdLab(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return saidaComCodigo{2, usoLab}
	}
	sub := args[0]
	fs := flag.NewFlagSet("lab "+sub, flag.ContinueOnError)
	nome := fs.String("acoplador", "", "acoplador aprovado")
	tag := fs.String("tag", "", "tag")
	refazer := fs.Bool("refazer", false, "montar o lab do zero")
	semSM := fs.Bool("sem-sob-medida", false, "não testar o lab sob medida")
	servicos := fs.Bool("servicos", false, "subir, um a um, cada serviço do catálogo que o acoplador aceita")
	espera := fs.Duration("espera", time.Hour, "quanto esperar o worker")
	vezes := fs.Int("vezes", 300, "execuções do controle trivial (estabilidade)")
	arquivo := fs.String("arquivo", "", "PoC a rodar (poc)")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if *nome == "" || *tag == "" {
		return saidaComCodigo{2, usoLab}
	}
	var codigo string
	if sub == "poc" {
		if *arquivo == "" {
			return saidaComCodigo{2, usoLab}
		}
		b, err := os.ReadFile(*arquivo)
		if err != nil {
			return err
		}
		if len(b) > worker.MaxBytesPoC {
			return saidaComCodigo{2, fmt.Sprintf("PoC maior que %d bytes", worker.MaxBytesPoC)}
		}
		codigo = string(b)
	}
	db, err := abrirBanco(ctx)
	if err != nil {
		return err
	}
	defer db.Close()
	p := map[string]any{"acoplador": *nome, "tag": *tag, "refazer": *refazer, "sem_sob_medida": *semSM, "servicos": *servicos}
	switch sub {
	case "estabilidade":
		p["vezes"] = *vezes
		j, err := enfileirarEEsperar(ctx, db, "lab_estabilidade", fmt.Sprintf("estabilidade de %s (%d execuções)", *tag, *vezes), p, *espera)
		if err != nil {
			return err
		}
		var r worker.ResultadoEstabilidade
		if err := json.Unmarshal(j.Resultado, &r); err != nil {
			return err
		}
		if r.Erro != "" && r.Lab == nil {
			return saidaComCodigo{1, "o lab não montou: " + r.Erro}
		}
		fmt.Printf("%s %s: %d/%d rodaram, %d queda(s), %.0f s; limpeza: %s (%s)\n", r.Acoplador, r.Tag, r.Rodaram, r.Vezes, r.Quedas, r.Segundos, r.Limpeza.Resultado, r.Limpeza.Detalhe)
		for _, e := range r.Exemplos {
			fmt.Println("  queda", e)
		}
		for _, e := range r.Infra {
			fmt.Println("  não rodou (infraestrutura, não conta como queda)", e)
		}
		if r.Erro != "" {
			return saidaComCodigo{1, "estabilidade interrompida: " + r.Erro}
		}
		if !r.Passou {
			return saidaComCodigo{1, "estabilidade NÃO passou (" + r.Criterio + ")"}
		}
		fmt.Println("estabilidade passou:", r.Criterio)
		return nil
	case "poc":
		p["codigo"] = codigo
		p["nome"] = filepath.Base(*arquivo)
		j, err := enfileirarEEsperar(ctx, db, "lab_poc", "PoC "+filepath.Base(*arquivo)+" em "+*tag, p, *espera)
		if err != nil {
			return err
		}
		var r worker.ResultadoLabPoC
		if err := json.Unmarshal(j.Resultado, &r); err != nil {
			return err
		}
		e := r.Execucao
		fmt.Printf("%s %s · %s: veredito %s — %s\nestado %s, código %d, nonce=%v positivo=%v efeito=%v quieto=%v\n",
			r.Acoplador, r.Tag, r.Nome, r.Veredito, r.PorQue, e.Estado, e.CodigoDeSaida, e.TemNonce, e.ControlePositivoOK, e.Disparou, e.NegativoQuieto)
		if e.LinhaDoEfeito != "" {
			fmt.Println("efeito:", e.LinhaDoEfeito)
		}
		if e.ErroHarness != "" {
			fmt.Println("harness:", e.ErroHarness)
		}
		fmt.Println("evidência:", r.Pasta)
		return nil
	case "preparar":
		j, err := enfileirarEEsperar(ctx, db, "lab_preparar", "lab de "+*tag, p, *espera)
		if err != nil {
			return err
		}
		var r map[string]any
		_ = json.Unmarshal(j.Resultado, &r)
		out, _ := json.MarshalIndent(r, "", "  ")
		fmt.Println(string(out))
		return nil
	case "controle":
		j, err := enfileirarEEsperar(ctx, db, "lab_controle", "prova do lab de "+*tag, p, *espera)
		if err != nil {
			return err
		}
		var r worker.ResultadoLabControle
		if err := json.Unmarshal(j.Resultado, &r); err != nil {
			return err
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
		fmt.Fprintln(tw, "VERIFICAÇÃO\tRESULTADO\tDETALHE")
		for _, v := range r.Verificacoes {
			fmt.Fprintf(tw, "%s\t%s\t%s\n", v.Nome, v.Resultado, v.Detalhe)
		}
		tw.Flush()
		if !r.Passou {
			return saidaComCodigo{1, "a prova do lab NÃO passou"}
		}
		fmt.Println("lab provado")
		return nil
	}
	return saidaComCodigo{2, usoLab}
}
