package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"batedor/internal/acoplador"
	"batedor/internal/caca"
	"batedor/internal/comprovacao"
	"batedor/internal/fila"
	"batedor/internal/lab"
	"batedor/internal/llm"
	"batedor/internal/nucleo"
	"batedor/internal/store"
)

// configEtapas monta as etapas 8/9 de uma rodada. A rede (GHSA, GitHub, NVD, ls-remote e a
// atualização do espelho) só sai daqui, do worker; o lab continua sem rede.
func (w *Worker) configEtapas(a *Alvo, prompts *acoplador.Prompts, rt *llm.Roteador, lb *lab.Lab, id int64, dir string, semRede bool, fase func(string)) *comprovacao.Config {
	var ig *nucleo.Integridade
	if a.Man.Integridade != nil {
		ig, _ = nucleo.CompilarIntegridade(*a.Man.Integridade)
	}
	c := &comprovacao.Config{Man: a.Man, Integ: ig, Prompts: prompts, RT: rt, Git: a.Repo, ComRede: !semRede, Lab: lb, Dir: dir,
		Rotulo: fmt.Sprintf("rodada-%d-e8", id), Fase: fase,
		PrepararLab: func(ctx context.Context, tag string) (*lab.Pronto, error) {
			return lb.Preparar(ctx, a.Repo, tag, fmt.Sprintf("rodada-%d-lab", id), false)
		}}
	if !semRede {
		c.Web = comprovacao.NovoClienteWeb()
		c.AtualizarEspelho = a.Repo.BuscarTags
	}
	return c
}

// etapas89: etapa 8 e, se pedida, a 9. Aplica no estado (laudo e painel enxergam).
func etapas89(ctx context.Context, c *comprovacao.Config, e *caca.Estado, semReproducao, refazer bool) {
	r8 := c.Comprovar(ctx, e)
	r8.Aplicar(e)
	switch {
	case semReproducao:
		e.Reproducao = map[string]string{"estado": "desligada", "por_que": "rodada pedida sem a etapa 9"}
		_ = c.ArquivarReproducao()
	case r8.PorVeredito[nucleo.CVECandidata] == 0:
		e.Reproducao = map[string]string{"estado": "nada a reproduzir", "por_que": "nenhuma CVE_CANDIDATA na etapa 8"}
		_ = c.ArquivarReproducao()
	default:
		r9 := c.Reproduzir(ctx, e, r8, refazer)
		r9.Aplicar(e)
	}
}

// gravarEtapas: os rótulos das etapas 8/9 nos itens e as contagens na rodada.
func (w *Worker) gravarEtapas(ctx context.Context, id int64, e *caca.Estado) error {
	tx, err := w.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	cand, prontos := 0, 0
	for _, it := range e.Itens {
		if it.Comprovacao == nil {
			continue
		}
		e9, pr := "", 0
		if it.Reproducao != nil {
			e9 = it.Reproducao.Estado
			if it.Reproducao.ProntoParaHumano {
				pr = 1
				prontos++
			}
		}
		if it.Comprovacao.Veredito == nucleo.CVECandidata {
			cand++
		}
		b, _ := json.Marshal(it)
		if _, err := tx.ExecContext(ctx, `UPDATE item SET etapa8 = ?, etapa9 = ?, pronto = ?, dados_json = ? WHERE rodada_id = ? AND n = ?`,
			it.Comprovacao.Veredito, e9, pr, string(b), id, it.N); err != nil {
			return err
		}
	}
	agora := store.Agora()
	if _, err := tx.ExecContext(ctx, `UPDATE rodada SET cve_candidatas = ?, prontos = ?, etapa8_em = ?, atualizado_em = ? WHERE id = ?`,
		cand, prontos, agora, agora, id); err != nil {
		return err
	}
	return tx.Commit()
}

type paramsComprovar struct {
	Rodada        int64 `json:"rodada"`
	SemRede       bool  `json:"sem_rede,omitempty"`
	SemReproducao bool  `json:"sem_reproducao,omitempty"`
	Refazer       bool  `json:"refazer,omitempty"` // refaz também os roteiros já CONFERIDOS
}

// RodadaComprovar: etapas 8/9 sobre uma rodada já encerrada (ou de novo, com outra rede).
func RodadaComprovar(ctx context.Context, w *Worker, j *fila.Job) (any, error) {
	var p paramsComprovar
	if err := json.Unmarshal(j.Parametros, &p); err != nil || p.Rodada <= 0 {
		return nil, fmt.Errorf("parâmetros: rodada é obrigatória")
	}
	var nome, pasta, situacao string
	var duble bool
	if err := w.DB.QueryRowContext(ctx, `SELECT acoplador, pasta, situacao, duble FROM rodada WHERE id = ?`, p.Rodada).
		Scan(&nome, &pasta, &situacao, &duble); err != nil {
		return nil, fmt.Errorf("rodada %d não existe", p.Rodada)
	}
	if situacao == "rodando" || situacao == "encerrando" {
		return nil, fmt.Errorf("a rodada %d ainda está %s", p.Rodada, situacao)
	}
	dir := filepath.Join(w.Cfg.Dados, pasta)
	if !dentroDe(w.Cfg.Dados, dir) {
		return nil, fmt.Errorf("pasta da rodada fora dos dados")
	}
	b, err := os.ReadFile(filepath.Join(dir, "estado.json"))
	if err != nil {
		return nil, fmt.Errorf("estado da rodada: %w", err)
	}
	var e caca.Estado
	if err := json.Unmarshal(b, &e); err != nil {
		return nil, fmt.Errorf("estado da rodada ilegível: %w", err)
	}
	a, prompts, err := w.alvoDeCaca(ctx, j, nome, false)
	if err != nil {
		return nil, err
	}
	var rt *llm.Roteador
	if duble {
		rt, err = llm.NovoRoteador(llm.PoliticaMista(), &caca.Duble{Controles: w.controlesDoAcoplador(a), CampoPoC: a.Man.Lab.LinguagemPoC}, nil)
	} else {
		rt, _, err = w.LLM(ctx)
	}
	if err != nil {
		return nil, err
	}
	lb := w.novoLab(ctx, j, a.Reg, a.Man)
	fase := func(t string) { w.registrar(ctx, j, "info", t) }
	c := w.configEtapas(a, prompts, rt, lb, p.Rodada, dir, p.SemRede, fase)
	etapas89(llm.ComContexto(ctx, p.Rodada, "etapa8"), c, &e, p.SemReproducao, p.Refazer)
	if err := comprovacao.GravarJSON(filepath.Join(dir, "estado.json"), &e); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(dir, "laudo.md.tmp"), []byte(caca.Laudo(&e, a.Man)), 0o640); err == nil {
		_ = os.Rename(filepath.Join(dir, "laudo.md.tmp"), filepath.Join(dir, "laudo.md"))
	}
	if err := w.gravarEtapas(context.WithoutCancel(ctx), p.Rodada, &e); err != nil {
		return nil, err
	}
	out := map[string]any{"rodada": p.Rodada, "com_rede": !p.SemRede}
	if r8, ok := e.Comprovacao.(*comprovacao.Etapa8); ok {
		out["etapa8"] = r8.PorVeredito
		out["alcance"] = r8.Alcance
	}
	if r9, ok := e.Reproducao.(*comprovacao.Etapa9); ok {
		out["etapa9"] = r9.PorEstado
		out["prontos_para_humano"] = r9.ProntosParaHumano
	} else {
		out["etapa9"] = e.Reproducao
	}
	return out, nil
}

func dentroDe(raiz, p string) bool {
	a, err1 := filepath.Abs(raiz)
	b, err2 := filepath.Abs(p)
	return err1 == nil && err2 == nil && len(b) > len(a) && b[:len(a)+1] == a+string(filepath.Separator)
}
