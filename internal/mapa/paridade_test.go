package mapa_test

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	"batedor/internal/acoplador"
	"batedor/internal/corpus"
	"batedor/internal/fonte"
	"batedor/internal/mapa"
)

// Teste de PARIDADE com o antigo (testdata/mapa/antigo.json.gz, extraído por extrair.py).
// Precisa das saídas do acoplador por tag (testdata/mapa/preparar-paridade.sh) e do clone:
//   BATEDOR_PARIDADE=<pasta com <tag>/saida/{esqueleto,alcance}.json>
//   BATEDOR_PARIDADE_CLONE=<clone bare>
// Sem as variáveis, o teste é pulado (o `make teste` comum não tem Docker nem clone).

type parteAntiga struct {
	Parte            string   `json:"parte"`
	Caminho          string   `json:"caminho"`
	ArquivosPHP      int      `json:"arquivos_php"`
	CVENoHistorico   int      `json:"cve_no_historico"`
	EntradasPublicas []string `json:"entradas_publicas"`
	Ordem            int      `json:"ordem"`
}

type tagAntiga struct {
	Arquivos map[string][4]json.RawMessage `json:"arquivos"`
	Partes   []parteAntiga                 `json:"partes"`
	Antigo   map[string]int                `json:"antigo"`
	Novo     map[string]int                `json:"novo"`
	Alvos    []mapa.AlvoRetro              `json:"alvos"`
}

type douradoMapa struct {
	Tags       map[string]tagAntiga `json:"tags"`
	RetroTodas mapa.RetroTodas      `json:"retro_todas"`
	Cadeias    struct {
		Cadeias     []mapa.Cadeia  `json:"cadeias"`
		Estatistica map[string]int `json:"estatistica"`
	} `json:"cadeias"`
}

func lerGz(t *testing.T, arq string, v any) {
	t.Helper()
	f, err := os.Open(arq)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.NewDecoder(gz).Decode(v); err != nil {
		t.Fatal(err)
	}
}

func ManifestoLaravel(t *testing.T) *acoplador.Manifesto {
	t.Helper()
	b, err := os.ReadFile("../../acopladores/laravel/batedor/manifesto.json")
	if err != nil {
		t.Fatal(err)
	}
	m, err := acoplador.LerManifesto(b)
	if err != nil {
		t.Fatal(err)
	}
	if err := acoplador.Validar(m, nil); err != nil {
		t.Fatal(err)
	}
	return m
}

func corpusAntigo(t *testing.T) *corpus.Corpus {
	var c corpus.Corpus
	lerGz(t, "../../testdata/corpus/corpus-antigo.json.gz", &c)
	return &c
}

func itensRetro(c *corpus.Corpus, m *acoplador.Manifesto) []mapa.ItemRetro {
	var out []mapa.ItemRetro
	for _, x := range c.ItensRetro(m.Corpus.ExtrasRetro) {
		out = append(out, mapa.ItemRetro{CVE: x.CVE, Titulo: x.Titulo, VersoesAfetadas: x.VersoesAfetadas, Arquivos: x.Arquivos, Fonte: x.Fonte})
	}
	return out
}

func TestParidadeMapaERetro(t *testing.T) {
	dir, clone := os.Getenv("BATEDOR_PARIDADE"), os.Getenv("BATEDOR_PARIDADE_CLONE")
	if dir == "" || clone == "" {
		t.Skip("sem BATEDOR_PARIDADE/BATEDOR_PARIDADE_CLONE")
	}
	var d douradoMapa
	lerGz(t, "../../testdata/mapa/antigo.json.gz", &d)
	man := ManifestoLaravel(t)
	regras, err := mapa.NovasRegras(man)
	if err != nil {
		t.Fatal(err)
	}
	cp := corpusAntigo(t)
	reinc := corpus.Reincidencia(cp.ReincidenciaPorComponente)
	itens := itensRetro(cp, man)
	repo := &fonte.Repo{Dir: clone}
	tags := cp.TagsRetro()
	mapa.OrdenarTags(tags)
	if len(tags) != len(d.Tags) {
		t.Fatalf("tags do retro: %d, o antigo tinha %d", len(tags), len(d.Tags))
	}
	resultados := map[string]mapa.ResultadoRetro{}
	total := map[string]int{}
	for _, tag := range tags {
		ant := d.Tags[tag]
		esq, err := mapa.LerEsqueleto(filepath.Join(dir, tag, "saida", "esqueleto.json"))
		if err != nil {
			t.Fatal(tag, err)
		}
		sa, err := mapa.LerAlcance(filepath.Join(dir, tag, "saida", "alcance.json"))
		if err != nil {
			t.Fatal(tag, err)
		}
		alc := mapa.AplicarAlcance(sa.Marcas, esq, man.Mapa.PesosAlcance, man.Alcance.Herda)
		m := mapa.Construir(tag, esq, alc, regras, reinc, nil, false, nil)
		if len(m.Arquivos) != len(ant.Arquivos) {
			t.Errorf("%s: %d arquivos, o antigo %d", tag, len(m.Arquivos), len(ant.Arquivos))
		}
		for rel, v := range ant.Arquivos {
			a := m.Arquivos[rel]
			if a == nil {
				total["arquivo_faltando"]++
				continue
			}
			var nota float64
			var alcance *string
			var pos int
			var mot []string
			_ = json.Unmarshal(v[0], &nota)
			_ = json.Unmarshal(v[1], &alcance)
			_ = json.Unmarshal(v[2], &pos)
			_ = json.Unmarshal(v[3], &mot)
			esperado := ""
			if alcance != nil {
				esperado = *alcance
			}
			if a.Alcance != esperado {
				total["alcance"]++
				if total["alcance"] <= 5 {
					t.Errorf("%s %s: alcance %q, antigo %q", tag, rel, a.Alcance, esperado)
				}
			}
			if a.Nota != nota {
				total["nota"]++
				if total["nota"] <= 5 {
					t.Errorf("%s %s: nota %v %v, antigo %v %v", tag, rel, a.Nota, a.Motivos, nota, mot)
				}
			}
			if a.Posicao != pos {
				total["posicao"]++
				if total["posicao"] <= 5 {
					t.Errorf("%s %s: posição %d, antigo %d", tag, rel, a.Posicao, pos)
				}
			}
		}
		arv, err := repo.Arvores(context.Background(), tag, man.Particao.Raiz)
		if err != nil {
			t.Fatal(tag, err)
		}
		partes := mapa.Particionar(man.Particao.Raiz, arv, man.Particao.Extensoes, reinc, regexpOuNil(t, man.Particao.EntradasPublicas), man.Particao.MaxEntradasPublicas)
		if len(partes) != len(ant.Partes) {
			t.Errorf("%s: %d partes, antigo %d", tag, len(partes), len(ant.Partes))
		}
		for i := range ant.Partes {
			if i >= len(partes) {
				break
			}
			p, a := partes[i], ant.Partes[i]
			if p.Parte != a.Parte || p.Ordem != a.Ordem || p.ArquivosFonte != a.ArquivosPHP || p.CVENoHistorico != a.CVENoHistorico || !reflect.DeepEqual(p.EntradasPublicas, a.EntradasPublicas) {
				total["parte"]++
				t.Errorf("%s parte %d: %+v, antigo %+v", tag, i, p, a)
			}
		}
		porParte := mapa.ArquivosPorParte(partes, esq)
		tam := map[string]int64{}
		for rel, f := range esq.Fichas {
			tam[rel] = f.Tamanho
		}
		orc := int64(man.Mapa.OrcamentoCodigo)
		antigo := mapa.SimularVisitas(partes, porParte, tam, nil, orc, 5000)
		novo := mapa.SimularVisitas(partes, porParte, tam, m.Notas(), orc, 5000)
		for nome, par := range map[string][2]map[string]int{"ciclo_antigo": {antigo, ant.Antigo}, "ciclo_novo": {novo, ant.Novo}} {
			for rel, c := range par[1] {
				if par[0][rel] != c {
					total[nome]++
					if total[nome] <= 5 {
						t.Logf("%s %s: %s %d, antigo %d", tag, rel, nome, par[0][rel], c)
					}
				}
			}
		}
		alvos := mapa.AlvosRetro(itens, tag, func(a string) bool { return esq.Fichas[a] != nil }, ".php")
		if !reflect.DeepEqual(nilSeVazio(alvos), nilSeVazio(ant.Alvos)) {
			total["alvos"]++
			t.Errorf("%s: alvos %v, antigo %v", tag, alvos, ant.Alvos)
		}
		resultados[tag] = mapa.Retro(m, antigo, novo, nil, alvos)
	}
	rt := mapa.AgregarRetroTodas(tags, resultados, nil)
	t.Logf("divergências por campo: %v", total)
	t.Logf("retro: %d pares, mediana %v → %v, melhorou %d, piorou %d, empate %d (antigo: %d pares, %v → %v, %d/%d/%d)",
		rt.Pares, *rt.MedianaAntigo, *rt.MedianaMapa, rt.Melhorou, rt.Piorou, rt.Empate,
		d.RetroTodas.Pares, *d.RetroTodas.MedianaAntigo, *d.RetroTodas.MedianaMapa, d.RetroTodas.Melhorou, d.RetroTodas.Piorou, d.RetroTodas.Empate)
	if !reflect.DeepEqual(rt.Linhas, d.RetroTodas.Linhas) {
		for i := range d.RetroTodas.Linhas {
			if i < len(rt.Linhas) && !reflect.DeepEqual(rt.Linhas[i], d.RetroTodas.Linhas[i]) {
				t.Errorf("linha %d: %s, antigo %s", i, js(rt.Linhas[i]), js(d.RetroTodas.Linhas[i]))
			}
		}
	}
	if rt.Pares != 28 || *rt.MedianaAntigo != 47 || *rt.MedianaMapa != 33 || rt.Melhorou != 18 || rt.Piorou != 9 || rt.Empate != 1 {
		t.Error("o retro-teste não reproduziu o do antigo")
	}
	if total["nota"]+total["alcance"]+total["parte"]+total["alvos"]+total["arquivo_faltando"] > 0 {
		t.Error("há divergência de mapa")
	}
}

func js(v any) string { b, _ := json.Marshal(v); return string(b) }

func nilSeVazio(a []mapa.AlvoRetro) []mapa.AlvoRetro {
	if len(a) == 0 {
		return nil
	}
	return a
}

func TestParidadeCadeias(t *testing.T) {
	idxArq, mapaArq, fonteDir := os.Getenv("BATEDOR_PARIDADE_INDICE"), os.Getenv("BATEDOR_PARIDADE_MAPA"), os.Getenv("BATEDOR_PARIDADE_FONTE")
	if idxArq == "" || mapaArq == "" || fonteDir == "" {
		t.Skip("sem BATEDOR_PARIDADE_INDICE/MAPA/FONTE")
	}
	var d douradoMapa
	lerGz(t, "../../testdata/mapa/antigo.json.gz", &d)
	man := ManifestoLaravel(t)
	idx, err := mapa.LerIndiceArquivo(idxArq, "src/")
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(mapaArq)
	if err != nil {
		t.Fatal(err)
	}
	var m mapa.Mapa
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	g, err := mapa.NovoGrafo(idx, &m, man, fonteDir)
	if err != nil {
		t.Fatal(err)
	}
	cad := g.Cadeias()
	est := g.Estatistica(len(cad))
	if !reflect.DeepEqual(est, d.Cadeias.Estatistica) {
		t.Errorf("estatística %v, antigo %v", est, d.Cadeias.Estatistica)
	}
	if len(cad) != len(d.Cadeias.Cadeias) {
		t.Errorf("%d cadeias, antigo %d", len(cad), len(d.Cadeias.Cadeias))
	}
	for i := range d.Cadeias.Cadeias {
		if i >= len(cad) {
			break
		}
		if !reflect.DeepEqual(cad[i], d.Cadeias.Cadeias[i]) {
			t.Errorf("cadeia %d:\n novo   %s\n antigo %s", i, js(cad[i]), js(d.Cadeias.Cadeias[i]))
		}
	}
	ids := func(cs []mapa.Cadeia) []string {
		var s []string
		for _, c := range cs {
			s = append(s, c.ID)
		}
		sort.Strings(s)
		return s
	}
	t.Logf("cadeias: %v", ids(cad))
}
