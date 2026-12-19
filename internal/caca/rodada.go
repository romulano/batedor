package caca

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"batedor/internal/acoplador"
	"batedor/internal/corpus"
	"batedor/internal/lab"
	"batedor/internal/mapa"
	"batedor/internal/nucleo"
)

// Params da rodada (o que o dono escolhe no site ou na linha de comando).
type Params struct {
	Acoplador        string  `json:"acoplador"`
	Versao           string  `json:"versao,omitempty"` // "" | "13" | "13.37.0"
	DesdeAMaisAntiga bool    `json:"desde_a_mais_antiga,omitempty"`
	Horas            float64 `json:"horas"`
	PararNoPrimeiro  bool    `json:"parar_no_primeiro,omitempty"`
	Memoria          bool    `json:"memoria,omitempty"`     // grava
	MemoriaUse       bool    `json:"memoria_use,omitempty"` // usa
	RefazerLab       bool    `json:"refazer_lab,omitempty"`
	SemSobMedida     bool    `json:"sem_sob_medida,omitempty"`
	SemMapa          bool    `json:"sem_mapa,omitempty"`
	CadeiasACada     *int    `json:"cadeias_a_cada,omitempty"` // nil = 3; 0 desliga
	MaxConsertos     *int    `json:"max_consertos,omitempty"`  // nil = 2
	SemComprovacao   bool    `json:"sem_comprovacao,omitempty"`
	SemReproducao    bool    `json:"sem_reproducao,omitempty"`
	SemRede          bool    `json:"sem_rede,omitempty"`
	// Reencontro: esconde do repertório "conhecidas" as CVEs do corpus que afetam a tag caçada,
	// para medir se o ciclo as reencontra (a etapa 8 rotula CONHECIDA). Prova de método.
	Reencontro bool `json:"reencontro,omitempty"`
	// Partes: foco opcional (nomes de parte da partição). Vazio = todas.
	Partes []string `json:"partes,omitempty"`
}

// Validar os limites que valem para qualquer origem do pedido.
func (p *Params) Validar() error {
	if p.Acoplador == "" {
		return fmt.Errorf("acoplador é obrigatório")
	}
	if p.Horas <= 0 || p.Horas > 72 {
		return fmt.Errorf("horas fora de (0, 72]")
	}
	if p.CadeiasACada != nil && (*p.CadeiasACada < 0 || *p.CadeiasACada > 50) {
		return fmt.Errorf("cadeias_a_cada fora de 0–50")
	}
	if p.MaxConsertos != nil && (*p.MaxConsertos < 0 || *p.MaxConsertos > 6) {
		return fmt.Errorf("max_consertos fora de 0–6")
	}
	if len(p.Partes) > 64 {
		return fmt.Errorf("partes demais (máx. 64)")
	}
	for _, x := range p.Partes {
		if x == "" || len(x) > 80 || strings.ContainsAny(x, "/\\\x00\n") {
			return fmt.Errorf("parte inválida: %q", x)
		}
	}
	return nil
}

func (p *Params) cadeias() int {
	if p.CadeiasACada == nil {
		return 3
	}
	return *p.CadeiasACada
}

func (p *Params) consertos() int {
	if p.MaxConsertos == nil {
		return 2
	}
	return *p.MaxConsertos
}

// Contagem da rodada.
type Contagem struct {
	Hipoteses         int `json:"hipoteses"`
	CortadasNoRevisor int `json:"cortadas_no_revisor"`
	Submetidas        int `json:"submetidas"`
	Comprovados       int `json:"comprovados"`
	Chamadas          int `json:"chamadas"`
	Indisponiveis     int `json:"indisponiveis"`
}

// InfoReencontro: as CVEs escondidas do ciclo nesta tag (o laudo as lista).
type InfoReencontro struct {
	Tag        string   `json:"tag"`
	Escondidas []string `json:"escondidas"`
}

// RelogioRodada: horas de CAÇA (a espera por limite de modelo não conta).
type RelogioRodada struct {
	HorasPedidas float64 `json:"horas_pedidas"`
	CorridoH     float64 `json:"corrido_h"`
	RestanteH    float64 `json:"restante_h"`
	EmEsperaH    float64 `json:"em_espera_de_limite_h"`
}

type PorParte struct {
	Ciclos         int          `json:"ciclos"`
	Hipoteses      int          `json:"hipoteses"`
	ArquivosVistos int          `json:"arquivos_vistos"`
	Restam         *int         `json:"restam"`
	Cadeia         *mapa.Cadeia `json:"cadeia,omitempty"`
}

type InfoMapa struct {
	Estado           string     `json:"estado"`
	PorQue           string     `json:"por_que,omitempty"`
	Arquivos         int        `json:"arquivos,omitempty"`
	ComAlcancePadrao int        `json:"com_alcance_padrao,omitempty"`
	Classificados    int        `json:"classificados_pelo_modelo"`
	Formula          string     `json:"formula,omitempty"`
	Top              []mapa.Top `json:"top,omitempty"`
}

type InfoCadeias struct {
	Estado      string         `json:"estado"`
	PorQue      string         `json:"por_que,omitempty"`
	Total       int            `json:"total"`
	ACada       int            `json:"a_cada"`
	Estatistica map[string]int `json:"estatistica,omitempty"`
	Feitas      []string       `json:"feitas"`
}

type InfoMemoria struct {
	Gravando bool   `json:"gravando"`
	Usando   bool   `json:"usando"`
	Arquivo  string `json:"arquivo,omitempty"`
}

type PendenteDaMemoria struct {
	Parte     string   `json:"parte"`
	Hipoteses int      `json:"hipoteses"`
	Vereditos []string `json:"vereditos"`
}

// Estado vivo da rodada: estado.json, o laudo e o site leem isto.
type Estado struct {
	Rodada             int64                `json:"rodada"`
	Execucao           string               `json:"execucao"`
	Acoplador          string               `json:"acoplador"`
	Alvo               string               `json:"alvo"`
	Inicio             string               `json:"inicio"`
	Estado             string               `json:"estado"`
	Reencontro         *InfoReencontro      `json:"reencontro,omitempty"`
	Partes             []string             `json:"partes_em_foco,omitempty"`
	Fase               string               `json:"fase,omitempty"`
	FaseDesde          string               `json:"fase_desde,omitempty"`
	Params             Params               `json:"params"`
	Ciclos             int                  `json:"ciclos"`
	Itens              []*Item              `json:"itens"`
	PorParte           map[string]*PorParte `json:"por_parte"`
	ArquivosVistos     map[string][]string  `json:"arquivos_vistos"`
	Tentado            map[string][]string  `json:"tentado"`
	OrdemDeCaca        []string             `json:"ordem_de_caca"`
	EscolhaDaVersao    string               `json:"escolha_da_versao"`
	Versoes            *Versoes             `json:"versoes,omitempty"`
	TagAtual           string               `json:"tag_atual,omitempty"`
	Contagem           Contagem             `json:"contagem"`
	PartesTocadas      []string             `json:"partes_tocadas"`
	PartesNoTotal      int                  `json:"partes_no_total,omitempty"`
	LabSobMedida       bool                 `json:"lab_sob_medida"`
	Lab                *lab.Pronto          `json:"lab,omitempty"`
	Mapa               *InfoMapa            `json:"mapa,omitempty"`
	Cadeias            *InfoCadeias         `json:"cadeias,omitempty"`
	Memoria            *InfoMemoria         `json:"memoria,omitempty"`
	MemoriaAplicada    *AplicacaoMemoria    `json:"memoria_aplicada,omitempty"`
	PendentesDaMemoria []PendenteDaMemoria  `json:"pendentes_da_memoria,omitempty"`
	Passadas           int                  `json:"passadas,omitempty"`
	HipoteseAtual      *HipoteseAtual       `json:"hipotese_atual"`
	Relogio            RelogioRodada        `json:"relogio"`
	Modelos            any                  `json:"modelos,omitempty"`
	Comprovacao        any                  `json:"comprovacao,omitempty"`
	Reproducao         any                  `json:"reproducao,omitempty"`
	Fim                string               `json:"fim,omitempty"`
}

// MapaVersao: o que a etapa 2 entrega para uma tag.
type MapaVersao struct {
	Mapa             *mapa.Mapa
	Partes           []mapa.Parte
	ArquivosPorParte map[string][]string
	Cadeias          []mapa.Cadeia
	Estatistica      map[string]int
	ErroCadeias      error
}

// Rodada: o relógio. Só volta quando o tempo acaba ou uma das paradas dispara:
//  1. o tempo pedido acabou; 2. parar_no_primeiro e apareceu COMPROVADO; 3. o dono mandou parar.
//
// Ciclo vazio NÃO para a rodada. Falha de chamada NÃO para a rodada. Parte esgotada passa para a
// próxima; versão esgotada passa para a próxima; versões esgotadas recomeçam com o registro do que
// já foi tentado — que é o que faz a segunda passada mudar de ângulo.
type Rodada struct {
	ID       int64
	Execucao string
	Dir      string // pasta da rodada ($DADOS/rodadas/<execucao>)
	Dados    string
	P        Params
	Man      *acoplador.Manifesto
	Papeis   *Papeis
	Lab      Executor
	Corpus   *corpus.Corpus
	Tags     []string
	Hoje     time.Time

	PrepararLab   func(ctx context.Context, tag string, refazer bool) (*lab.Pronto, error)
	MapaDaVersao  func(ctx context.Context, tag string, pronto *lab.Pronto, comCadeias bool) (*MapaVersao, error)
	Persistir     func(e *Estado, novos []*Item) // banco: linha da rodada e itens novos
	Parar         func() bool                    // o dono pediu parada?
	TempoEmEspera func() time.Duration
	Chamadas      func() int // chamadas que responderam (desde o começo da rodada)
	Modelos       func() any
	Comprovar     func(ctx context.Context, e *Estado) // etapa 8/9 (fora do relógio); nil = não há
	Dormir        func(ctx context.Context, d time.Duration)

	mu       sync.Mutex
	e        *Estado
	fimEm    time.Time
	inicio   time.Time
	gravados int
}

func gravarAtomico(arq string, v any) error {
	if err := os.MkdirAll(filepath.Dir(arq), 0o750); err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	tmp := arq + ".tmp"
	if err := os.WriteFile(tmp, b, 0o640); err != nil {
		return err
	}
	return os.Rename(tmp, arq)
}

func escreverAtomico(arq, texto string) error {
	tmp := arq + ".tmp"
	if err := os.WriteFile(tmp, []byte(texto), 0o640); err != nil {
		return err
	}
	return os.Rename(tmp, arq)
}

// Estado devolve uma cópia rasa do estado (para o site/CLI no mesmo processo).
func (r *Rodada) Estado() *Estado {
	r.mu.Lock()
	defer r.mu.Unlock()
	c := *r.e
	return &c
}

func (r *Rodada) relogio() RelogioRodada {
	esp := time.Duration(0)
	if r.TempoEmEspera != nil {
		esp = r.TempoEmEspera()
	}
	agora := time.Now()
	pedido := time.Duration(r.P.Horas * float64(time.Hour))
	caca := min(pedido, max(0, agora.Sub(r.inicio)-esp))
	rest := max(0, r.fimEm.Add(esp).Sub(agora))
	h := func(d time.Duration) float64 { return float64(int64(d.Hours()*100+0.5)) / 100 }
	return RelogioRodada{HorasPedidas: r.P.Horas, CorridoH: h(caca), RestanteH: h(rest), EmEsperaH: h(esp)}
}

func (r *Rodada) noRelogio() bool {
	esp := time.Duration(0)
	if r.TempoEmEspera != nil {
		esp = r.TempoEmEspera()
	}
	return time.Now().Before(r.fimEm.Add(esp))
}

// gravar: estado.json, laudo.md e o banco — sempre juntos, sempre atômicos.
func (r *Rodada) gravar() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.gravarSemTrava()
}

func (r *Rodada) gravarSemTrava() {
	e := r.e
	e.Relogio = r.relogio()
	if r.Modelos != nil {
		e.Modelos = r.Modelos()
	}
	if r.Chamadas != nil {
		e.Contagem.Chamadas = r.Chamadas()
	}
	_ = gravarAtomico(filepath.Join(r.Dir, "estado.json"), e)
	_ = escreverAtomico(filepath.Join(r.Dir, "laudo.md"), Laudo(e, r.Man))
	if r.Persistir != nil {
		novos := e.Itens[r.gravados:]
		r.Persistir(e, novos)
		r.gravados = len(e.Itens)
	}
}

// Fase muda a fase mostrada no painel (as etapas 8/9 usam).
func (r *Rodada) Fase(t string) { r.fase(t) }

// Gravar regrava estado.json e laudo.md (depois das etapas 8/9).
func (r *Rodada) Gravar() {
	r.mu.Lock()
	r.gravarSemTrava()
	r.mu.Unlock()
}

func (r *Rodada) fase(t string) {
	r.mu.Lock()
	r.e.Fase = t
	r.e.FaseDesde = agoraISO()
	r.gravarSemTrava()
	r.mu.Unlock()
}

func (r *Rodada) atual(h *HipoteseAtual) {
	r.mu.Lock()
	if h != nil {
		c := *h
		r.e.HipoteseAtual = &c
	} else {
		r.e.HipoteseAtual = nil
	}
	r.mu.Unlock()
}

func (r *Rodada) dormir(ctx context.Context, d time.Duration) {
	if r.Dormir != nil {
		r.Dormir(ctx, d)
		return
	}
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// encerrar: fim da caça — e começo da etapa 8, que NÃO está no relógio (decisão do dono,
// 24/11/2026: "ele tem 2 horas + tempo de comprovação"). Parada pelo dono também comprova o que
// já foi achado. Interrupção do worker não comprova (não há como terminar).
func (r *Rodada) encerrar(ctx context.Context, motivo string) *Estado {
	r.mu.Lock()
	r.e.Estado = motivo
	r.e.HipoteseAtual = nil
	r.gravarSemTrava()
	r.mu.Unlock()
	interrompida := ctx.Err() != nil
	n := 0
	for _, it := range r.e.Itens {
		if it.Veredito == nucleo.Comprovado {
			n++
		}
	}
	switch {
	case interrompida:
		r.e.Comprovacao = map[string]string{"estado": "nao_avaliado", "por_que": "a rodada foi interrompida antes da etapa 8"}
	case r.P.SemComprovacao:
		r.e.Comprovacao = map[string]string{"estado": "desligada", "por_que": "rodada pedida sem comprovação"}
	case n == 0:
		r.e.Comprovacao = map[string]string{"estado": "nada a comprovar", "por_que": "nenhum achado COMPROVADO nesta rodada"}
	case r.Comprovar == nil:
		r.e.Comprovacao = map[string]string{"estado": "nao_avaliado", "por_que": "a etapa 8 não está disponível neste Batedor"}
	default:
		r.mu.Lock()
		r.e.Estado = fmt.Sprintf("%s · comprovando %d achado(s)", motivo, n)
		r.mu.Unlock()
		r.fase(fmt.Sprintf("etapa 8 — comprovação de %d achado(s) (fora do relógio da caça)", n))
		r.Comprovar(ctx, r.e)
	}
	r.mu.Lock()
	r.e.Estado = motivo
	r.e.Fase = "encerrada"
	r.e.Fim = agoraISO()
	r.gravarSemTrava()
	r.mu.Unlock()
	return r.e
}

// Iniciar prepara o estado (antes de Rodar, para quem chama já ter algo para mostrar).
func (r *Rodada) Iniciar() {
	r.inicio = time.Now()
	r.fimEm = r.inicio.Add(time.Duration(r.P.Horas * float64(time.Hour)))
	r.e = &Estado{Rodada: r.ID, Execucao: r.Execucao, Acoplador: r.Man.Nome, Alvo: r.Man.Repositorio.Nome, Inicio: agoraISO(), Partes: r.P.Partes,
		Estado: "rodando", Params: r.P, Itens: []*Item{}, PorParte: map[string]*PorParte{}, ArquivosVistos: map[string][]string{},
		Tentado: map[string][]string{}, OrdemDeCaca: []string{}, PartesTocadas: []string{}, LabSobMedida: !r.P.SemSobMedida}
}

// Rodar é a rodada inteira. Erro só para o que impede começar (versão, corpus); dali em diante
// tudo vira estado e laudo.
func (r *Rodada) Rodar(ctx context.Context) (*Estado, error) {
	if r.e == nil {
		r.Iniciar()
	}
	if err := os.MkdirAll(r.Dir, 0o750); err != nil {
		return nil, err
	}
	hoje := r.Hoje
	if hoje.IsZero() {
		hoje = time.Now()
	}
	vs := VersoesSuportadas(r.Man, r.Tags, hoje)
	escolha, alvos, err := EscolherAlvos(r.Man, vs, r.Tags, r.P.Versao, r.P.DesdeAMaisAntiga)
	r.e.Versoes = &vs
	if err != nil {
		r.e.Estado = "erro: " + err.Error()
		r.gravar()
		return r.e, err
	}
	r.e.EscolhaDaVersao = escolha
	for _, a := range alvos {
		r.e.OrdemDeCaca = append(r.e.OrdemDeCaca, a.Versao)
	}
	_ = gravarAtomico(filepath.Join(r.Dir, "corpus.json"), r.Corpus)
	r.gravar()

	for _, alvo := range alvos {
		if !r.noRelogio() {
			break
		}
		motivo, fim := r.versao(ctx, alvo, len(alvos))
		if fim {
			return r.encerrar(ctx, motivo), nil
		}
	}
	if ctx.Err() != nil {
		return r.encerrar(ctx, "interrompida"), nil
	}
	return r.encerrar(ctx, "relógio encerrado"), nil
}

func (r *Rodada) vocabulario() string {
	type kv struct {
		k string
		n int
	}
	var l []kv
	for k, n := range r.Corpus.VocabularioDeClasse {
		l = append(l, kv{k, n})
	}
	sort.Slice(l, func(i, j int) bool {
		if l[i].n != l[j].n {
			return l[i].n > l[j].n
		}
		return l[i].k < l[j].k
	})
	var ls []string
	for _, x := range l {
		ls = append(ls, fmt.Sprintf("- %s (%dx)", x.k, x.n))
	}
	if len(ls) == 0 {
		return "(sem corpus)"
	}
	return strings.Join(ls, "\n")
}

// versao caça uma tag até o relógio acabar (ou a versão ser coberta e haver outra esperando).
// Devolve (motivo, true) quando a rodada tem de encerrar.
func (r *Rodada) versao(ctx context.Context, alvo AlvoVersao, nAlvos int) (string, bool) {
	tag := alvo.OQueCacar
	r.mu.Lock()
	r.e.TagAtual = tag
	r.mu.Unlock()
	modo := "(reaproveitando o lab da tag, se houver)"
	if r.P.RefazerLab {
		modo = "(do zero: extraindo a tag e instalando as dependências)"
	}
	r.fase("preparando o lab de " + tag + " " + modo)
	pronto, err := r.PrepararLab(ctx, tag, r.P.RefazerLab)
	if err != nil {
		r.mu.Lock()
		r.e.Itens = append(r.e.Itens, &Item{N: len(r.e.Itens) + 1, Parte: "-", Tag: tag, Estado: nucleo.ItemIndisponivel,
			Veredito: nucleo.Indisponivel, PorQue: "lab de " + tag + " não subiu: " + err.Error()})
		r.e.Contagem.Indisponiveis++
		r.gravarSemTrava()
		r.mu.Unlock()
		if ctx.Err() != nil {
			return "interrompida", true
		}
		return "", false
	}
	r.mu.Lock()
	r.e.Lab = pronto
	r.mu.Unlock()

	r.fase("mapa de " + tag + ": esqueleto, alcance e partição")
	mv, err := r.MapaDaVersao(ctx, tag, pronto, !r.P.SemMapa && r.P.cadeias() > 0 && r.Papeis.P.Grupos["cadeia"])
	if err != nil {
		r.mu.Lock()
		r.e.Itens = append(r.e.Itens, &Item{N: len(r.e.Itens) + 1, Parte: "-", Tag: tag, Estado: nucleo.ItemIndisponivel,
			Veredito: nucleo.Indisponivel, PorQue: "partição de " + tag + " falhou: " + err.Error()})
		r.e.Contagem.Indisponiveis++
		r.gravarSemTrava()
		r.mu.Unlock()
		return "", false
	}
	var mp *mapa.Mapa
	if !r.P.SemMapa {
		mp = mv.Mapa
	}
	r.mu.Lock()
	r.e.PartesNoTotal = len(mv.Partes)
	if mp != nil {
		r.e.Mapa = &InfoMapa{Estado: "pronto", Arquivos: len(mp.Arquivos), ComAlcancePadrao: mp.Resumo.ComAlcancePadrao,
			Classificados: mp.Resumo.ClassificadosModelo, Formula: mp.Resumo.Formula, Top: mp.Resumo.Top}
	} else {
		r.e.Mapa = &InfoMapa{Estado: "desligado", PorQue: "rodada pedida sem mapa: ordem de reincidência"}
	}
	var cad []mapa.Cadeia
	switch {
	case mp == nil || r.P.cadeias() == 0:
	case !r.Papeis.P.Grupos["cadeia"]:
		r.e.Cadeias = &InfoCadeias{Estado: "indisponivel", PorQue: "o acoplador não tem os prompts de cadeia", Feitas: []string{}}
	case mv.ErroCadeias != nil:
		r.e.Cadeias = &InfoCadeias{Estado: "indisponivel", PorQue: mv.ErroCadeias.Error(), Feitas: []string{}}
	default:
		cad = mv.Cadeias
		feitas := []string{}
		if r.e.Cadeias != nil {
			feitas = r.e.Cadeias.Feitas
		}
		r.e.Cadeias = &InfoCadeias{Estado: "pronto", Total: len(cad), ACada: r.P.cadeias(), Estatistica: mv.Estatistica, Feitas: feitas}
	}
	r.mu.Unlock()

	// memória entre rodadas
	var mem *Memoria
	if r.P.Memoria || r.P.MemoriaUse {
		mem = CarregarMemoria(r.Dados, r.Man.Nome, tag)
		r.mu.Lock()
		if r.P.MemoriaUse {
			a := mem.Aplicar(r.e)
			r.e.MemoriaAplicada = &a
		}
		r.e.Memoria = &InfoMemoria{Gravando: r.P.Memoria, Usando: r.P.MemoriaUse, Arquivo: mem.arquivo}
		r.mu.Unlock()
	}
	c := &Contexto{Man: r.Man, Papeis: r.Papeis, Lab: r.Lab, Pronto: pronto, Tag: tag, Versao: alvo.Versao, Corpus: r.Corpus,
		Vocabulario: r.vocabulario(), Mapa: mp, ArquivosPorParte: mv.ArquivosPorParte, SobMedida: !r.P.SemSobMedida,
		MaxConsertos: r.P.consertos(), Paralelas: 4, DirExec: r.Dir, Rotulo: fmt.Sprintf("rodada-%d", r.ID),
		Fase: r.fase, Atual: r.atual, Reencontro: r.P.Reencontro}
	if r.P.Reencontro {
		esc := c.Escondidas()
		r.mu.Lock()
		r.e.Reencontro = &InfoReencontro{Tag: tag, Escondidas: esc}
		r.mu.Unlock()
	}
	if r.P.MemoriaUse {
		c.Memoria = mem
	}
	if len(r.P.Partes) > 0 {
		ok := 0
		for _, p := range mv.Partes {
			if r.noFoco(p.Parte) {
				ok++
			}
		}
		if ok == 0 {
			return fmt.Sprintf("nenhuma das partes pedidas (%s) existe na partição de %s", strings.Join(r.P.Partes, ", "), tag), true
		}
	}
	var nota map[string]float64
	if mp != nil {
		nota = mp.Notas()
	}
	modo = "ordem de reincidência"
	if nota != nil {
		modo = "ordem pelo MAPA"
	}
	if len(cad) > 0 {
		modo += fmt.Sprintf("; 1 ciclo de cadeia a cada %d (%d cadeias)", r.P.cadeias(), len(cad))
	}
	r.fase(fmt.Sprintf("%d partes prontas; %s", len(mv.Partes), modo))

	absorver := func(nome string, res *ResultadoCiclo) {
		r.mu.Lock()
		defer r.mu.Unlock()
		e := r.e
		e.Ciclos++
		pp := e.PorParte[nome]
		if pp == nil {
			pp = &PorParte{}
			e.PorParte[nome] = pp
		}
		pp.Ciclos++
		pp.ArquivosVistos += len(res.Arquivos)
		pp.Restam = res.RestamArquivos
		if res.Cadeia != nil {
			pp.Cadeia = res.Cadeia
		}
		// ciclo cuja HIPÓTESE falhou não conta como leitura: os arquivos voltam
		if !(res.Estado == "indisponivel" && len(res.Itens) == 0) {
			e.ArquivosVistos[nome] = append(e.ArquivosVistos[nome], res.Arquivos...)
		}
		if !strings.HasPrefix(nome, "cadeia:") && !contemTexto(e.PartesTocadas, nome) {
			e.PartesTocadas = append(e.PartesTocadas, nome)
		}
		if res.Estado == "indisponivel" {
			e.Contagem.Indisponiveis++
			e.Itens = append(e.Itens, &Item{N: len(e.Itens) + 1, Parte: nome, Tag: tag, Estado: nucleo.ItemIndisponivel,
				Veredito: nucleo.Indisponivel, PorQue: res.PorQue})
		}
		for _, it := range res.Itens {
			it.N = len(e.Itens) + 1
			it.Parte = nome
			if mem != nil && r.P.Memoria {
				mem.Registrar(nome, it, r.Execucao)
			}
			e.Contagem.Hipoteses++
			pp.Hipoteses++
			e.Tentado[nome] = append(e.Tentado[nome], it.Hipotese.Classe+" em "+it.Hipotese.Onde)
			switch it.Estado {
			case nucleo.ItemCortadoNoRevisor:
				e.Contagem.CortadasNoRevisor++
			case nucleo.ItemAvaliado:
				e.Contagem.Submetidas++
			case nucleo.ItemIndisponivel:
				e.Contagem.Indisponiveis++
			}
			if it.Veredito == nucleo.Comprovado {
				e.Contagem.Comprovados++
			}
			e.Itens = append(e.Itens, it)
		}
		if mem != nil && r.P.Memoria {
			mem.AbsorverCobertura(e.ArquivosVistos)
			if !contemTexto(mem.Rodadas, r.Execucao) {
				mem.Rodadas = append(mem.Rodadas, r.Execucao)
			}
			_ = mem.Salvar()
		}
		e.HipoteseAtual = nil
		r.gravarSemTrava()
	}

	// PENDENTES da memória: o que a rodada anterior deixou sem medir volta antes da caça nova
	if mem != nil && r.P.MemoriaUse {
		grupos := map[string][]*MemoriaHip{}
		var ordem []string
		for _, d := range mem.Pendentes() {
			p := d.Parte
			if p == "" {
				p = "?"
			}
			if _, ok := grupos[p]; !ok {
				ordem = append(ordem, p)
			}
			grupos[p] = append(grupos[p], d)
		}
		for _, p := range ordem {
			if r.parar(ctx) {
				return r.motivoParada(ctx), true
			}
			res := c.CicloPendentes(ctx, r.e.Ciclos+1, p, grupos[p])
			absorver(p, res)
			var vs []string
			for _, it := range res.Itens {
				v := it.Veredito
				if v == "" {
					v = it.Estado
				}
				vs = append(vs, v)
			}
			r.mu.Lock()
			r.e.PendentesDaMemoria = append(r.e.PendentesDaMemoria, PendenteDaMemoria{p, len(grupos[p]), vs})
			r.mu.Unlock()
		}
	}

	const minimoPorCiclo = 2 * time.Second
	hipNoInicioDaPassada := r.e.Contagem.Hipoteses
	for r.noRelogio() {
		if r.parar(ctx) {
			return r.motivoParada(ctx), true
		}
		var res *ResultadoCiclo
		var nome string
		feitas := []string{}
		if r.e.Cadeias != nil {
			feitas = r.e.Cadeias.Feitas
		}
		var pendentes []mapa.Cadeia
		for _, x := range cad {
			foco := len(r.P.Partes) == 0
			for _, cp := range x.Componentes {
				foco = foco || r.noFoco(cp)
			}
			if foco && !contemTexto(feitas, x.ID) {
				pendentes = append(pendentes, x)
			}
		}
		k := r.P.cadeias()
		t0 := time.Now()
		if len(pendentes) > 0 && k > 0 && r.e.Ciclos%k == k-1 {
			cd := pendentes[0]
			res = c.CicloCadeia(ctx, r.e.Ciclos+1, cd, r.e.Tentado["cadeia:"+cd.ID])
			r.mu.Lock()
			r.e.Cadeias.Feitas = append(r.e.Cadeias.Feitas, cd.ID)
			r.mu.Unlock()
			nome = res.Parte
		} else {
			livres := r.partesLivres(mv)
			if len(livres) == 0 {
				// todas as partes esgotadas: a versão foi coberta neste ângulo
				r.mu.Lock()
				semNada := r.e.Contagem.Hipoteses == hipNoInicioDaPassada
				r.e.Passadas++
				r.e.ArquivosVistos = map[string][]string{}
				hipNoInicioDaPassada = r.e.Contagem.Hipoteses
				r.gravarSemTrava()
				r.mu.Unlock()
				if nAlvos > 1 {
					return "", false
				}
				if semNada {
					// uma passada INTEIRA sem hipótese nova: insistir só repetiria a pergunta
					return fmt.Sprintf("cobertura esgotada: a passada %d inteira não levantou hipótese nova", r.e.Passadas), true
				}
				continue
			}
			c.Passada = r.e.Passadas
			vistos := map[string]map[string]bool{}
			ciclos := map[string]int{}
			for _, p := range livres {
				vistos[p.Parte] = setDe(r.e.ArquivosVistos[p.Parte])
				if pp := r.e.PorParte[p.Parte]; pp != nil {
					ciclos[p.Parte] = pp.Ciclos
				}
			}
			parte := mapa.EscolherParte(livres, mv.ArquivosPorParte, vistos, ciclos, nota)
			res = c.CicloParte(ctx, r.e.Ciclos+1, parte, vistos[parte.Parte], r.e.Tentado[parte.Parte])
			nome = parte.Parte
			if res.Estado == "parte_esgotada" {
				continue
			}
		}
		absorver(nome, res)
		if time.Since(t0) < minimoPorCiclo {
			// freio: ciclo que volta em menos de 2 s não trabalhou; sem pausa vira laço quente
			r.dormir(ctx, minimoPorCiclo)
		}
		if r.P.PararNoPrimeiro {
			for _, it := range res.Itens {
				if it.Veredito == nucleo.Comprovado {
					return "parou no primeiro comprovado", true
				}
			}
		}
	}
	if ctx.Err() != nil {
		return "interrompida", true
	}
	return "", false
}

func (r *Rodada) parar(ctx context.Context) bool {
	return ctx.Err() != nil || (r.Parar != nil && r.Parar())
}

func (r *Rodada) motivoParada(ctx context.Context) string {
	if ctx.Err() != nil {
		return "interrompida"
	}
	return "parado pelo dono"
}

// partesLivres: partes com algum arquivo ainda não lido nesta passada.
func (r *Rodada) noFoco(parte string) bool {
	return len(r.P.Partes) == 0 || contemTexto(r.P.Partes, parte)
}

func (r *Rodada) partesLivres(mv *MapaVersao) []mapa.Parte {
	var out []mapa.Parte
	for _, p := range mv.Partes {
		if !r.noFoco(p.Parte) {
			continue
		}
		vistos := setDe(r.e.ArquivosVistos[p.Parte])
		for _, a := range mv.ArquivosPorParte[p.Parte] {
			if !vistos[a] {
				out = append(out, p)
				break
			}
		}
	}
	return out
}

func setDe(l []string) map[string]bool {
	s := make(map[string]bool, len(l))
	for _, x := range l {
		s[x] = true
	}
	return s
}

func contemTexto(l []string, v string) bool {
	for _, x := range l {
		if x == v {
			return true
		}
	}
	return false
}
