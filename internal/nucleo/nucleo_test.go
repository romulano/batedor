package nucleo

import (
	"regexp"
	"strings"
	"testing"
)

func TestLinhasComoSplitlinesDoPython(t *testing.T) {
	got := Linhas("a\nb\r\nc\rd\x0be\x0cf\u2028g\n")
	want := []string{"a", "b", "c", "d", "e", "f", "g"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("%q", got)
	}
	if len(Linhas("")) != 0 || len(Linhas("x")) != 1 {
		t.Fatal("bordas")
	}
}

func TestNonce(t *testing.T) {
	a, b := NovoNonce(), NovoNonce()
	if !regexp.MustCompile(`^[0-9a-f]{16}$`).MatchString(a) || a == b {
		t.Fatalf("%s %s", a, b)
	}
}

const n = "0123456789abcdef"

func saida(linhas ...string) string { return strings.Join(linhas, "\n") }

func TestTabelaDoCicloBordas(t *testing.T) {
	ok := Refutacao{}
	derrubou := Refutacao{Derrubou: true, PorQue: "guarda em X", Ancora: "X.php:10", Como: "guarda_existente"}
	casos := []struct {
		nome   string
		estado string
		saida  string
		ref    Refutacao
		quer   string
	}{
		{"não rodou", ExecEstourouTempo, "", ok, Indisponivel},
		{"sem lab", ExecSemLab, "", ok, Indisponivel},
		{"erro antes do controle", ExecRodou, saida("EXECUCAO_NONCE: "+n, "ERRO_HARNESS: classe não existe"), ok, Invalido},
		{"controle não disparou", ExecRodou, saida("EXECUCAO_NONCE: " + n), ok, Invalido},
		{"controle sem o nonce não vale", ExecRodou, saida("CONTROLE_POSITIVO_OK: outro", "EFEITO_OBSERVADO: "+n), ok, Invalido},
		{"erro depois do controle, sem efeito", ExecRodou, saida("CONTROLE_POSITIVO_OK: "+n, "ERRO_HARNESS: guarda"), ok, Invalido},
		{"erro DEPOIS do efeito ainda comprova", ExecRodou, saida("CONTROLE_POSITIVO_OK: "+n, "EFEITO_OBSERVADO: "+n+" x", "ERRO_HARNESS: tarde"), ok, Comprovado},
		{"marcador e nonce em qualquer ordem na linha", ExecRodou, saida("CONTROLE_POSITIVO_OK: "+n, "["+n+"] veja: EFEITO_OBSERVADO:"), ok, Comprovado},
		{"disparou e o refutador derrubou", ExecRodou, saida("CONTROLE_POSITIVO_OK: "+n, "EFEITO_OBSERVADO: "+n), derrubou, Refutado},
		{"não disparou", ExecRodou, saida("CONTROLE_POSITIVO_OK: "+n, "CONTROLE_NEGATIVO_QUIETO: "+n), ok, RefutadoPorExecucao},
		{"refutador indisponível não impede", ExecRodou, saida("CONTROLE_POSITIVO_OK: "+n, "EFEITO_OBSERVADO: "+n), RefutadorIndisponivel("caiu"), Comprovado},
	}
	for _, c := range casos {
		e := Execucao{Estado: c.estado, Marcadores: LerMarcadores(c.saida, n)}
		got := VereditoCiclo(e, c.ref)
		if got.Veredito != c.quer {
			t.Errorf("%s: %s (%s), queria %s", c.nome, got.Veredito, got.PorQue, c.quer)
		}
	}
	d := VereditoCiclo(Execucao{Estado: ExecRodou, Marcadores: LerMarcadores(saida("CONTROLE_POSITIVO_OK: "+n, "EFEITO_OBSERVADO: "+n), n)}, derrubou)
	if d.Ancora != "X.php:10" || d.Como != "guarda_existente" {
		t.Fatalf("âncora do refutador perdida: %+v", d)
	}
}

func TestConsertos(t *testing.T) {
	if !PedeConserto(Invalido, 1, 2) || !PedeConserto(Indisponivel, 2, 2) || PedeConserto(Invalido, 3, 2) {
		t.Fatal("orçamento")
	}
	for _, v := range []string{Comprovado, Refutado, RefutadoPorExecucao} {
		if PedeConserto(v, 1, 2) {
			t.Fatalf("%s não pode pedir conserto (pescaria)", v)
		}
	}
}

func TestMemoria(t *testing.T) {
	if ChaveMemoria(" cwe-79 ", " a.php:1 ") != "cwe-79|a.php:1" {
		t.Fatal(ChaveMemoria(" cwe-79 ", " a.php:1 "))
	}
	if !DecisaoFinal(Comprovado) || DecisaoFinal(Invalido) {
		t.Fatal("finais")
	}
	if !VoltaComoPendente(Invalido, 1, "a.php:1", "x") || VoltaComoPendente(Invalido, 2, "a.php:1", "x") || VoltaComoPendente(Invalido, 0, "", "x") {
		t.Fatal("pendentes")
	}
}

func TestDecidirOrdemEIndisponivel(t *testing.T) {
	ind := Portao{Portao: PortaoIntegridade, Estado: PortaoIndisponivel}
	conh := Portao{Portao: PortaoIneditismo, Estado: PortaoReprovado, Veredito: Conhecida}
	passou := Portao{Portao: PortaoModeloDeAmeaca, Estado: PortaoPassou}
	if d := Decidir([]Portao{ind, conh, passou}); d.Veredito != Conhecida || len(d.Incompleto) != 1 {
		t.Fatalf("reprovação vence indisponibilidade: %+v", d)
	}
	if d := Decidir([]Portao{ind, {Portao: PortaoIneditismo, Estado: PortaoPassou}, passou}); d.Veredito != Indisponivel {
		t.Fatalf("portão que não rodou não aprova: %+v", d)
	}
	ind2 := Portao{Portao: PortaoModeloDeAmeaca, Estado: PortaoIndicio, PorQue: "dúvida"}
	d := Decidir([]Portao{{Portao: PortaoIntegridade, Estado: PortaoPassou}, {Portao: PortaoIneditismo, Estado: PortaoPassou, Ressalva: "faltou ghsa"}, ind2})
	if d.Veredito != CVECandidata || len(d.Duvidas) != 1 || len(d.Ressalvas) != 2 || d.Limite == "" {
		t.Fatalf("indício não impede CVE_CANDIDATA: %+v", d)
	}
}

func TestIneditismoSemConsultaVivaNaoPassa(t *testing.T) {
	// divergência deliberada: rede fora inteira = não medido, nunca "inédito"
	p := AgregarIneditismo([]Checagem{
		{Nome: "git", Estado: ChecagemNaoAchou},
		{Nome: "ghsa", Viva: true, Estado: ChecagemIndisponivel},
		{Nome: "nvd", Viva: true, Estado: ChecagemIndisponivel},
	}, "")
	if p.Estado != PortaoIndisponivel {
		t.Fatalf("%+v", p)
	}
	p = AgregarIneditismo([]Checagem{
		{Nome: "git", Estado: ChecagemNaoAchou},
		{Nome: "ghsa", Viva: true, Estado: ChecagemNaoAchou},
		{Nome: "nvd", Viva: true, Estado: ChecagemIndisponivel},
	}, "clone atrasado")
	if p.Estado != PortaoPassou || !strings.Contains(p.Ressalva, "nvd não rodou") || !strings.Contains(p.Ressalva, "clone atrasado") {
		t.Fatalf("%+v", p)
	}
	p = AgregarIneditismo([]Checagem{
		{Nome: "git", Estado: ChecagemAchou, Fonte: "git", PorQue: "corrigido depois"},
		{Nome: "ghsa", Viva: true, Estado: ChecagemNaoAchou},
	}, "")
	if p.Estado != PortaoReprovado || p.Veredito != Conhecida {
		t.Fatalf("%+v", p)
	}
}

func TestConverterAmeacaForaDoVocabulario(t *testing.T) {
	if _, ok := ConverterAmeaca(map[string]any{"veredito": "talvez"}, "forte"); ok {
		t.Fatal("veredito fora do vocabulário aceito")
	}
	// só o booleano false reprova por NAO_MEDIDO (string "false" não)
	p, _ := ConverterAmeaca(map[string]any{"veredito": "cve_candidata", "experimento_mede_o_alegado": "false"}, "forte")
	if p.Estado != PortaoPassou {
		t.Fatalf("%+v", p)
	}
	p, _ = ConverterAmeaca(map[string]any{"veredito": " CVE_Candidata ", "experimento_mede_o_alegado": false}, "ultimo_recurso")
	if p.Veredito != NaoMedido || p.Ressalva == "" {
		t.Fatalf("%+v", p)
	}
}

func TestSeveridadePrecedencia(t *testing.T) {
	e := EntradaSeveridade{Classe: "CWE-79", SeveridadeRevalidacao: "alto"}
	if s := ClassificarSeveridade(e); s.Nivel != Alto || s.Origem != "revalidação" {
		t.Fatalf("%+v", s)
	}
	e.SeveridadeEtapa8 = "critica"
	if s := ClassificarSeveridade(e); s.Nivel != Critico || s.Origem != "etapa 8" || !strings.Contains(s.Motivo, "MÉDIO") {
		t.Fatalf("%+v", s)
	}
	if s := PelaRegra(EntradaSeveridade{Classe: "CWE-502", Precondicao: "só em desenvolvimento"}); s.Nivel != Alto {
		t.Fatalf("%+v", s)
	}
}
