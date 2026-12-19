package worker

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"testing"

	"batedor/internal/config"
	"batedor/internal/estados"
	"batedor/internal/fila"
	"batedor/internal/store"
)

func montar(t *testing.T) *Worker {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Abrir(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	w, err := Novo(config.Worker{
		Dados: dir, DockerURL: "http://127.0.0.1:1", AlfredURL: "http://127.0.0.1:1",
		Imagem: "batedor:dev", Nome: "w-teste",
	}, db, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func TestTipoDesconhecidoViraErro(t *testing.T) {
	ctx := context.Background()
	w := montar(t)
	id, _ := fila.Enfileirar(ctx, w.DB, "nao-existe", nil)
	j, _ := fila.Pegar(ctx, w.DB, w.Cfg.Nome)
	w.executar(ctx, j)
	j, _ = fila.Obter(ctx, w.DB, id)
	if j.Estado != fila.Erro || j.Erro == "" {
		t.Fatalf("esperava erro: %+v", j)
	}
}

// Sem Docker e sem alfred: nada pode sair "reprovado". Docker vira indisponível e tudo que
// dependia dele vira não avaliado.
func TestDiagnosticoSemInfraNaoReprova(t *testing.T) {
	ctx := context.Background()
	w := montar(t)
	id, _ := fila.Enfileirar(ctx, w.DB, "diagnostico", nil)
	j, _ := fila.Pegar(ctx, w.DB, w.Cfg.Nome)
	w.executar(ctx, j)
	j, _ = fila.Obter(ctx, w.DB, id)
	if j.Estado != fila.Concluido {
		t.Fatalf("estado: %+v", j)
	}
	var r ResultadoDiagnostico
	if err := json.Unmarshal(j.Resultado, &r); err != nil {
		t.Fatal(err)
	}
	if r.Resumo[estados.Reprovou] != 0 || r.Resumo[estados.Passou] != 0 {
		t.Fatalf("resumo: %+v", r.Resumo)
	}
	if r.Resumo[estados.NaoAvaliado] != 7 || r.Resumo[estados.Indisponivel] != 2 {
		t.Fatalf("resumo: %+v", r.Resumo)
	}
}
