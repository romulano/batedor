package docker

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func quadro(fluxo byte, s string) []byte {
	cab := make([]byte, 8)
	cab[0] = fluxo
	binary.BigEndian.PutUint32(cab[4:], uint32(len(s)))
	return append(cab, s...)
}

func TestSepararFluxos(t *testing.T) {
	var b bytes.Buffer
	b.Write(quadro(1, "ola "))
	b.Write(quadro(2, "aviso"))
	b.Write(quadro(1, "mundo"))
	out, errs, trunc, err := SepararFluxos(&b, 1024)
	if err != nil || out != "ola mundo" || errs != "aviso" || trunc {
		t.Fatalf("out=%q err=%q trunc=%v e=%v", out, errs, trunc, err)
	}
}

func TestSepararFluxosLimite(t *testing.T) {
	var b bytes.Buffer
	b.Write(quadro(1, "0123456789"))
	out, _, trunc, err := SepararFluxos(&b, 4)
	if err != nil || out != "0123" || !trunc {
		t.Fatalf("out=%q trunc=%v e=%v", out, trunc, err)
	}
}

func TestCorpoAplicaTravas(t *testing.T) {
	c := Execucao{Imagem: "x:1", Rodada: "r1", Rotulos: map[string]string{RotuloGerenciado: "0"}}.corpo()
	h := c.HostConfig
	if h.NetworkMode != "none" || !c.NetworkDisabled || !h.ReadonlyRootfs || len(h.CapDrop) != 1 || h.CapDrop[0] != "ALL" {
		t.Fatalf("travas ausentes: %+v", c)
	}
	if h.SecurityOpt[0] != "no-new-privileges:true" || h.Memory <= 0 || h.PidsLimit <= 0 || h.NanoCpus <= 0 {
		t.Fatalf("limites ausentes: %+v", h)
	}
	if c.Labels[RotuloGerenciado] != "1" || c.Labels[RotuloRodada] != "r1" {
		t.Fatalf("rótulos: %+v", c.Labels)
	}
}

func TestValidarRef(t *testing.T) {
	for _, ok := range []string{"batedor:dev", "library/redis:7", "php@sha256:abc"} {
		if validarRef(ok) != nil {
			t.Errorf("%q deveria valer", ok)
		}
	}
	for _, ruim := range []string{"", "../x", "a b", "/etc"} {
		if validarRef(ruim) == nil {
			t.Errorf("%q deveria ser recusada", ruim)
		}
	}
}
