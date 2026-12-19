package store

import (
	"context"
	"sync"
	"testing"
)

func TestMigrarIdempotenteEConcorrente(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	var wg sync.WaitGroup
	erros := make(chan error, 3)
	for range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			db, err := Abrir(ctx, dir)
			if err != nil {
				erros <- err
				return
			}
			db.Close()
		}()
	}
	wg.Wait()
	close(erros)
	for err := range erros {
		t.Fatal(err)
	}
	db, err := Abrir(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM schema_migracao`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	lista, _ := listarMigracoes()
	if n != len(lista) {
		t.Fatalf("migrações aplicadas = %d, esperado %d", n, len(lista))
	}
	var modo string
	if err := db.QueryRow(`PRAGMA journal_mode`).Scan(&modo); err != nil || modo != "wal" {
		t.Fatalf("journal_mode = %q (%v), esperado wal", modo, err)
	}
}

func TestComponenteUpsert(t *testing.T) {
	ctx := context.Background()
	db, err := Abrir(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := RegistrarComponente(ctx, db, "worker-a", "worker", "dev", map[string]int{"x": 1}); err != nil {
		t.Fatal(err)
	}
	if err := RegistrarComponente(ctx, db, "worker-a", "worker", "dev", map[string]int{"x": 2}); err != nil {
		t.Fatal(err)
	}
	lista, err := ListarComponentes(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if len(lista) != 1 || string(lista[0].Estado) != `{"x":2}` || lista[0].AtualizadoEm.IsZero() {
		t.Fatalf("inesperado: %+v", lista)
	}
}
