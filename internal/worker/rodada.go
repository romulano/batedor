package worker

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"batedor/internal/acoplador"
	"batedor/internal/caca"
	"batedor/internal/estados"
	"batedor/internal/fila"
	"batedor/internal/lab"
	"batedor/internal/llm"
	"batedor/internal/mapa"
	"batedor/internal/store"
)

// paramsRodada: os parâmetros da caça e os do worker.
type paramsRodada struct {
	caca.Params
	Duble     bool `json:"duble,omitempty"`     // ensaio de ponta a ponta: lab de verdade, nenhum modelo
	Atualizar bool `json:"atualizar,omitempty"` // buscar tags novas no remoto antes de escolher a versão
}

func lerParamsRodada(j *fila.Job) (paramsRodada, error) {
	var p paramsRodada
	if err := json.Unmarshal(j.Parametros, &p); err != nil {
		return p, fmt.Errorf("parâmetros: %w", err)
	}
	return p, p.Validar()
}

// alvoDeCaca: o acoplador aprovado com lab e os prompts do grupo base.
func (w *Worker) alvoDeCaca(ctx context.Context, j *fila.Job, nome string, atualizar bool) (*Alvo, *acoplador.Prompts, error) {
	a, err := w.prepararAlvo(ctx, j, nome, atualizar)
	if err != nil {
		return nil, nil, err
	}
	if a.Man.Lab == nil || !a.Man.Declara("executar") {
		return nil, nil, fmt.Errorf("o acoplador %s não tem lab: não há como comprovar", nome)
	}
	p, erros := acoplador.CarregarPrompts(filepath.Join(w.Cfg.Dados, "acopladores", fmt.Sprint(a.Reg.ID), "autoteste", "prompts"), a.Man)
	if len(erros) > 0 {
		return nil, nil, fmt.Errorf("prompts do acoplador %s: %v (rode `batedor acoplador testar`)", nome, erros)
	}
	if !p.Grupos["base"] {
		return nil, nil, fmt.Errorf("o acoplador %s não tem os prompts de caça (grupo base)", nome)
	}
	return a, p, nil
}

// controlesDoAcoplador: o código dos PoCs de controle que o autoteste copiou (o dublê os usa).
func (w *Worker) controlesDoAcoplador(a *Alvo) map[string]string {
	dir := filepath.Join(w.Cfg.Dados, "acopladores", fmt.Sprint(a.Reg.ID), "autoteste", "controle")
	out := map[string]string{}
	for nome, rel := range a.Man.Lab.Controles {
		if b, err := os.ReadFile(filepath.Join(dir, filepath.Base(rel))); err == nil {
			out[nome] = string(b)
		}
	}
	return out
}

// contagemOK: chamadas que responderam (o roteador é do worker inteiro: conta-se a diferença).
func contagemOK(rt *llm.Roteador) int { return rt.Estado().Contagem["ok"] }

// resumoModelos: o que o laudo e o site mostram do roteador (sem a lista de eventos inteira).
func resumoModelos(rt *llm.Roteador, base map[string]int) map[string]any {
	e := rt.Estado()
	cont := map[string]int{}
	for k, v := range e.Contagem {
		if d := v - base[k]; d > 0 {
			cont[k] = d
		}
	}
	pol := rt.Politica()
	casas := map[string]map[string]string{}
	for _, c := range pol.Casas {
		casas[c.Nome] = c.Modelos
	}
	ev := e.Eventos
	if len(ev) > 20 {
		ev = ev[len(ev)-20:]
	}
	return map[string]any{"modo": pol.Modo, "casas": casas, "contagem": cont, "bloqueadas": e.Bloqueios, "fora": e.Fora,
		"tempo_em_espera_s": e.EsperaS, "ultimos_eventos": ev}
}

// ResultadoRodada: o que o job devolve (o detalhe está no estado.json e no laudo).
type ResultadoRodada struct {
	Rodada        int64          `json:"rodada"`
	Pasta         string         `json:"pasta"`
	Estado        string         `json:"estado"`
	Ciclos        int            `json:"ciclos"`
	Contagem      caca.Contagem  `json:"contagem"`
	Duble         bool           `json:"duble,omitempty"`
	ChamadasDuble map[string]int `json:"chamadas_do_duble,omitempty"`
	Vereditos     map[string]int `json:"vereditos"`
}

func situacaoDe(estado string, ctxErr error) string {
	switch {
	case ctxErr != nil || estado == "interrompida":
		return "interrompida"
	case len(estado) >= 4 && estado[:4] == "erro":
		return "erro"
	}
	return "encerrada"
}

// RodadaCaca: o job da rodada inteira (F5). Ocupa o worker até o relógio acabar.
func RodadaCaca(ctx context.Context, w *Worker, j *fila.Job) (any, error) {
	p, err := lerParamsRodada(j)
	if err != nil {
		return nil, err
	}
	a, prompts, err := w.alvoDeCaca(ctx, j, p.Acoplador, p.Atualizar)
	if err != nil {
		return nil, err
	}
	cp, _, err := w.corpusDe(ctx, j, a, false)
	if err != nil {
		return nil, err
	}
	tags, err := a.Repo.Tags(ctx)
	if err != nil {
		return nil, err
	}
	pj, _ := json.Marshal(p)
	agora := store.Agora()
	res, err := w.DB.ExecContext(ctx, `INSERT INTO rodada (job_id, acoplador_id, acoplador, pasta, parametros_json, duble, situacao, horas, criado_em, atualizado_em)
		VALUES (?, ?, ?, '', ?, ?, 'rodando', ?, ?, ?)`, j.ID, a.Reg.ID, a.Man.Nome, string(pj), p.Duble, p.Horas, agora, agora)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	execucao := fmt.Sprintf("%d-%s", id, time.Now().Format("20060102-150405"))
	dir := filepath.Join(w.Cfg.Dados, "rodadas", execucao)
	if _, err := w.DB.ExecContext(ctx, `UPDATE rodada SET pasta = ? WHERE id = ?`, w.rel(dir), id); err != nil {
		return nil, err
	}
	w.registrar(ctx, j, "info", fmt.Sprintf("rodada %d: %s, %g h, pasta %s", id, a.Man.Nome, p.Horas, w.rel(dir)))

	var rt *llm.Roteador
	var duble *caca.Duble
	if p.Duble {
		duble = &caca.Duble{Controles: w.controlesDoAcoplador(a), CampoPoC: a.Man.Lab.LinguagemPoC}
		rt, err = llm.NovoRoteador(llm.PoliticaMista(), duble, nil)
	} else {
		rt, _, err = w.LLM(ctx)
	}
	if err != nil {
		return nil, err
	}
	base := rt.Estado().Contagem
	okBase := base["ok"]
	lb := w.novoLab(ctx, j, a.Reg, a.Man)
	fim := context.WithoutCancel(ctx)
	r := &caca.Rodada{ID: id, Execucao: execucao, Dir: dir, Dados: w.Cfg.Dados, P: p.Params, Man: a.Man,
		Papeis: &caca.Papeis{RT: rt, P: prompts, Man: a.Man}, Lab: lb, Corpus: cp, Tags: tags,
		PrepararLab: func(ctx context.Context, tag string, refazer bool) (*lab.Pronto, error) {
			return lb.Preparar(ctx, a.Repo, tag, fmt.Sprintf("rodada-%d-lab", id), refazer)
		},
		MapaDaVersao: func(ctx context.Context, tag string, _ *lab.Pronto, comCadeias bool) (*caca.MapaVersao, error) {
			m, err := w.construirMapa(ctx, j, a, cp, tag, comCadeias)
			if err != nil {
				return nil, err
			}
			return &caca.MapaVersao{Mapa: m.mp, Partes: m.partes, ArquivosPorParte: m.porParte, Cadeias: m.cadeias, Estatistica: m.estat, ErroCadeias: m.errCad}, nil
		},
		Persistir: func(e *caca.Estado, novos []*caca.Item) { w.persistirRodada(fim, id, e, novos) },
		Parar: func() bool {
			var v int
			_ = w.DB.QueryRowContext(fim, `SELECT parar_pedido FROM rodada WHERE id = ?`, id).Scan(&v)
			return v != 0
		},
		TempoEmEspera: rt.TempoEmEspera,
		Chamadas:      func() int { return contagemOK(rt) - okBase },
		Modelos:       func() any { return resumoModelos(rt, base) },
	}
	r.Comprovar = func(ctx context.Context, e *caca.Estado) {
		_, _ = w.DB.ExecContext(fim, `UPDATE rodada SET situacao = 'encerrando', atualizado_em = ? WHERE id = ?`, store.Agora(), id)
		c := w.configEtapas(a, prompts, rt, lb, id, dir, p.SemRede, r.Fase)
		etapas89(llm.ComContexto(ctx, id, "etapa8"), c, e, p.SemReproducao, false)
		r.Gravar()
		if err := w.gravarEtapas(fim, id, e); err != nil {
			w.Log.Error("rodada: etapas 8/9", "erro", err)
		}
	}
	r.Iniciar()
	// toda chamada da caça vai para o diário marcada com a rodada (a tela Chamadas filtra por ela)
	e, errR := r.Rodar(llm.ComContexto(ctx, id, "caca"))
	sit := situacaoDe(e.Estado, ctx.Err())
	_, _ = w.DB.ExecContext(fim, `UPDATE rodada SET situacao = ?, terminado_em = ?, atualizado_em = ? WHERE id = ?`, sit, store.Agora(), store.Agora(), id)
	out := &ResultadoRodada{Rodada: id, Pasta: w.rel(dir), Estado: e.Estado, Ciclos: e.Ciclos, Contagem: e.Contagem, Duble: p.Duble, Vereditos: map[string]int{}}
	for _, it := range e.Itens {
		v := it.Veredito
		if v == "" {
			v = it.Estado
		}
		out.Vereditos[v]++
	}
	if duble != nil {
		out.ChamadasDuble = duble.Chamadas()
	}
	if errR != nil {
		return out, errR
	}
	return out, nil
}

// persistirRodada: a linha da rodada e os itens novos, numa transação.
func (w *Worker) persistirRodada(ctx context.Context, id int64, e *caca.Estado, novos []*caca.Item) {
	tx, err := w.DB.BeginTx(ctx, nil)
	if err != nil {
		w.Log.Error("rodada: transação", "erro", err)
		return
	}
	defer func() { _ = tx.Rollback() }()
	agora := store.Agora()
	if _, err := tx.ExecContext(ctx, `UPDATE rodada SET estado = ?, fase = ?, tag_atual = ?, ciclos = ?, hipoteses = ?, submetidas = ?,
		comprovados = ?, indisponiveis = ?, chamadas = ?, corrido_h = ?, restante_h = ?, atualizado_em = ? WHERE id = ?`,
		e.Estado, e.Fase, e.TagAtual, e.Ciclos, e.Contagem.Hipoteses, e.Contagem.Submetidas, e.Contagem.Comprovados,
		e.Contagem.Indisponiveis, e.Contagem.Chamadas, e.Relogio.CorridoH, e.Relogio.RestanteH, agora, id); err != nil {
		w.Log.Error("rodada: atualizar", "erro", err)
		return
	}
	for _, it := range novos {
		b, _ := json.Marshal(it)
		if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO item (rodada_id, n, parte, tag, estado, veredito, classe, onde, dados_json, criado_em)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, it.N, it.Parte, it.Tag, it.Estado, it.Veredito, it.Hipotese.Classe, it.Hipotese.Onde, string(b), agora); err != nil {
			w.Log.Error("rodada: item", "erro", err)
			return
		}
	}
	if err := tx.Commit(); err != nil {
		w.Log.Error("rodada: commit", "erro", err)
	}
}

// interromperRodadas: rodada que estava "rodando" numa vida anterior do worker não volta sozinha.
func interromperRodadas(ctx context.Context, db *sql.DB) (int64, error) {
	r, err := db.ExecContext(ctx, `UPDATE rodada SET situacao = 'interrompida', terminado_em = ?, atualizado_em = ?
		WHERE situacao IN ('rodando', 'encerrando')`, store.Agora(), store.Agora())
	if err != nil {
		return 0, err
	}
	return r.RowsAffected()
}

// RodadaEnsaio confere tudo SEM chamar modelo nenhum: acoplador, prompts, corpus, versões,
// escolha, lab, partição, memória, mapa já montado, política e imagens do lab sob medida. É o
// que se roda antes de gastar horas.
func RodadaEnsaio(ctx context.Context, w *Worker, j *fila.Job) (any, error) {
	p, err := lerParamsRodada(j)
	if err != nil {
		return nil, err
	}
	var verifs []Verificacao
	add := func(v Verificacao) { verifs = append(verifs, v); w.evento(ctx, j, v) }
	out := map[string]any{"ensaio": true, "nada_foi_chamado": "nenhum modelo foi consultado"}
	a, prompts, err := w.alvoDeCaca(ctx, j, p.Acoplador, p.Atualizar)
	if err != nil {
		add(Verificacao{"acoplador_pronto_para_cacar", "reprovou", err.Error()})
		out["verificacoes"] = verifs
		return out, nil
	}
	var gs []string
	for g := range prompts.Grupos {
		gs = append(gs, g)
	}
	sort.Strings(gs)
	add(Verificacao{"acoplador_pronto_para_cacar", "passou", fmt.Sprintf("%s %s (id %d) · prompts: %v", a.Man.Nome, a.Man.Versao, a.Reg.ID, gs)})
	cp, esp, err := w.corpusDe(ctx, j, a, false)
	if err != nil {
		add(Verificacao{"corpus", "reprovou", err.Error()})
		out["verificacoes"] = verifs
		return out, nil
	}
	add(Verificacao{"corpus", "passou", fmt.Sprintf("%d advisories, %d com correção localizada (espelho %s)", cp.Total, cp.ComCommitDeCorrecao, w.rel(esp))})
	tags, _ := a.Repo.Tags(ctx)
	vs := caca.VersoesSuportadas(a.Man, tags, time.Now())
	escolha, alvos, err := caca.EscolherAlvos(a.Man, vs, tags, p.Versao, p.DesdeAMaisAntiga)
	out["versoes"] = vs
	if err != nil {
		add(Verificacao{"versao", "reprovou", err.Error()})
		out["verificacoes"] = verifs
		return out, nil
	}
	det := escolha
	if vs.Envelhecida {
		det += fmt.Sprintf(" · AVISO: tabela de suporte capturada há %d dias", vs.IdadeDias)
	}
	add(Verificacao{"versao", "passou", det})
	lb := w.novoLab(ctx, j, a.Reg, a.Man)
	var porAlvo []map[string]any
	for _, al := range alvos {
		tag := al.OQueCacar
		d := map[string]any{"versao": al.Versao, "tag": tag}
		if pr, err := lb.Carregar(tag); err == nil {
			d["lab"] = fmt.Sprintf("pronto (%s, %d pacotes, %s)", pr.Runtime, pr.Pacotes, pr.PreparadoEm)
		} else {
			d["lab"] = "ainda não preparado: a rodada prepara (rede só nessa etapa)"
		}
		if arv, err := a.Repo.Arvores(ctx, tag, a.Man.Particao.Raiz, a.Man.Particao.Avulsas...); err == nil {
			arv = mapa.FiltrarArvores(a.Man.Particao.Raiz, arv, a.Man.ArquivoDaFonte)
			partes := mapa.Particionar(a.Man.Particao.Raiz, arv, a.Man.Particao.Extensoes, nil, nil, 0)
			d["partes"] = len(partes)
		}
		mem := caca.CarregarMemoria(w.Cfg.Dados, a.Man.Nome, tag)
		dec := 0
		for _, h := range mem.Hipoteses {
			if h.Veredito == "COMPROVADO" || h.Veredito == "REFUTADO" || h.Veredito == "REFUTADO_POR_EXECUCAO" {
				dec++
			}
		}
		d["memoria"] = map[string]any{"hipoteses": len(mem.Hipoteses), "decididas": dec, "pendentes": len(mem.Pendentes()), "rodadas": len(mem.Rodadas)}
		if b, err := os.ReadFile(filepath.Join(w.Cfg.Dados, "mapas", a.Man.Nome, tag, "mapa.json")); err == nil {
			var mp mapa.Mapa
			if json.Unmarshal(b, &mp) == nil {
				var top []string
				for i, t := range mp.Resumo.Top {
					if i >= 6 {
						break
					}
					top = append(top, fmt.Sprintf("%s (%.1f)", t.Arquivo, t.Nota))
				}
				d["mapa_estatico"] = map[string]any{"arquivos": len(mp.Arquivos), "topo": top}
			}
		} else {
			d["mapa_estatico"] = "ainda não montado: a rodada monta (sem modelo)"
		}
		porAlvo = append(porAlvo, d)
	}
	out["alvos"] = porAlvo
	add(Verificacao{"alvos", "passou", fmt.Sprintf("%d versão(ões) na rodada", len(alvos))})
	// imagens do lab sob medida: as que faltam são baixadas na montagem (se a regra do proxy deixar)
	imgs := map[string]string{}
	for _, s := range a.Man.Lab.Servicos {
		c, ok := lab.Catalogo[s]
		if !ok {
			continue
		}
		ref := c.ImagemCompleta(c.Tag)
		if _, err := w.Docker.InspecionarImagem(ctx, ref); err == nil {
			imgs[s] = ref + " (local)"
		} else {
			imgs[s] = ref + " (baixa na montagem, se BATEDOR_PROXY_IMAGENS_PULL permitir)"
		}
	}
	out["lab_sob_medida"] = map[string]any{"ligado": !p.SemSobMedida && prompts.Grupos["sob_medida"], "servicos": imgs}
	if p.Duble {
		add(Verificacao{"modelos", "passou", "dublê: nenhuma chamada ao arauto"})
	} else {
		pol, _, err := llm.PoliticaAtual(ctx, w.DB)
		if err != nil {
			add(Verificacao{"modelos", "reprovou", err.Error()})
		} else {
			var casas []string
			for _, c := range pol.Casas {
				casas = append(casas, c.Nome)
			}
			_, errTok := os.Stat(w.Cfg.ArautoToken)
			r := "passou"
			det := fmt.Sprintf("política modo %s, casas %v", pol.Modo, casas)
			if errTok != nil {
				r, det = "reprovou", det+" · token do arauto AUSENTE (as chamadas vão falhar com 401)"
			}
			add(Verificacao{"modelos", estados.Resultado(r), det})
		}
	}
	out["verificacoes"] = verifs
	return out, nil
}
