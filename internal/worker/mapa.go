package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"batedor/internal/acoplador"
	"batedor/internal/corpus"
	"batedor/internal/fila"
	"batedor/internal/fonte"
	"batedor/internal/mapa"
	"batedor/internal/sandbox"
	"batedor/internal/store"
)

// gravarJSON grava atômico (tmp + rename).
func gravarJSON(arquivo string, v any) error {
	if err := os.MkdirAll(filepath.Dir(arquivo), 0o750); err != nil {
		return err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	tmp := arquivo + ".tmp"
	if err := os.WriteFile(tmp, b, 0o640); err != nil {
		return err
	}
	return os.Rename(tmp, arquivo)
}

func (w *Worker) rel(p string) string {
	r, err := filepath.Rel(w.Cfg.Dados, p)
	if err != nil {
		return p
	}
	return r
}

var nomeRepoSeguro = regexp.MustCompile(`[^A-Za-z0-9_.-]+`)

// Alvo reúne o que uma etapa precisa do acoplador: registro, manifesto e clone.
type Alvo struct {
	Reg  *acoplador.Registro
	Man  *acoplador.Manifesto
	Repo *fonte.Repo
}

// prepararAlvo devolve o acoplador aprovado e o clone (criado na primeira vez; com `atualizar`,
// busca tags novas no remoto).
func (w *Worker) prepararAlvo(ctx context.Context, j *fila.Job, nome string, atualizar bool) (*Alvo, error) {
	reg, man, err := w.imagemAprovada(ctx, nome)
	if err != nil {
		return nil, err
	}
	if !acoplador.CaminhoRelativoSeguro(man.Repositorio.Nome) || man.Repositorio.Nome == "" {
		return nil, fmt.Errorf("nome de repositório inseguro: %q", man.Repositorio.Nome)
	}
	dir := filepath.Join(w.Cfg.Dados, "alvos", filepath.FromSlash(man.Repositorio.Nome)+".git")
	if _, err := os.Stat(filepath.Join(dir, "HEAD")); err != nil {
		w.registrar(ctx, j, "info", "clonando "+man.Repositorio.URL+" (primeira vez; pode demorar)")
	}
	repo, err := fonte.Clonar(ctx, man.Repositorio.URL, dir)
	if err != nil {
		return nil, err
	}
	if atualizar {
		if err := repo.BuscarTags(ctx); err != nil {
			w.registrar(ctx, j, "aviso", "não consegui buscar tags novas; sigo com as locais: "+err.Error())
		}
	}
	return &Alvo{reg, man, repo}, nil
}

// corpusDe monta (ou reaproveita) o corpus da etapa 0 a partir do espelho de advisories mais
// recente; sem espelho, baixa um (rede só aqui e no portão 1).
func (w *Worker) corpusDe(ctx context.Context, j *fila.Job, a *Alvo, baixar bool) (*corpus.Corpus, string, error) {
	m := a.Man
	dirEsp := filepath.Join(w.Cfg.Dados, "espelhos", m.Ecossistema.Tipo, nomeRepoSeguro.ReplaceAllString(m.Repositorio.Nome, "_"))
	arq, err := corpus.UltimoEspelho(dirEsp)
	if err != nil || baixar {
		w.registrar(ctx, j, "info", "baixando advisories do ecossistema "+m.Ecossistema.Tipo)
		b, errB := (&corpus.FonteEspelho{}).Baixar(ctx, m.Ecossistema.Tipo, m.Repositorio.Nome, m.Repositorio.Pacotes, m.Ecossistema.GHSA)
		if errB != nil {
			if arq == "" {
				return nil, "", fmt.Errorf("sem espelho de advisories e não consegui baixar: %w", errB)
			}
			w.registrar(ctx, j, "aviso", "download falhou, uso o espelho anterior: "+errB.Error())
		} else {
			arq = filepath.Join(dirEsp, time.Now().UTC().Format("2006-01-02")+".json")
			if err := os.MkdirAll(dirEsp, 0o750); err != nil {
				return nil, "", err
			}
			if err := os.WriteFile(arq, b, 0o640); err != nil {
				return nil, "", err
			}
		}
	}
	cache := filepath.Join(w.Cfg.Dados, "corpus", m.Nome, strings.TrimSuffix(filepath.Base(arq), ".json")+".json")
	if b, err := os.ReadFile(cache); err == nil {
		if c, err := corpus.Ler(b); err == nil {
			return c, arq, nil
		}
	}
	b, err := os.ReadFile(arq)
	if err != nil {
		return nil, "", err
	}
	esp, err := corpus.LerEspelho(b)
	if err != nil {
		return nil, "", err
	}
	c, err := corpus.Construir(ctx, m, esp, w.rel(arq), a.Repo)
	if err != nil {
		return nil, "", err
	}
	if err := gravarJSON(cache, c); err != nil {
		return nil, "", err
	}
	_, _ = w.DB.ExecContext(ctx, `INSERT INTO corpus (acoplador_id, espelho, total, com_correcao, arquivo, criado_em) VALUES (?, ?, ?, ?, ?, ?)`,
		a.Reg.ID, w.rel(arq), c.Total, c.ComCommitDeCorrecao, w.rel(cache), store.Agora())
	w.registrar(ctx, j, "info", fmt.Sprintf("corpus: %d advisories, %d com correção localizada", c.Total, c.ComCommitDeCorrecao))
	return c, arq, nil
}

// FonteDaTag extrai (uma vez) os caminhos do manifesto na tag, por git archive.
func (w *Worker) FonteDaTag(ctx context.Context, a *Alvo, tag string) (string, error) {
	if err := fonte.ValidarRef(tag); err != nil {
		return "", err
	}
	dir := filepath.Join(w.Cfg.Dados, "fontes", a.Man.Nome, tag)
	if _, err := os.Stat(filepath.Join(dir, ".pronto")); err == nil {
		return dir, nil
	}
	if !a.Repo.Existe(ctx, tag) {
		return "", fmt.Errorf("a tag %s não existe no clone", tag)
	}
	tmp := dir + ".extraindo"
	_ = os.RemoveAll(tmp)
	n, err := a.Repo.Extrair(ctx, tag, a.Man.Fonte.Caminhos, tmp)
	if err != nil {
		_ = os.RemoveAll(tmp)
		return "", err
	}
	if err := os.WriteFile(filepath.Join(tmp, ".pronto"), []byte(fmt.Sprintf("%d arquivos\n", n)), 0o640); err != nil {
		return "", err
	}
	_ = os.RemoveAll(dir)
	if err := os.Rename(tmp, dir); err != nil {
		return "", err
	}
	return dir, nil
}

// rodarFerramenta roda indexar/alcance do acoplador sobre a fonte da tag.
func (w *Worker) rodarFerramenta(ctx context.Context, j *fila.Job, a *Alvo, comando, fonteDir, saida string) error {
	r, err := w.sandbox().Rodar(ctx, sandbox.Comando{Digest: a.Reg.Digest, Comando: comando, Alvo: fonteDir, Saida: saida,
		Rodada: rodadaJob("mapa", j), Tempo: 30 * time.Minute, Memoria: 3 << 30, CPUs: 2})
	if err != nil {
		return err
	}
	if r.Codigo != 0 {
		return sandbox.ErroComando(comando, r)
	}
	return nil
}

// ResumoMapa é o que o job devolve e o que vai à tabela mapa.
type ResumoMapa struct {
	Acoplador        string               `json:"acoplador"`
	Tag              string               `json:"tag"`
	Arquivos         int                  `json:"arquivos"`
	ComAlcancePadrao int                  `json:"com_alcance_padrao"`
	Partes           int                  `json:"partes"`
	Top              []mapa.Top           `json:"top"`
	Retro            *mapa.ResultadoRetro `json:"retro,omitempty"`
	Cadeias          int                  `json:"cadeias"`
	EstatisticaGrafo map[string]int       `json:"estatistica_grafo,omitempty"`
	Pasta            string               `json:"pasta"`
	Formula          string               `json:"formula"`
}

// mapaPronto: a etapa 2 de uma tag, com os objetos (a rodada usa) e o resumo (o job usa).
type mapaPronto struct {
	esq      *mapa.Esqueleto
	mp       *mapa.Mapa
	partes   []mapa.Parte
	porParte map[string][]string
	cadeias  []mapa.Cadeia
	estat    map[string]int
	errCad   error
	dir      string
	fonteDir string
}

// construirMapa: indexar + alcance no acoplador → mapa, partição e (opcional) cadeias.
func (w *Worker) construirMapa(ctx context.Context, j *fila.Job, a *Alvo, cp *corpus.Corpus, tag string, comCadeias bool) (*mapaPronto, error) {
	m := a.Man
	if !m.Declara("indexar") || !m.Declara("alcance") {
		return nil, fmt.Errorf("o acoplador %s não declara indexar e alcance", m.Nome)
	}
	fonteDir, err := w.FonteDaTag(ctx, a, tag)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(w.Cfg.Dados, "mapas", m.Nome, tag)
	for _, c := range []string{"indexar", "alcance"} {
		if err := w.rodarFerramenta(ctx, j, a, c, fonteDir, dir); err != nil {
			return nil, err
		}
	}
	esq, err := mapa.LerEsqueleto(filepath.Join(dir, "esqueleto.json"))
	if err != nil {
		return nil, err
	}
	sa, err := mapa.LerAlcance(filepath.Join(dir, "alcance.json"))
	if err != nil {
		return nil, err
	}
	regras, err := mapa.NovasRegras(m)
	if err != nil {
		return nil, err
	}
	reinc := corpus.Reincidencia(cp.ReincidenciaPorComponente)
	alc := mapa.AplicarAlcance(sa.Marcas, esq, m.Mapa.PesosAlcance, m.Alcance.Herda)
	mp := mapa.Construir(tag, esq, alc, regras, reinc, nil, false, nil)
	arv, err := a.Repo.Arvores(ctx, tag, m.Particao.Raiz, m.Particao.Avulsas...)
	if err != nil {
		return nil, err
	}
	arv = mapa.FiltrarArvores(m.Particao.Raiz, arv, m.ArquivoDaFonte)
	var rxEnt *regexp.Regexp
	if m.Particao.EntradasPublicas != "" {
		rxEnt = regexp.MustCompile(m.Particao.EntradasPublicas)
	}
	partes := mapa.Particionar(m.Particao.Raiz, arv, m.Particao.Extensoes, reinc, rxEnt, m.Particao.MaxEntradasPublicas)
	r := &mapaPronto{esq: esq, mp: mp, partes: partes, porParte: mapa.ArquivosPorParte(partes, esq), dir: dir, fonteDir: fonteDir}
	if comCadeias {
		r.errCad = func() error {
			idx, err := mapa.LerIndiceArquivo(filepath.Join(dir, "indice.jsonl"), "")
			if err != nil {
				return err
			}
			g, err := mapa.NovoGrafo(idx, mp, m, fonteDir)
			if err != nil {
				return err
			}
			r.cadeias = g.Cadeias()
			r.estat = g.Estatistica(len(r.cadeias))
			return gravarJSON(filepath.Join(dir, "cadeias.json"), map[string]any{"tag": tag, "cadeias": r.cadeias, "estatistica": r.estat,
				"limites": map[string]int{"profundidade": m.Grafo.Profundidade, "max_ambiguo": m.Grafo.MaxAmbiguo, "componentes_minimos": m.Grafo.ComponentesMinimos}})
		}()
	}
	for arq, v := range map[string]any{"mapa.json": mp, "partes.json": partes} {
		if err := gravarJSON(filepath.Join(dir, arq), v); err != nil {
			return nil, err
		}
	}
	return r, nil
}

func (w *Worker) mapaDaTag(ctx context.Context, j *fila.Job, a *Alvo, cp *corpus.Corpus, tag string, comCadeias bool) (*ResumoMapa, error) {
	m := a.Man
	mpr, err := w.construirMapa(ctx, j, a, cp, tag, comCadeias)
	if err != nil {
		return nil, err
	}
	if mpr.errCad != nil {
		return nil, mpr.errCad
	}
	esq, mp, partes, porParte := mpr.esq, mpr.mp, mpr.partes, mpr.porParte
	tam := map[string]int64{}
	for rel, f := range esq.Fichas {
		tam[rel] = f.Tamanho
	}
	orc := int64(m.Mapa.OrcamentoCodigo)
	antigo := mapa.SimularVisitas(partes, porParte, tam, nil, orc, 5000)
	novo := mapa.SimularVisitas(partes, porParte, tam, mp.Notas(), orc, 5000)
	var itens []mapa.ItemRetro
	for _, x := range cp.ItensRetro(m.Corpus.ExtrasRetro) {
		itens = append(itens, mapa.ItemRetro{CVE: x.CVE, Titulo: x.Titulo, VersoesAfetadas: x.VersoesAfetadas, Arquivos: x.Arquivos, Fonte: x.Fonte})
	}
	ext := ""
	if len(m.Fonte.Extensoes) > 0 {
		ext = m.Fonte.Extensoes[0]
	}
	alvos := mapa.AlvosRetro(itens, tag, func(r string) bool { return esq.Fichas[r] != nil }, ext)
	retro := mapa.Retro(mp, antigo, novo, nil, alvos)
	res := &ResumoMapa{Acoplador: m.Nome, Tag: tag, Arquivos: len(mp.Arquivos), ComAlcancePadrao: mp.Resumo.ComAlcancePadrao,
		Partes: len(partes), Top: mp.Resumo.Top, Retro: &retro, Pasta: w.rel(mpr.dir), Formula: mp.Resumo.Formula}
	if comCadeias {
		res.Cadeias, res.EstatisticaGrafo = len(mpr.cadeias), mpr.estat
	}
	for arq, v := range map[string]any{"retro.json": retro, "simulacao.json": map[string]any{"antigo": antigo, "mapa": novo}} {
		if err := gravarJSON(filepath.Join(mpr.dir, arq), v); err != nil {
			return nil, err
		}
	}
	return res, nil
}

func (w *Worker) gravarMapa(ctx context.Context, j *fila.Job, a *Alvo, tag, tipo, pasta string, resumo any) {
	b, _ := json.Marshal(resumo)
	_, err := w.DB.ExecContext(context.WithoutCancel(ctx), `INSERT INTO mapa (acoplador_id, tag, tipo, resumo_json, pasta, job_id, criado_em) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		a.Reg.ID, tag, tipo, string(b), pasta, j.ID, store.Agora())
	if err != nil {
		w.Log.Error("gravar mapa", "erro", err)
	}
}

type paramsMapa struct {
	Acoplador string `json:"acoplador"`
	Tag       string `json:"tag"`
	Atualizar bool   `json:"atualizar"`
	Baixar    bool   `json:"baixar_advisories"`
	SemCadeia bool   `json:"sem_cadeias"`
}

func lerParamsMapa(j *fila.Job) (paramsMapa, error) {
	var p paramsMapa
	if err := json.Unmarshal(j.Parametros, &p); err != nil {
		return p, fmt.Errorf("parâmetros ilegíveis: %w", err)
	}
	if p.Acoplador == "" {
		return p, fmt.Errorf("parâmetro acoplador é obrigatório")
	}
	return p, nil
}

// Mapa monta o mapa de UMA tag: fonte, índice, alcance, nota, partição, cadeias e o retro-teste
// daquela tag.
func Mapa(ctx context.Context, w *Worker, j *fila.Job) (any, error) {
	p, err := lerParamsMapa(j)
	if err != nil {
		return nil, err
	}
	if err := fonte.ValidarRef(p.Tag); err != nil {
		return nil, err
	}
	a, err := w.prepararAlvo(ctx, j, p.Acoplador, p.Atualizar)
	if err != nil {
		return nil, err
	}
	cp, _, err := w.corpusDe(ctx, j, a, p.Baixar)
	if err != nil {
		return nil, err
	}
	res, err := w.mapaDaTag(ctx, j, a, cp, p.Tag, !p.SemCadeia)
	if err != nil {
		return nil, err
	}
	w.gravarMapa(ctx, j, a, p.Tag, "mapa", res.Pasta, res)
	return res, nil
}

// MapaRetroTodas: o teste retroativo só estático em toda tag anterior a uma correção do corpus.
func MapaRetroTodas(ctx context.Context, w *Worker, j *fila.Job) (any, error) {
	p, err := lerParamsMapa(j)
	if err != nil {
		return nil, err
	}
	a, err := w.prepararAlvo(ctx, j, p.Acoplador, p.Atualizar)
	if err != nil {
		return nil, err
	}
	cp, _, err := w.corpusDe(ctx, j, a, p.Baixar)
	if err != nil {
		return nil, err
	}
	tags := cp.TagsRetro()
	mapa.OrdenarTags(tags)
	resultados := map[string]mapa.ResultadoRetro{}
	var falhas []mapa.FalhaRetro
	for i, t := range tags {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		w.registrar(ctx, j, "info", fmt.Sprintf("retro %d/%d: %s", i+1, len(tags), t))
		res, err := w.mapaDaTag(ctx, j, a, cp, t, false)
		if err != nil {
			msg := err.Error()
			if len(msg) > 200 {
				msg = msg[:200]
			}
			falhas = append(falhas, mapa.FalhaRetro{Tag: t, Erro: msg})
			continue
		}
		resultados[t] = *res.Retro
	}
	rt := mapa.AgregarRetroTodas(tags, resultados, falhas)
	pasta := filepath.Join(w.Cfg.Dados, "mapas", a.Man.Nome)
	if err := gravarJSON(filepath.Join(pasta, "retro-todas.json"), rt); err != nil {
		return nil, err
	}
	w.gravarMapa(ctx, j, a, "*", "retro_todas", w.rel(pasta), rt)
	return rt, nil
}
