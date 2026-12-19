package nucleo

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"os"
	"testing"
)

// Casos dourados extraídos (só leitura) das rodadas reais do cve-php por
// testdata/dourado/extrair.py. Mesmas entradas → mesmo resultado do antigo.
type dourado struct {
	Ciclo []struct {
		Rodada, Nonce  string
		Tentativa      int
		EstadoExecucao string  `json:"estado_execucao"`
		PorQueExecucao *string `json:"por_que_execucao"`
		Saida          *string
		Derrubou       any
		Esperado       string
	}
	Integridade []struct {
		Rodada, Nonce, Onde, Fonte, Saida string
		EsperadoEstado                    string  `json:"esperado_estado"`
		EsperadoVeredito                  *string `json:"esperado_veredito"`
	}
	Decidir []struct {
		Rodada, Nonce string
		Portoes       []map[string]any
		Esperado      string
		DecididoEm    *string `json:"decidido_em"`
	}
	Ameaca []struct {
		Rodada, Nonce           string
		VereditoDoPortao        string  `json:"veredito_do_portao"`
		ExperimentoMedeOAlegado any     `json:"experimento_mede_o_alegado"`
		EsperadoEstado          string  `json:"esperado_estado"`
		EsperadoVeredito        *string `json:"esperado_veredito"`
	}
	Reproducao []struct {
		Rodada, Nonce    string
		NonceConferencia string `json:"nonce_conferencia"`
		EstadoExecucao   string `json:"estado_execucao"`
		Saida            *string
		Esperado         string
		VereditoEtapa8   string `json:"veredito_etapa8"`
		ProntoParaHumano bool   `json:"pronto_para_humano"`
	}
	Severidade []struct {
		Rodada, Nonce, Parte string
		Hipotese             map[string]*string
		SeveridadeEstimada   *string `json:"severidade_estimada"`
		EsperadoNivel        string  `json:"esperado_nivel"`
		EsperadoOrigem       string  `json:"esperado_origem"`
		EsperadoMotivo       string  `json:"esperado_motivo"`
	}
}

func carregarDourado(t *testing.T) *dourado {
	t.Helper()
	f, err := os.Open("../../testdata/dourado/casos.json.gz")
	if os.IsNotExist(err) {
		// resultado de rodadas reais: fica fora do repositório público (.gitignore)
		t.Skip("testdata/dourado ausente (resultado de rodadas, não versionado)")
	}
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var d dourado
	if err := json.NewDecoder(gz).Decode(&d); err != nil {
		t.Fatal(err)
	}
	return &d
}

// verdadeiro reproduz a "verdade" do Python para valores vindos de JSON.
func verdadeiro(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case float64:
		return x != 0
	}
	return true
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// regrasDoManifesto lê as regras de integridade do manifesto do acoplador Laravel: o teste
// dourado prova que o que vai na imagem dá os mesmos vereditos do antigo.
func regrasDoManifesto(t *testing.T) RegrasIntegridade {
	b, err := os.ReadFile("../../acopladores/laravel/batedor/manifesto.json")
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Integridade RegrasIntegridade `json:"integridade"`
	}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m.Integridade
}

func TestDouradoVereditoDoCiclo(t *testing.T) {
	d := carregarDourado(t)
	if len(d.Ciclo) < 200 {
		t.Fatalf("poucos casos de ciclo: %d", len(d.Ciclo))
	}
	falhas := 0
	por := map[string]int{}
	for _, c := range d.Ciclo {
		e := Execucao{Estado: c.EstadoExecucao, PorQue: str(c.PorQueExecucao)}
		if c.Saida != nil {
			e.Marcadores = LerMarcadores(*c.Saida, c.Nonce)
		}
		got := VereditoCiclo(e, Refutacao{Derrubou: verdadeiro(c.Derrubou)})
		por[c.Esperado]++
		if got.Veredito != c.Esperado {
			falhas++
			if falhas <= 10 {
				t.Errorf("%s %s (tentativa %d): %s, o antigo deu %s (%s)", c.Rodada, c.Nonce, c.Tentativa, got.Veredito, c.Esperado, got.PorQue)
			}
		}
	}
	t.Logf("ciclo: %d casos %v, %d divergências", len(d.Ciclo), por, falhas)
	for _, v := range []string{Comprovado, Refutado, RefutadoPorExecucao, Invalido, Indisponivel} {
		if por[v] == 0 {
			t.Errorf("nenhum caso dourado de %s", v)
		}
	}
}

func TestDouradoPortaoIntegridade(t *testing.T) {
	d := carregarDourado(t)
	c, err := CompilarIntegridade(regrasDoManifesto(t))
	if err != nil {
		t.Fatal(err)
	}
	por := map[string]int{}
	for _, x := range d.Integridade {
		p := c.PortaoIntegridade(x.Onde, x.Fonte, x.Saida)
		por[x.EsperadoEstado]++
		if p.Estado != x.EsperadoEstado || p.Veredito != str(x.EsperadoVeredito) {
			t.Errorf("%s %s: %s/%s, o antigo deu %s/%s (%s)", x.Rodada, x.Nonce, p.Estado, p.Veredito, x.EsperadoEstado, str(x.EsperadoVeredito), p.PorQue)
		}
	}
	t.Logf("integridade: %d casos %v", len(d.Integridade), por)
	if por[PortaoReprovado] == 0 || por[PortaoIndicio] == 0 {
		t.Error("faltam casos de reprovado/indício")
	}
}

func portaoDe(m map[string]any) Portao {
	p := Portao{}
	p.Portao, _ = m["portao"].(string)
	p.Estado, _ = m["estado"].(string)
	if verdadeiro(m["veredito"]) {
		p.Veredito = fmt.Sprint(m["veredito"])
	}
	p.PorQue, _ = m["por_que"].(string)
	p.Ressalva, _ = m["ressalva"].(string)
	return p
}

func TestDouradoDecidirEtapa8(t *testing.T) {
	d := carregarDourado(t)
	por := map[string]int{}
	for _, x := range d.Decidir {
		var ps []Portao
		for _, m := range x.Portoes {
			ps = append(ps, portaoDe(m))
		}
		got := Decidir(ps)
		por[x.Esperado]++
		if got.Veredito != x.Esperado || got.DecididoEm != str(x.DecididoEm) {
			t.Errorf("%s %s: %s em %q, o antigo deu %s em %q", x.Rodada, x.Nonce, got.Veredito, got.DecididoEm, x.Esperado, str(x.DecididoEm))
		}
	}
	t.Logf("decidir: %d casos %v", len(d.Decidir), por)
	for _, v := range RotulosEtapa8 {
		if por[v] == 0 {
			t.Errorf("nenhum caso dourado de %s", v)
		}
	}
}

func TestDouradoConversaoDoPortao2(t *testing.T) {
	d := carregarDourado(t)
	for _, x := range d.Ameaca {
		resp := map[string]any{"veredito": x.VereditoDoPortao}
		if x.ExperimentoMedeOAlegado != nil {
			resp["experimento_mede_o_alegado"] = x.ExperimentoMedeOAlegado
		}
		p, ok := ConverterAmeaca(resp, "fraco")
		if !ok || p.Estado != x.EsperadoEstado || p.Veredito != str(x.EsperadoVeredito) {
			t.Errorf("%s %s: %s/%s, o antigo deu %s/%s", x.Rodada, x.Nonce, p.Estado, p.Veredito, x.EsperadoEstado, str(x.EsperadoVeredito))
		}
	}
	t.Logf("portão 2: %d casos", len(d.Ameaca))
}

func TestDouradoReproducao(t *testing.T) {
	d := carregarDourado(t)
	for _, x := range d.Reproducao {
		var m Marcadores
		if x.Saida != nil {
			m = LerMarcadores(*x.Saida, x.NonceConferencia)
		}
		got, pq := EstadoReproducao(x.EstadoExecucao, m)
		if got != x.Esperado {
			t.Errorf("%s %s: %s (%s), o antigo deu %s", x.Rodada, x.Nonce, got, pq, x.Esperado)
		}
		if ProntoParaHumano(x.VereditoEtapa8, got) != x.ProntoParaHumano {
			t.Errorf("%s %s: pronto_para_humano diverge", x.Rodada, x.Nonce)
		}
	}
	t.Logf("reprodução: %d casos", len(d.Reproducao))
}

func TestDouradoSeveridade(t *testing.T) {
	d := carregarDourado(t)
	for _, x := range d.Severidade {
		e := EntradaSeveridade{
			Classe: str(x.Hipotese["classe"]), Efeito: str(x.Hipotese["efeito"]),
			Mecanismo: str(x.Hipotese["mecanismo"]), Precondicao: str(x.Hipotese["precondicao"]),
			Parte: x.Parte, SeveridadeEtapa8: str(x.SeveridadeEstimada),
			PartesRebaixadas: []string{"Testing", "Console"},
		}
		got := ClassificarSeveridade(e)
		if got.Nivel != x.EsperadoNivel || got.Origem != x.EsperadoOrigem || got.Motivo != x.EsperadoMotivo {
			t.Errorf("%s %s: %+v, o antigo deu %s/%s/%q", x.Rodada, x.Nonce, got, x.EsperadoNivel, x.EsperadoOrigem, x.EsperadoMotivo)
		}
	}
	t.Logf("severidade: %d casos", len(d.Severidade))
}
