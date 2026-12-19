package worker

import (
	"log/slog"
	"testing"

	"batedor/internal/config"
	"batedor/internal/web"
)

// Todo tipo que o site pode enfileirar tem executor no worker (senão o job morre como
// "tipo de job desconhecido").
func TestTodoTipoDaWebTemExecutor(t *testing.T) {
	w, err := Novo(config.Worker{DockerURL: "http://proxy-docker:2375"}, nil, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	for _, tipo := range web.TiposPermitidos() {
		if w.tipos[tipo] == nil {
			t.Errorf("o site aceita %q, mas o worker não sabe rodar", tipo)
		}
	}
}
