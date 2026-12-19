package config

import (
	"strings"
	"testing"
	"time"
)

func fonte(m map[string]string) Fonte { return func(k string) string { return m[k] } }

func TestWebFaltandoListaTudo(t *testing.T) {
	_, err := CarregarWeb(fonte(nil))
	if err == nil {
		t.Fatal("esperava erro")
	}
	for _, nome := range []string{"BATEDOR_DADOS", "BATEDOR_WEB_ESCUTA", "BATEDOR_WEB_HOSTS"} {
		if !strings.Contains(err.Error(), nome) {
			t.Errorf("erro não cita %s: %v", nome, err)
		}
	}
}

func TestDadosRelativoRecusado(t *testing.T) {
	_, err := CarregarBase(fonte(map[string]string{"BATEDOR_DADOS": "dados"}))
	if err == nil || !strings.Contains(err.Error(), "absoluto") {
		t.Fatalf("esperava recusa de caminho relativo, veio %v", err)
	}
}

func TestWebOk(t *testing.T) {
	w, err := CarregarWeb(fonte(map[string]string{
		"BATEDOR_DADOS": "/dados/", "BATEDOR_WEB_ESCUTA": ":8080",
		"BATEDOR_WEB_HOSTS": " 127.0.0.1:8790, ,localhost:8790",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if w.Dados != "/dados" || len(w.Hosts) != 2 || w.Hosts[1] != "localhost:8790" {
		t.Fatalf("valores inesperados: %+v", w)
	}
}

func TestProxyRecusaRaiz(t *testing.T) {
	_, err := CarregarProxy(fonte(map[string]string{
		"BATEDOR_PROXY_ESCUTA": ":2375", "BATEDOR_PROXY_SOCKET": "/var/run/docker.sock",
		"BATEDOR_PROXY_MONTAGENS": "/",
	}))
	if err == nil || !strings.Contains(err.Error(), "raiz") {
		t.Fatalf("esperava recusa da raiz, veio %v", err)
	}
}

func TestWorkerDuracaoInvalida(t *testing.T) {
	_, err := CarregarWorker(fonte(map[string]string{
		"BATEDOR_DADOS": "/dados", "BATEDOR_DOCKER_URL": "http://p:2375",
		"BATEDOR_ARAUTO_URL": "http://a:8765/", "BATEDOR_IMAGEM": "batedor:dev",
		"BATEDOR_WORKER_PULSO": "abc",
	}))
	if err == nil || !strings.Contains(err.Error(), "BATEDOR_WORKER_PULSO") {
		t.Fatalf("esperava erro de duração, veio %v", err)
	}
}

func TestWorkerPadroes(t *testing.T) {
	w, err := CarregarWorker(fonte(map[string]string{
		"BATEDOR_DADOS": "/dados", "BATEDOR_DOCKER_URL": "http://p:2375",
		"BATEDOR_ARAUTO_URL": "http://a:8765/", "BATEDOR_IMAGEM": "batedor:dev",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if w.ArautoURL != "http://a:8765" || w.Pulso != 15*time.Second || !strings.HasPrefix(w.Nome, "worker-") {
		t.Fatalf("valores inesperados: %+v", w)
	}
}
