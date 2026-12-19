package fila

import (
	"context"
	"database/sql"
	"sync"
	"testing"

	"batedor/internal/store"
)

func abrir(t *testing.T) *sql.DB {
	t.Helper()
	db, err := store.Abrir(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestCicloDeVida(t *testing.T) {
	ctx := context.Background()
	db := abrir(t)
	id, err := Enfileirar(ctx, db, "diagnostico", nil)
	if err != nil {
		t.Fatal(err)
	}
	j, err := Pegar(ctx, db, "w1")
	if err != nil || j == nil || j.ID != id || j.Estado != Rodando || j.Worker != "w1" || j.IniciadoEm == nil {
		t.Fatalf("pegar: %+v %v", j, err)
	}
	if j2, err := Pegar(ctx, db, "w2"); err != nil || j2 != nil {
		t.Fatalf("segundo pegar deveria vir vazio: %+v %v", j2, err)
	}
	if err := RegistrarEvento(ctx, db, &id, "info", "passo 1", map[string]int{"n": 1}); err != nil {
		t.Fatal(err)
	}
	if err := Concluir(ctx, db, id, map[string]string{"ok": "sim"}); err != nil {
		t.Fatal(err)
	}
	if err := Concluir(ctx, db, id, nil); err == nil {
		t.Fatal("concluir duas vezes deveria falhar")
	}
	j, _ = Obter(ctx, db, id)
	if j.Estado != Concluido || string(j.Resultado) != `{"ok":"sim"}` || j.TerminadoEm == nil {
		t.Fatalf("obter: %+v", j)
	}
	ev, err := Eventos(ctx, db, id, 0, 10)
	if err != nil || len(ev) != 1 || ev[0].Mensagem != "passo 1" {
		t.Fatalf("eventos: %+v %v", ev, err)
	}
}

func TestPegarConcorrenteNaoDuplica(t *testing.T) {
	ctx := context.Background()
	db := abrir(t)
	for range 20 {
		if _, err := Enfileirar(ctx, db, "x", nil); err != nil {
			t.Fatal(err)
		}
	}
	var mu sync.Mutex
	vistos := map[int64]int{}
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				j, err := Pegar(ctx, db, "w")
				if err != nil {
					t.Error(err)
					return
				}
				if j == nil {
					return
				}
				mu.Lock()
				vistos[j.ID]++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if len(vistos) != 20 {
		t.Fatalf("pegou %d jobs, esperado 20", len(vistos))
	}
	for id, n := range vistos {
		if n != 1 {
			t.Fatalf("job %d pego %d vezes", id, n)
		}
	}
}

func TestInterromper(t *testing.T) {
	ctx := context.Background()
	db := abrir(t)
	id, _ := Enfileirar(ctx, db, "x", nil)
	if _, err := Pegar(ctx, db, "w1"); err != nil {
		t.Fatal(err)
	}
	n, err := Interromper(ctx, db, "w1")
	if err != nil || n != 1 {
		t.Fatalf("interromper: %d %v", n, err)
	}
	j, _ := Obter(ctx, db, id)
	if j.Estado != Interrompido || j.Erro == "" {
		t.Fatalf("estado: %+v", j)
	}
}
