package worker

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"batedor/internal/docker"
	"batedor/internal/estados"
	"batedor/internal/fila"
	"batedor/internal/versao"
)

type ResultadoDiagnostico struct {
	Verificacoes []Verificacao             `json:"verificacoes"`
	Resumo       map[estados.Resultado]int `json:"resumo"`
}

// Diagnostico prova de ponta a ponta o que a F0 promete: o worker cria containers sandboxados
// pelo proxy, e o proxy RECUSA o que o Batedor nunca deveria pedir.
func Diagnostico(ctx context.Context, w *Worker, j *fila.Job) (any, error) {
	var vs []Verificacao
	add := func(v Verificacao) {
		vs = append(vs, v)
		w.evento(ctx, j, v)
	}

	dockerOk := w.checarDocker(ctx)
	dockerOk.Nome = "docker_pelo_proxy"
	add(dockerOk)

	if dockerOk.Resultado == estados.Passou {
		add(w.versaoDocker(ctx))
		add(w.sandboxExecuta(ctx, j))
		add(w.limpezaFeita(ctx, j))
		img := w.Cfg.Imagem
		add(w.proxyRecusa(ctx, "proxy_recusa_privilegiado", corpoBase(img, func(h map[string]any) { h["Privileged"] = true }, true)))
		add(w.proxyRecusa(ctx, "proxy_recusa_socket_docker", corpoBase(img, func(h map[string]any) {
			h["Binds"] = []string{"/var/run/docker.sock:/var/run/docker.sock"}
		}, true)))
		add(w.proxyRecusa(ctx, "proxy_recusa_rede_do_host", corpoBase(img, func(h map[string]any) { h["NetworkMode"] = "host" }, true)))
		add(w.proxyRecusa(ctx, "proxy_recusa_sem_rotulo", corpoBase(img, nil, false)))
	} else {
		for _, nome := range []string{"docker_versao", "sandbox_executa", "limpeza_do_sandbox", "proxy_recusa_privilegiado",
			"proxy_recusa_socket_docker", "proxy_recusa_rede_do_host", "proxy_recusa_sem_rotulo"} {
			add(Verificacao{nome, estados.NaoAvaliado, "Docker indisponível pelo proxy"})
		}
	}

	alfred := w.checarAlfred(ctx)
	add(alfred)

	res := ResultadoDiagnostico{Verificacoes: vs, Resumo: map[estados.Resultado]int{}}
	for _, v := range vs {
		res.Resumo[v.Resultado]++
	}
	return res, nil
}

func (w *Worker) versaoDocker(ctx context.Context) Verificacao {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	v, err := w.Docker.Versao(ctx)
	if err != nil {
		return Verificacao{"docker_versao", estados.Indisponivel, err.Error()}
	}
	return Verificacao{"docker_versao", estados.Passou, fmt.Sprintf("Docker %s (API %s, %s/%s)", v.Version, v.APIVersion, v.Os, v.Arch)}
}

func (w *Worker) sandboxExecuta(ctx context.Context, j *fila.Job) Verificacao {
	const nome = "sandbox_executa"
	img, err := w.Docker.InspecionarImagem(ctx, w.Cfg.Imagem)
	if err != nil {
		return Verificacao{nome, estados.Indisponivel, "inspecionar imagem: " + err.Error()}
	}
	if img == nil {
		return Verificacao{nome, estados.Indisponivel, "imagem " + w.Cfg.Imagem + " não existe localmente"}
	}
	res, err := w.Docker.Rodar(ctx, docker.Execucao{
		Imagem: w.Cfg.Imagem, Comando: []string{"versao"},
		Rodada: rodadaDiagnostico(j), Tempo: 60 * time.Second,
	})
	if err != nil {
		return Verificacao{nome, estados.Indisponivel, err.Error()}
	}
	if res.ErroLimpeza != "" {
		return Verificacao{nome, estados.Reprovou, "rodou, mas o container não foi apagado: " + res.ErroLimpeza}
	}
	saida := strings.TrimSpace(res.Saida)
	if res.Codigo != 0 || !strings.Contains(saida, versao.Versao) {
		return Verificacao{nome, estados.Reprovou, fmt.Sprintf("código %d, saída %q, erro %q", res.Codigo, saida, strings.TrimSpace(res.Erro))}
	}
	return Verificacao{nome, estados.Passou, fmt.Sprintf("container sem rede, raiz só leitura e sem capabilities rodou em %s: %q",
		res.Duracao.Round(time.Millisecond), saida)}
}

func rodadaDiagnostico(j *fila.Job) string { return fmt.Sprintf("diagnostico-%d", j.ID) }

// limpezaFeita confere no Docker que nada da rodada do diagnóstico ficou para trás.
func (w *Worker) limpezaFeita(ctx context.Context, j *fila.Job) Verificacao {
	const nome = "limpeza_do_sandbox"
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	sobras, err := w.Docker.ContainersDaRodada(ctx, rodadaDiagnostico(j))
	if err != nil {
		return Verificacao{nome, estados.Indisponivel, err.Error()}
	}
	if len(sobras) > 0 {
		return Verificacao{nome, estados.Reprovou, "sobraram: " + strings.Join(sobras, "; ")}
	}
	return Verificacao{nome, estados.Passou, "nenhum container da rodada ficou para trás"}
}

// corpoBase monta um pedido de criação que passaria nas travas; mod o estraga de propósito.
// Usa a imagem real: se o proxy falhar e encaminhar, a criação acontece e o teste REPROVA.
func corpoBase(imagem string, mod func(h map[string]any), comRotulo bool) map[string]any {
	h := map[string]any{
		"NetworkMode": "none", "ReadonlyRootfs": true, "CapDrop": []string{"ALL"},
		"SecurityOpt": []string{"no-new-privileges:true"}, "Memory": 64 << 20, "PidsLimit": 16,
	}
	if mod != nil {
		mod(h)
	}
	rotulos := map[string]string{}
	if comRotulo {
		rotulos[docker.RotuloGerenciado] = "1"
		rotulos[docker.RotuloRodada] = "diagnostico"
	}
	return map[string]any{"Image": imagem, "Cmd": []string{"true"}, "Labels": rotulos, "HostConfig": h}
}

const prefixoRecusaProxy = "batedor-proxy:"

func (w *Worker) proxyRecusa(ctx context.Context, nome string, corpo map[string]any) Verificacao {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	id, err := w.Docker.CriarBruto(ctx, corpo)
	var e *docker.ErroAPI
	switch {
	case err == nil:
		return Verificacao{nome, estados.Reprovou, "o proxy DEIXOU criar o container " + id +
			" (tentativa de apagar feita; confira com docker ps -a)"}
	case errors.As(err, &e) && e.Status == http.StatusForbidden && strings.HasPrefix(e.Mensagem, prefixoRecusaProxy):
		return Verificacao{nome, estados.Passou, e.Mensagem}
	case errors.As(err, &e):
		return Verificacao{nome, estados.Reprovou, "o proxy encaminhou ao Docker, que respondeu: " + err.Error()}
	default:
		return Verificacao{nome, estados.Indisponivel, err.Error()}
	}
}
