package caca

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"time"

	"batedor/internal/llm"
	"batedor/internal/nucleo"
)

// Memoria entre rodadas (pedido do dono, 24/11/2026): `memoria` GRAVA tudo que foi testado e
// com que resultado; `memoria_use` LÊ e continua de onde parou, sem repetir hipótese decidida.
//
// A chave é `classe|onde`, normalizada. Não é identidade: a mesma falha com outro CWE vira outra
// chave, e versão nova desloca linhas. Serve para evitar repetição barata — por isso a memória é
// por acoplador E tag, e guarda o mecanismo para quem lê decidir.
type Memoria struct {
	Acoplador      string                 `json:"acoplador"`
	Tag            string                 `json:"tag"`
	CriadaEm       string                 `json:"criada_em"`
	AtualizadaEm   string                 `json:"atualizada_em,omitempty"`
	Hipoteses      map[string]*MemoriaHip `json:"hipoteses"`
	ArquivosVistos map[string][]string    `json:"arquivos_vistos"`
	Rodadas        []string               `json:"rodadas"`
	arquivo        string
}

// MemoriaHip: o desfecho de uma hipótese, com ela inteira (sem isso a pendente não volta ao lab).
type MemoriaHip struct {
	Parte      string    `json:"parte"`
	Onde       string    `json:"onde"`
	Classe     string    `json:"classe"`
	Mecanismo  string    `json:"mecanismo"`
	Efeito     string    `json:"efeito"`
	Veredito   string    `json:"veredito"`
	PorQue     string    `json:"por_que,omitempty"`
	Ancora     string    `json:"ancora,omitempty"`
	Nonce      string    `json:"nonce,omitempty"`
	Execucao   string    `json:"execucao"`
	Quando     string    `json:"quando"`
	VezesVista int       `json:"vezes_vista"`
	Hipotese   Hipotese  `json:"hipotese"`
	Autoria    *llm.Alvo `json:"autoria,omitempty"`
	Revisor    Revisao   `json:"revisor,omitempty"`
	Consertos  int       `json:"consertos,omitempty"`
	Retestes   int       `json:"retestes"`
}

var reArquivoSeguro = regexp.MustCompile(`[^A-Za-z0-9._-]`)

// ArquivoMemoria: $DADOS/memoria/<acoplador>/<tag>.json.
func ArquivoMemoria(dados, acop, tag string) string {
	return filepath.Join(dados, "memoria", reArquivoSeguro.ReplaceAllString(acop, "_"), reArquivoSeguro.ReplaceAllString(tag, "_")+".json")
}

func agoraISO() string { return time.Now().Format("2006-01-02T15:04:05") }

// CarregarMemoria lê a memória (ou começa uma). Ilegível = preservada como .quebrada e nova.
func CarregarMemoria(dados, acop, tag string) *Memoria {
	arq := ArquivoMemoria(dados, acop, tag)
	nova := &Memoria{Acoplador: acop, Tag: tag, CriadaEm: agoraISO(), Hipoteses: map[string]*MemoriaHip{},
		ArquivosVistos: map[string][]string{}, Rodadas: []string{}, arquivo: arq}
	b, err := os.ReadFile(arq)
	if err != nil {
		return nova
	}
	var m Memoria
	if err := json.Unmarshal(b, &m); err != nil {
		_ = os.Rename(arq, arq+".quebrada")
		return nova
	}
	if m.Hipoteses == nil {
		m.Hipoteses = map[string]*MemoriaHip{}
	}
	if m.ArquivosVistos == nil {
		m.ArquivosVistos = map[string][]string{}
	}
	m.arquivo = arq
	return &m
}

// Salvar: atômico (o site lê enquanto a rodada escreve).
func (m *Memoria) Salvar() error {
	m.AtualizadaEm = agoraISO()
	return gravarAtomico(m.arquivo, m)
}

// JaDecidida: a hipótese teve veredito final numa rodada anterior? Indisponível não conta.
func (m *Memoria) JaDecidida(h Hipotese) *MemoriaHip {
	if m == nil {
		return nil
	}
	d := m.Hipoteses[nucleo.ChaveMemoria(h.Classe, h.Onde)]
	if d != nil && nucleo.DecisaoFinal(d.Veredito) {
		return d
	}
	return nil
}

// Registrar o desfecho de um item.
func (m *Memoria) Registrar(parte string, it *Item, execucao string) {
	k := nucleo.ChaveMemoria(it.Hipotese.Classe, it.Hipotese.Onde)
	antes := m.Hipoteses[k]
	if antes == nil {
		antes = &MemoriaHip{}
	}
	ver := it.Veredito
	if ver == "" {
		ver = it.Estado
	}
	pq := it.PorQue
	if pq == "" && it.Revisor != nil {
		pq = it.Revisor.PorQue()
	}
	n := &MemoriaHip{Parte: parte, Onde: it.Hipotese.Onde, Classe: it.Hipotese.Classe, Mecanismo: it.Hipotese.Mecanismo,
		Efeito: it.Hipotese.Efeito, Veredito: ver, PorQue: pq, Ancora: it.Ancora, Nonce: it.Nonce, Execucao: execucao,
		Quando: agoraISO(), VezesVista: antes.VezesVista + 1, Hipotese: it.Hipotese, Autoria: it.Autoria,
		Revisor: it.Revisor, Consertos: it.Consertos, Retestes: antes.Retestes}
	if n.Autoria == nil {
		n.Autoria = antes.Autoria
	}
	if n.Revisor == nil {
		n.Revisor = antes.Revisor
	}
	if it.RetesteDe != "" {
		n.Retestes++
	}
	m.Hipoteses[k] = n
}

// Pendentes: hipóteses que ficaram SEM MEDIR e ainda podem voltar ao lab (pedido do dono,
// 17/12/2026: "eu usei a memória, então ele deve continuar de onde parou").
func (m *Memoria) Pendentes() []*MemoriaHip {
	var out []*MemoriaHip
	var ks []string
	for k := range m.Hipoteses {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	for _, k := range ks {
		d := m.Hipoteses[k]
		if nucleo.VoltaComoPendente(d.Veredito, d.Retestes, d.Hipotese.Onde, d.Hipotese.Entrada) {
			out = append(out, d)
		}
	}
	return out
}

// AbsorverCobertura guarda os arquivos lidos por parte, para a próxima rodada continuar.
func (m *Memoria) AbsorverCobertura(vistos map[string][]string) {
	for parte, arqs := range vistos {
		set := map[string]bool{}
		for _, a := range m.ArquivosVistos[parte] {
			set[a] = true
		}
		for _, a := range arqs {
			set[a] = true
		}
		var l []string
		for a := range set {
			l = append(l, a)
		}
		sort.Strings(l)
		m.ArquivosVistos[parte] = l
	}
}

// AplicacaoMemoria: o que a rodada herdou.
type AplicacaoMemoria struct {
	HipotesesNaMemoria int `json:"hipoteses_na_memoria"`
	Decididas          int `json:"decididas"`
	Pendentes          int `json:"pendentes"`
	PartesComCobertura int `json:"partes_com_cobertura"`
	ArquivosJaLidos    int `json:"arquivos_ja_lidos"`
}

// Aplicar: a rodada nova começa de onde a anterior parou (arquivos lidos e o que foi tentado).
func (m *Memoria) Aplicar(e *Estado) AplicacaoMemoria {
	e.ArquivosVistos = map[string][]string{}
	n := 0
	for k, v := range m.ArquivosVistos {
		e.ArquivosVistos[k] = append([]string(nil), v...)
		n += len(v)
	}
	var ks []string
	for k := range m.Hipoteses {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	dec := 0
	for _, k := range ks {
		d := m.Hipoteses[k]
		if d.Parte != "" {
			e.Tentado[d.Parte] = append(e.Tentado[d.Parte], d.Classe+" em "+d.Onde+" → "+d.Veredito)
		}
		if nucleo.DecisaoFinal(d.Veredito) {
			dec++
		}
	}
	return AplicacaoMemoria{HipotesesNaMemoria: len(m.Hipoteses), Decididas: dec, Pendentes: len(m.Pendentes()),
		PartesComCobertura: len(m.ArquivosVistos), ArquivosJaLidos: n}
}
