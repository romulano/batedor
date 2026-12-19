package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"batedor/internal/fila"
	"batedor/internal/store"
	"batedor/internal/worker"
)

const usoRodada = `uso: batedor rodada <subcomando>
  iniciar --acoplador NOME [--horas H] [--versao 13|13.37.0] [--desde-a-mais-antiga]
          [--parar-no-primeiro] [--memoria] [--memoria-use] [--duble] [--refazer-lab]
          [--sem-sob-medida] [--sem-mapa] [--cadeias-a-cada N] [--max-consertos N]
          [--atualizar] [--sem-comprovacao] [--esperar]
                       enfileira a rodada (com --esperar, acompanha até o fim)
  ensaio  --acoplador NOME [mesmas opções]
                       confere tudo SEM chamar modelo (antes de gastar horas)
  listar               as rodadas, mais novas primeiro
  estado ID            o estado vivo de uma rodada
  laudo ID             o laudo (Markdown) de uma rodada
  parar ID             pede a parada (a etapa 8 ainda roda sobre o que já foi achado)
  comprovar ID [--sem-rede] [--sem-reproducao] [--refazer]
                       etapas 8 e 9 sobre uma rodada encerrada (de novo, se já rodaram)`

func cmdRodada(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return saidaComCodigo{2, usoRodada}
	}
	sub := args[0]
	db, err := abrirBanco(ctx)
	if err != nil {
		return err
	}
	defer db.Close()
	switch sub {
	case "iniciar", "ensaio":
		fs := flag.NewFlagSet("rodada "+sub, flag.ContinueOnError)
		nome := fs.String("acoplador", "", "acoplador aprovado")
		horas := fs.Float64("horas", 1, "horas de caça (a espera por limite de modelo não conta)")
		versao := fs.String("versao", "", "major (13) ou tag exata (13.37.0); vazio = a mais recente suportada")
		desde := fs.Bool("desde-a-mais-antiga", false, "todas as versões suportadas, da mais antiga")
		primeiro := fs.Bool("parar-no-primeiro", false, "encerrar no primeiro COMPROVADO")
		mem := fs.Bool("memoria", false, "gravar a memória (o que foi testado e o resultado)")
		memUse := fs.Bool("memoria-use", false, "usar a memória: não repete hipótese decidida e retoma a cobertura")
		duble := fs.Bool("duble", false, "ensaio de ponta a ponta: lab de verdade, NENHUM modelo (respostas roteirizadas)")
		refazer := fs.Bool("refazer-lab", false, "montar o lab do zero")
		semSM := fs.Bool("sem-sob-medida", false, "o comprovador não pode pedir lab sob medida")
		semMapa := fs.Bool("sem-mapa", false, "ler na ordem de reincidência, sem o mapa")
		cad := fs.Int("cadeias-a-cada", 3, "1 ciclo de cadeia a cada N (0 desliga)")
		cons := fs.Int("max-consertos", 2, "consertos de PoC por hipótese")
		atual := fs.Bool("atualizar", false, "buscar tags novas no remoto antes de escolher a versão")
		semComp := fs.Bool("sem-comprovacao", false, "encerrar sem a etapa 8")
		semRede := fs.Bool("sem-rede", false, "etapa 8 sem as consultas vivas de ineditismo")
		semRepro := fs.Bool("sem-reproducao", false, "encerrar sem a etapa 9 (roteiro de reprodução)")
		reenc := fs.Bool("reencontro", false, "prova de método: esconde do ciclo as CVEs conhecidas que afetam a tag")
		partes := fs.String("partes", "", "foco: partes separadas por vírgula (ex.: Auth,Http); vazio = todas")
		esperar := fs.Bool("esperar", false, "acompanhar a rodada até o fim")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *nome == "" {
			return saidaComCodigo{2, usoRodada}
		}
		p := map[string]any{"acoplador": *nome, "horas": *horas, "versao": *versao, "desde_a_mais_antiga": *desde,
			"parar_no_primeiro": *primeiro, "memoria": *mem, "memoria_use": *memUse, "duble": *duble, "refazer_lab": *refazer,
			"sem_sob_medida": *semSM, "sem_mapa": *semMapa, "cadeias_a_cada": *cad, "max_consertos": *cons, "atualizar": *atual,
			"sem_comprovacao": *semComp, "sem_rede": *semRede, "sem_reproducao": *semRepro, "reencontro": *reenc}
		if *partes != "" {
			var l []string
			for _, x := range strings.Split(*partes, ",") {
				if x = strings.TrimSpace(x); x != "" {
					l = append(l, x)
				}
			}
			p["partes"] = l
		}
		if sub == "ensaio" {
			j, err := enfileirarEEsperar(ctx, db, "rodada_ensaio", "ensaio da rodada", p, 30*time.Minute)
			if err != nil {
				return err
			}
			var r map[string]any
			_ = json.Unmarshal(j.Resultado, &r)
			out, _ := json.MarshalIndent(r, "", "  ")
			fmt.Println(string(out))
			if vs, ok := r["verificacoes"].([]any); ok {
				for _, v := range vs {
					if m, _ := v.(map[string]any); m["resultado"] != "passou" {
						return saidaComCodigo{1, "o ensaio NÃO passou"}
					}
				}
			}
			return nil
		}
		if !*esperar {
			id, err := fila.Enfileirar(ctx, db, "rodada", p)
			if err != nil {
				return err
			}
			fmt.Printf("rodada enfileirada: job %d. Acompanhe com `batedor rodada listar` / `batedor rodada estado ID`.\n", id)
			return nil
		}
		j, err := enfileirarEEsperar(ctx, db, "rodada", "rodada", p, time.Duration(*horas*float64(time.Hour))+12*time.Hour)
		if j != nil && len(j.Resultado) > 0 {
			var r worker.ResultadoRodada
			_ = json.Unmarshal(j.Resultado, &r)
			out, _ := json.MarshalIndent(r, "", "  ")
			fmt.Println(string(out))
		}
		return err
	case "comprovar":
		if len(args) < 2 {
			return saidaComCodigo{2, usoRodada}
		}
		id, err := strconv.ParseInt(args[1], 10, 64)
		if err != nil {
			return saidaComCodigo{2, "ID inválido"}
		}
		fs := flag.NewFlagSet("rodada comprovar", flag.ContinueOnError)
		semRede := fs.Bool("sem-rede", false, "sem as consultas vivas de ineditismo (o portão 1 fica indisponível)")
		semRepro := fs.Bool("sem-reproducao", false, "só a etapa 8")
		refazer := fs.Bool("refazer", false, "refaz também os roteiros já CONFERIDOS")
		if err := fs.Parse(args[2:]); err != nil {
			return err
		}
		j, err := enfileirarEEsperar(ctx, db, "rodada_comprovar", "comprovação", map[string]any{"rodada": id, "sem_rede": *semRede,
			"sem_reproducao": *semRepro, "refazer": *refazer}, 6*time.Hour)
		if j != nil && len(j.Resultado) > 0 {
			var r any
			_ = json.Unmarshal(j.Resultado, &r)
			out, _ := json.MarshalIndent(r, "", "  ")
			fmt.Println(string(out))
		}
		return err
	case "listar":
		rows, err := db.QueryContext(ctx, `SELECT id, acoplador, situacao, estado, tag_atual, ciclos, hipoteses, submetidas, comprovados,
			indisponiveis, chamadas, horas, corrido_h, duble, criado_em, cve_candidatas, prontos FROM rodada ORDER BY id DESC LIMIT 50`)
		if err != nil {
			return err
		}
		defer rows.Close()
		tw := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tACOPLADOR\tSITUAÇÃO\tTAG\tCICLOS\tHIP\tLAB\tCOMPROV\tCANDIDATAS\tPRONTOS\tINDISP\tCHAMADAS\tHORAS\tDUBLÊ\tESTADO")
		for rows.Next() {
			var id, ciclos, hip, sub, comp, ind, ch, cand, pront int
			var duble bool
			var acop, sit, est, tag, criado string
			var h, corr float64
			if err := rows.Scan(&id, &acop, &sit, &est, &tag, &ciclos, &hip, &sub, &comp, &ind, &ch, &h, &corr, &duble, &criado, &cand, &pront); err != nil {
				return err
			}
			fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%.2f/%g\t%v\t%s\n", id, acop, sit, tag, ciclos, hip, sub, comp, cand, pront, ind, ch, corr, h, duble, est)
		}
		tw.Flush()
		return rows.Err()
	case "estado", "laudo", "parar":
		if len(args) < 2 {
			return saidaComCodigo{2, usoRodada}
		}
		id, err := strconv.ParseInt(args[1], 10, 64)
		if err != nil {
			return saidaComCodigo{2, "ID inválido"}
		}
		var pasta, sit string
		if err := db.QueryRowContext(ctx, `SELECT pasta, situacao FROM rodada WHERE id = ?`, id).Scan(&pasta, &sit); err != nil {
			return fmt.Errorf("rodada %d: %w", id, err)
		}
		if sub == "parar" {
			if sit != "rodando" {
				return saidaComCodigo{1, "a rodada não está rodando (" + sit + ")"}
			}
			if _, err := db.ExecContext(ctx, `UPDATE rodada SET parar_pedido = 1, atualizado_em = ? WHERE id = ?`, store.Agora(), id); err != nil {
				return err
			}
			fmt.Println("parada pedida: a rodada encerra no fim do ciclo atual e comprova o que já achou")
			return nil
		}
		cfg, err := base()
		if err != nil {
			return err
		}
		arq := "estado.json"
		if sub == "laudo" {
			arq = "laudo.md"
		}
		b, err := os.ReadFile(filepath.Join(cfg.Dados, pasta, arq))
		if err != nil {
			return err
		}
		if sub == "estado" {
			// o essencial: sem a lista de itens inteira
			var e map[string]any
			if err := json.Unmarshal(b, &e); err != nil {
				return err
			}
			delete(e, "itens")
			delete(e, "arquivos_vistos")
			delete(e, "tentado")
			b, _ = json.MarshalIndent(e, "", "  ")
		}
		fmt.Println(string(b))
		return nil
	}
	return saidaComCodigo{2, usoRodada}
}
