package caca

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"batedor/internal/acoplador"
	"batedor/internal/corpus"
	"batedor/internal/lab"
	"batedor/internal/llm"
	"batedor/internal/mapa"
	"batedor/internal/nucleo"
)

const raizLaravel = "../../acopladores/laravel/batedor"

func manifestoLaravel(t *testing.T) *acoplador.Manifesto {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(raizLaravel, "manifesto.json"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := acoplador.LerManifesto(b)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestPromptsDoLaravelCumpremOContrato(t *testing.T) {
	m := manifestoLaravel(t)
	if err := acoplador.Validar(m, []string{"linguagem", "framework"}); err != nil {
		t.Fatal(err)
	}
	p, erros := acoplador.CarregarPrompts(filepath.Join(raizLaravel, "prompts"), m)
	if len(erros) > 0 {
		t.Fatalf("prompts do laravel: %v", erros)
	}
	for _, g := range []string{"base", "cadeia", "sob_medida", "conserto", "comprovacao", "reproducao"} {
		if !p.Grupos[g] {
			t.Fatalf("grupo %s incompleto", g)
		}
	}
	if _, err := p.Montar("revisor.pedido", map[string]string{"hipotese": "{}"}); err == nil {
		t.Fatal("marcador sem valor tinha de ser erro")
	}
}

func TestPromptQuebradoEhRecusado(t *testing.T) {
	m := manifestoLaravel(t)
	dir := t.TempDir()
	for k := range m.Prompts {
		b, _ := os.ReadFile(filepath.Join(raizLaravel, "prompts", k+".txt"))
		_ = os.WriteFile(filepath.Join(dir, k+".txt"), b, 0o600)
	}
	_ = os.WriteFile(filepath.Join(dir, "revisor.pedido.txt"), []byte("sem código {{hipotese}} {{inventado}}"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "comprovador.sistema.txt"), []byte("{{nonce}} sem marcadores"), 0o600)
	_, erros := acoplador.CarregarPrompts(dir, m)
	txt := strings.Join(erros, "\n")
	for _, quer := range []string{"revisor.pedido: marcador {{inventado}} desconhecido", "revisor.pedido: falta o marcador {{codigo}}",
		"comprovador.sistema: não pede EFEITO_OBSERVADO:", `comprovador.sistema: não pede "php"`} {
		if !strings.Contains(txt, quer) {
			t.Fatalf("faltou %q em:\n%s", quer, txt)
		}
	}
	m.Prompts["juiz_lab.sistema"] = ""
	delete(m.Prompts, "juiz_lab.pedido")
	if err := acoplador.Validar(m, []string{"linguagem", "framework"}); err == nil || !strings.Contains(err.Error(), `grupo "sob_medida" está incompleto`) {
		t.Fatalf("grupo incompleto tinha de ser recusado: %v", err)
	}
}

func TestVersoesEEscolha(t *testing.T) {
	m := manifestoLaravel(t)
	tags := []string{"v11.9.0", "v12.1.0", "v12.10.0", "v12.2.0", "v13.0.0", "v13.37.0", "v13.4.0", "v13.0.0-beta", "lixo"}
	v := VersoesSuportadas(m, tags, time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC))
	if strings.Join(v.OrdemDeCaca, ",") != "12,13" || v.Alvos[0].OQueCacar != "v12.10.0" || v.Alvos[1].OQueCacar != "v13.37.0" {
		t.Fatalf("versões: %+v", v)
	}
	if len(v.ForaDeSuporte) != 2 || v.Envelhecida {
		t.Fatalf("fora de suporte / envelhecida: %+v", v)
	}
	casos := []struct {
		pedido string
		desde  bool
		quer   string
	}{{"", false, "v13.37.0"}, {"12", false, "v12.10.0"}, {"13.4.0", false, "v13.4.0"}, {"v13.4.0", false, "v13.4.0"}, {"", true, "v12.10.0,v13.37.0"}}
	for _, c := range casos {
		_, as, err := EscolherAlvos(m, v, tags, c.pedido, c.desde)
		if err != nil {
			t.Fatal(c.pedido, err)
		}
		var got []string
		for _, a := range as {
			got = append(got, a.OQueCacar)
		}
		if strings.Join(got, ",") != c.quer {
			t.Fatalf("%q: %v", c.pedido, got)
		}
	}
	for _, p := range []string{"11", "13.99.0", "10.1.0"} {
		if _, _, err := EscolherAlvos(m, v, tags, p, false); err == nil {
			t.Fatalf("%q tinha de ser recusado", p)
		}
	}
}

// labEco: o "PoC" é a própria saída (os controles do dublê já são o texto dos marcadores).
type labEco struct {
	mu   sync.Mutex
	exec int
}

func (l *labEco) RodarPoC(ctx context.Context, p *lab.Pronto, ped lab.PedidoPoC) (*lab.ResultadoPoC, error) {
	l.mu.Lock()
	l.exec++
	l.mu.Unlock()
	_ = os.MkdirAll(ped.Dir, 0o750)
	_ = os.WriteFile(filepath.Join(ped.Dir, "saida.txt"), []byte(ped.Codigo), 0o640)
	return &lab.ResultadoPoC{Execucao: nucleo.Execucao{Estado: nucleo.ExecRodou, Marcadores: nucleo.LerMarcadores(ped.Codigo, ped.Nonce),
		Arquivo: filepath.Join(ped.Dir, "poc.php")}, Saida: ped.Codigo}, nil
}

var controlesEco = map[string]string{
	"positivo": "EXECUCAO_NONCE: __NONCE__\nCONTROLE_POSITIVO_OK: __NONCE__\nEFEITO_OBSERVADO: __NONCE__ disparou\n",
	"negativo": "EXECUCAO_NONCE: __NONCE__\nCONTROLE_POSITIVO_OK: __NONCE__\nCONTROLE_NEGATIVO_QUIETO: __NONCE__\n",
	"harness":  "EXECUCAO_NONCE: __NONCE__\nERRO_HARNESS: Error: Class \"X\" not found\n",
}

type ambiente struct {
	m      *acoplador.Manifesto
	papeis *Papeis
	pronto *lab.Pronto
	partes []mapa.Parte
	porP   map[string][]string
	lab    *labEco
}

func montarAmbiente(t *testing.T) *ambiente {
	t.Helper()
	m := manifestoLaravel(t)
	p, erros := acoplador.CarregarPrompts(filepath.Join(raizLaravel, "prompts"), m)
	if len(erros) > 0 {
		t.Fatal(erros)
	}
	rt, err := llm.NovoRoteador(llm.PoliticaMista(), &Duble{Controles: controlesEco, CampoPoC: "php"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	arqs := map[string]string{
		"src/Illuminate/Foo/Grande.php":  "<?php\n" + strings.Repeat("// foo\n", 200),
		"src/Illuminate/Foo/Pequeno.php": "<?php\n// pequeno\n",
		"src/Illuminate/Bar/Bar.php":     "<?php\n// bar\n",
	}
	for rel, c := range arqs {
		f := filepath.Join(dir, "app", rel)
		_ = os.MkdirAll(filepath.Dir(f), 0o750)
		_ = os.WriteFile(f, []byte(c), 0o640)
	}
	partes := []mapa.Parte{{Parte: "Foo", Caminho: "src/Illuminate/Foo", ArquivosFonte: 2, Ordem: 1}, {Parte: "Bar", Caminho: "src/Illuminate/Bar", ArquivosFonte: 1, Ordem: 2}}
	porP := map[string][]string{"Foo": {"src/Illuminate/Foo/Pequeno.php", "src/Illuminate/Foo/Grande.php"}, "Bar": {"src/Illuminate/Bar/Bar.php"}}
	return &ambiente{m: m, papeis: &Papeis{RT: rt, P: p, Man: m}, pronto: &lab.Pronto{Acoplador: "laravel", Tag: "v13.37.0", Dir: dir},
		partes: partes, porP: porP, lab: &labEco{}}
}

func TestCicloComDubleSeguraATabelaEASeparacao(t *testing.T) {
	a := montarAmbiente(t)
	c := &Contexto{Man: a.m, Papeis: a.papeis, Lab: a.lab, Pronto: a.pronto, Tag: "v13.37.0", Versao: "13",
		Corpus: &corpus.Corpus{}, ArquivosPorParte: a.porP, SobMedida: true, MaxConsertos: 2, DirExec: t.TempDir(), Rotulo: "teste"}
	res := c.CicloParte(context.Background(), 1, a.partes[0], map[string]bool{}, nil)
	if res.Estado != "ok" || len(res.Itens) != 4 {
		t.Fatalf("ciclo: %+v", res)
	}
	if res.Arquivos[0] != "src/Illuminate/Foo/Grande.php" {
		t.Fatalf("o maior arquivo vem primeiro sem mapa: %v", res.Arquivos)
	}
	porComo := map[string]*Item{}
	for _, it := range res.Itens {
		porComo[it.Hipotese.ComoTestar] = it
	}
	quer := map[string][2]string{
		"positivo": {nucleo.ItemAvaliado, nucleo.Comprovado}, "negativo": {nucleo.ItemAvaliado, nucleo.RefutadoPorExecucao},
		"corte": {nucleo.ItemCortadoNoRevisor, ""}, "conserto": {nucleo.ItemAvaliado, nucleo.Comprovado}}
	for como, q := range quer {
		it := porComo[como]
		if it == nil || it.Estado != q[0] || it.Veredito != q[1] {
			t.Fatalf("%s: %+v", como, it)
		}
	}
	cs := porComo["conserto"]
	if cs.Consertos != 1 || len(cs.TentativasPoC) != 2 || cs.TentativasPoC[0].Veredito != nucleo.Invalido ||
		cs.TentativasPoC[0].Nonce == cs.TentativasPoC[1].Nonce || !strings.HasPrefix(cs.TentativasPoC[0].Erro, "ERRO_HARNESS") {
		t.Fatalf("conserto: %+v", cs.TentativasPoC)
	}
	// regra 1.1: com duas casas, quem valida nunca é a casa de quem levantou
	autor := porComo["positivo"].Modelos["hipotese"]
	for _, papel := range []string{"revisor", "comprovador", "refutador"} {
		q := porComo["positivo"].Modelos[papel]
		if q == nil || q.Casa == "" || q.Casa == autor.Casa || q.Separacao != "outra_casa" {
			t.Fatalf("%s: %+v (autor %+v)", papel, q, autor)
		}
	}
	if porComo["positivo"].Autoria == nil || porComo["positivo"].Autoria.Casa != autor.Casa {
		t.Fatal("a autoria tem de ir no item")
	}
	if a.lab.exec != 4 { // positivo, negativo, conserto ×2
		t.Fatalf("execuções no lab: %d", a.lab.exec)
	}
}

func rodadaDeTeste(t *testing.T, a *ambiente, dados string, p Params, paradas int, persist *[]*Item) *Rodada {
	n := 0
	return &Rodada{ID: 1, Execucao: "teste", Dir: filepath.Join(dados, "rodadas", "teste"), Dados: dados, P: p, Man: a.m, Papeis: a.papeis,
		Lab: a.lab, Corpus: &corpus.Corpus{VocabularioDeClasse: map[string]int{"CWE-502": 2}}, Tags: []string{"v13.37.0"},
		Hoje:        time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC),
		PrepararLab: func(ctx context.Context, tag string, refazer bool) (*lab.Pronto, error) { return a.pronto, nil },
		MapaDaVersao: func(ctx context.Context, tag string, pr *lab.Pronto, cad bool) (*MapaVersao, error) {
			return &MapaVersao{Partes: a.partes, ArquivosPorParte: a.porP}, nil
		},
		Persistir: func(e *Estado, novos []*Item) { *persist = append(*persist, novos...) },
		Parar:     func() bool { n++; return paradas > 0 && n > paradas },
		Dormir:    func(context.Context, time.Duration) {},
	}
}

func TestRodadaParaNoPrimeiroEGravaLaudoEMemoria(t *testing.T) {
	a := montarAmbiente(t)
	dados := t.TempDir()
	var gravados []*Item
	r := rodadaDeTeste(t, a, dados, Params{Acoplador: "laravel", Horas: 1, PararNoPrimeiro: true, Memoria: true, SemMapa: true}, 0, &gravados)
	e, err := r.Rodar(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if e.Estado != "parou no primeiro comprovado" || e.Ciclos != 1 || e.Contagem.Comprovados != 2 || e.TagAtual != "v13.37.0" {
		t.Fatalf("estado: %s ciclos %d contagem %+v", e.Estado, e.Ciclos, e.Contagem)
	}
	if len(gravados) != 4 || gravados[0].N != 1 || gravados[3].N != 4 {
		t.Fatalf("itens no banco: %d", len(gravados))
	}
	laudo, _ := os.ReadFile(filepath.Join(r.Dir, "laudo.md"))
	for _, quer := range []string{"## Achados comprovados", "CWE-502", "nada a comprovar", "## Refutados"} {
		if quer == "nada a comprovar" {
			continue
		}
		if !strings.Contains(string(laudo), quer) {
			t.Fatalf("laudo sem %q:\n%s", quer, laudo)
		}
	}
	var lido Estado
	b, _ := os.ReadFile(filepath.Join(r.Dir, "estado.json"))
	if err := json.Unmarshal(b, &lido); err != nil || len(lido.Itens) != 4 || lido.Fase != "encerrada" {
		t.Fatalf("estado.json: %v %d %q", err, len(lido.Itens), lido.Fase)
	}
	mem := CarregarMemoria(dados, "laravel", "v13.37.0")
	if len(mem.Hipoteses) != 4 || len(mem.ArquivosVistos["Foo"]) != 2 || len(mem.Rodadas) != 1 {
		t.Fatalf("memória: %d hipóteses, vistos %v", len(mem.Hipoteses), mem.ArquivosVistos)
	}

	// segunda rodada USANDO a memória: Foo já foi lido; o dublê repete as mesmas hipóteses na
	// passada seguinte e as decididas não voltam ao lab
	a2 := montarAmbiente(t)
	a2.pronto = a.pronto
	var g2 []*Item
	r2 := rodadaDeTeste(t, a2, dados, Params{Acoplador: "laravel", Horas: 1, MemoriaUse: true, SemMapa: true}, 3, &g2)
	r2.Execucao, r2.Dir = "teste2", filepath.Join(dados, "rodadas", "teste2")
	e2, err := r2.Rodar(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if e2.Estado != "parado pelo dono" || e2.MemoriaAplicada == nil || e2.MemoriaAplicada.Decididas != 3 {
		t.Fatalf("rodada 2: %s %+v", e2.Estado, e2.MemoriaAplicada)
	}
	if e2.PartesTocadas[0] != "Bar" {
		t.Fatalf("a memória tinha de pular Foo: %v", e2.PartesTocadas)
	}
	ja := 0
	for _, it := range e2.Itens {
		if it.Estado == nucleo.ItemJaDecidida {
			ja++
		}
	}
	if ja == 0 || e2.Passadas == 0 {
		t.Fatalf("nenhuma hipótese reconhecida como já decidida (passadas %d): %+v", e2.Passadas, e2.Itens)
	}
}

func TestPendenteDaMemoriaVoltaAoLab(t *testing.T) {
	a := montarAmbiente(t)
	dados := t.TempDir()
	mem := CarregarMemoria(dados, "laravel", "v13.37.0")
	h := Hipotese{Onde: "src/Illuminate/Bar/Bar.php:2", Classe: "CWE-502", Entrada: "x", Mecanismo: "m", Efeito: "e", ComoTestar: "positivo"}
	mem.Registrar("Bar", &Item{Hipotese: h, Estado: nucleo.ItemIndisponivel, PorQue: "comprovador falhou"}, "antiga")
	mem.Registrar("Bar", &Item{Hipotese: Hipotese{Onde: "src/Illuminate/Bar/Bar.php:3", Classe: "CWE-1", Entrada: "x"},
		Estado: nucleo.ItemCortadoNoRevisor}, "antiga")
	if err := mem.Salvar(); err != nil {
		t.Fatal(err)
	}
	if len(mem.Pendentes()) != 1 {
		t.Fatalf("pendentes: %d", len(mem.Pendentes()))
	}
	var g []*Item
	r := rodadaDeTeste(t, a, dados, Params{Acoplador: "laravel", Horas: 1, Memoria: true, MemoriaUse: true, SemMapa: true}, 1, &g)
	e, err := r.Rodar(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(e.PendentesDaMemoria) != 1 || e.Itens[0].RetesteDe != "antiga" || e.Itens[0].Veredito != nucleo.Comprovado {
		t.Fatalf("pendente: %+v / %+v", e.PendentesDaMemoria, e.Itens[0])
	}
	mem2 := CarregarMemoria(dados, "laravel", "v13.37.0")
	if d := mem2.Hipoteses[nucleo.ChaveMemoria(h.Classe, h.Onde)]; d.Retestes != 1 || d.Veredito != nucleo.Comprovado {
		t.Fatalf("memória depois do reteste: %+v", d)
	}
}

// Passada nova pela versão: o pedido de hipótese vai MARCADO (senão seria idêntico ao anterior e
// o cache devolveria a mesma resposta — o laço que a rodada real de 18/12 mostrou), e uma passada
// inteira sem hipótese nova encerra a rodada em vez de girar até o relógio.
func TestPassadaSemNadaEncerra(t *testing.T) {
	a := montarAmbiente(t)
	d := &Duble{Controles: controlesEco, CampoPoC: "php", VaziasDepoisDe: 3}
	rt, err := llm.NovoRoteador(llm.PoliticaMista(), d, nil)
	if err != nil {
		t.Fatal(err)
	}
	a.papeis.RT = rt
	var g []*Item
	r := rodadaDeTeste(t, a, t.TempDir(), Params{Acoplador: "laravel", Horas: 1, SemMapa: true, Partes: []string{"Foo"}}, 0, &g)
	e, err := r.Rodar(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(e.Estado, "cobertura esgotada") || e.Passadas < 2 {
		t.Fatalf("estado %q, passadas %d", e.Estado, e.Passadas)
	}
	if d.PedidosComPassada == 0 {
		t.Fatal("a passada nova não foi marcada no pedido")
	}
	for _, p := range e.PartesTocadas {
		if p != "Foo" {
			t.Fatalf("foco ignorado: %v", e.PartesTocadas)
		}
	}
}
