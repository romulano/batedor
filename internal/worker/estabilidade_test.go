package worker

import (
	"testing"

	"batedor/internal/lab"
	"batedor/internal/nucleo"
)

func TestQuedaDoTrivial(t *testing.T) {
	limpo := func() *lab.ResultadoPoC {
		return &lab.ResultadoPoC{Execucao: nucleo.Execucao{Estado: nucleo.ExecRodou,
			Marcadores: nucleo.Marcadores{TemNonce: true, ControlePositivoOK: true}}, Saida: "EXECUCAO_NONCE: x\nok\n"}
	}
	sinais := []string{"AddressSanitizer", "Segmentation fault"}
	if m := quedaDoTrivial(limpo(), sinais); m != "" {
		t.Fatalf("execução limpa contou como queda: %s", m)
	}
	r := limpo()
	r.Saida += "==9==ERROR: AddressSanitizer: heap-use-after-free\n"
	if quedaDoTrivial(r, sinais) == "" {
		t.Fatal("relatório do sanitizer não contou como queda")
	}
	r = limpo()
	r.Estado, r.CodigoDeSaida = nucleo.ExecErro, 139
	if quedaDoTrivial(r, sinais) == "" {
		t.Fatal("sinal (139) não contou como queda")
	}
	r = limpo()
	r.ControlePositivoOK = false
	if quedaDoTrivial(r, sinais) == "" {
		t.Fatal("PoC que não chegou ao fim não contou como queda")
	}
}
