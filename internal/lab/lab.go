package lab

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"batedor/internal/acoplador"
	"batedor/internal/docker"
	"batedor/internal/fonte"
	"batedor/internal/nucleo"
	"batedor/internal/sandbox"
	"batedor/internal/store"
)

// Lab de UM acoplador aprovado.
type Lab struct {
	SB            *sandbox.Sandbox
	Docker        *docker.Cliente
	Dados         string
	ImagemBatedor string // a imagem do próprio Batedor (espera de portas dentro da rede do lab)
	Reg           *acoplador.Registro
	Man           *acoplador.Manifesto
	Log           func(nivel, msg string)
}

func (l *Lab) log(nivel, msg string) {
	if l.Log != nil {
		l.Log(nivel, msg)
	}
}

// Pronto: o lab de uma tag, preparado (gravado em <dir>/.pronto.json).
type Pronto struct {
	Acoplador   string         `json:"acoplador"`
	Digest      string         `json:"digest"`
	Tag         string         `json:"tag"`
	Versao      string         `json:"versao"`
	Dir         string         `json:"dir"`
	Runtime     string         `json:"runtime"`
	Autoload    string         `json:"autoload"`
	Pacotes     int            `json:"pacotes"`
	Conferido   map[string]any `json:"conferido"`
	PreparadoEm string         `json:"preparado_em"`
	Segundos    float64        `json:"segundos"`
	DeCache     bool           `json:"de_cache"`
	// VersaoDeclarada: a constante de versão do alvo quando difere da tag (tag publicada sem
	// atualizar a constante). Aceita só se o código veio do fonte da tag em /app (não de vendor/);
	// as conferências seguintes exigem esta mesma versão.
	VersaoDeclarada string `json:"versao_declarada,omitempty"`
	Aviso           string `json:"aviso,omitempty"`
}

func (p *Pronto) App() string { return filepath.Join(p.Dir, "app") }

// Instalados: pacotes que o lab da tag já traz (nome → versão).
func (p *Pronto) Instalados() map[string]string {
	m := map[string]string{}
	b, err := os.ReadFile(filepath.Join(p.Dir, "instalados.json"))
	if err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

// Dir do lab de uma tag.
func (l *Lab) Dir(tag string) string { return filepath.Join(l.Dados, "labs", l.Man.Nome, tag) }

// Versao da tag sem o prefixo do manifesto (v13.37.0 → 13.37.0).
func (l *Lab) Versao(tag string) string { return strings.TrimPrefix(tag, l.Man.Corpus.PrefixoDaTag()) }

func gravarJSON(arq string, v any) error {
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	tmp := arq + ".tmp"
	if err := os.WriteFile(tmp, b, 0o640); err != nil {
		return err
	}
	return os.Rename(tmp, arq)
}

// Carregar devolve o lab pronto da tag, se houver (e se foi feito por ESTA imagem).
func (l *Lab) Carregar(tag string) (*Pronto, error) {
	b, err := os.ReadFile(filepath.Join(l.Dir(tag), ".pronto.json"))
	if err != nil {
		return nil, err
	}
	var p Pronto
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, err
	}
	if p.Digest != l.Reg.Digest {
		return nil, fmt.Errorf("o lab de %s foi preparado por outra imagem do acoplador", tag)
	}
	if _, err := os.Stat(filepath.Join(p.App())); err != nil {
		return nil, err
	}
	p.DeCache = true
	return &p, nil
}

// Preparar monta o lab da tag (código pela tag inteira, dependências pelo acoplador, com rede só
// aqui). Com refazer=false reaproveita o lab pronto desta mesma imagem.
func (l *Lab) Preparar(ctx context.Context, repo *fonte.Repo, tag, rodada string, refazer bool) (*Pronto, error) {
	if l.Man.Lab == nil || !l.Man.Declara("preparar-lab") {
		return nil, fmt.Errorf("o acoplador %s não tem lab", l.Man.Nome)
	}
	if err := fonte.ValidarRef(tag); err != nil {
		return nil, err
	}
	if !refazer {
		if p, err := l.Carregar(tag); err == nil {
			return p, nil
		}
	}
	t0 := time.Now()
	dir := l.Dir(tag)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}
	_ = os.Remove(filepath.Join(dir, ".pronto.json"))
	fonteDir := filepath.Join(dir, ".fonte")
	novo := filepath.Join(dir, ".novo")
	_ = os.RemoveAll(fonteDir)
	_ = os.RemoveAll(novo)
	defer os.RemoveAll(fonteDir)
	defer os.RemoveAll(novo)
	l.log("info", "lab "+tag+": extraindo a tag")
	if _, err := repo.Extrair(ctx, tag, nil, fonteDir); err != nil {
		return nil, fmt.Errorf("extrair %s: %w", tag, err)
	}
	versao := l.Versao(tag)
	l.log("info", "lab "+tag+": instalando dependências (rede só nesta etapa)")
	r, err := l.SB.Rodar(ctx, sandbox.Comando{Digest: l.Reg.Digest, Comando: "preparar-lab", Alvo: fonteDir, Saida: novo,
		Rodada: rodada, Rede: "bridge", TmpfsTam: "2g", Memoria: 3 << 30, CPUs: 2, Pids: 512,
		Tempo: time.Duration(l.Man.Lab.TempoPreparo()+120) * time.Second,
		Env:   []string{"BATEDOR_TAG=" + tag, "BATEDOR_VERSAO=" + versao, "BATEDOR_TEMPO=" + strconv.Itoa(l.Man.Lab.TempoPreparo())}})
	if err != nil {
		return nil, err
	}
	var res struct {
		Estado   string `json:"estado"`
		Onde     string `json:"onde"`
		Saida    string `json:"saida"`
		Runtime  string `json:"runtime"`
		Autoload string `json:"autoload"`
		Pacotes  int    `json:"pacotes"`
	}
	if e := sandbox.JSONDaSaida(r, &res); e != nil || r.Codigo != 0 || res.Estado != "pronto" {
		if res.Onde != "" {
			return nil, fmt.Errorf("lab %s não montou (%s): %s", tag, res.Onde, nucleo.Fim(res.Saida, 600))
		}
		return nil, sandbox.ErroComando("preparar-lab", r)
	}
	_ = os.RemoveAll(filepath.Join(dir, "app"))
	if err := os.Rename(filepath.Join(novo, "app"), filepath.Join(dir, "app")); err != nil {
		return nil, err
	}
	if err := os.Rename(filepath.Join(novo, "instalados.json"), filepath.Join(dir, "instalados.json")); err != nil {
		return nil, err
	}
	p := &Pronto{Acoplador: l.Man.Nome, Digest: l.Reg.Digest, Tag: tag, Versao: versao, Dir: dir, Runtime: res.Runtime,
		Autoload: res.Autoload, Pacotes: res.Pacotes, PreparadoEm: store.Agora()}
	conf, err := l.Conferir(ctx, p, nil, "", rodada)
	if err != nil {
		return nil, err
	}
	if v, de := textoDe(conf, "versao"), textoDe(conf, "de"); l.Man.Lab.Conferir != nil && v != "" && v != p.Versao &&
		strings.HasPrefix(de, "/app/") && !strings.Contains(de, "/vendor/") {
		p.VersaoDeclarada = v
		p.Aviso = fmt.Sprintf("a tag %s declara a versão %q na constante (%s): o código é o fonte da tag em /app, então o lab segue com esta ressalva", tag, v, de)
		l.log("alerta", "lab "+tag+": "+p.Aviso)
	}
	if motivo := l.versoesIntactas(p, conf, nil); motivo != "" {
		return nil, fmt.Errorf("lab %s: %s", tag, motivo)
	}
	p.Conferido = conf
	p.Segundos = time.Since(t0).Seconds()
	if err := gravarJSON(filepath.Join(dir, ".pronto.json"), p); err != nil {
		return nil, err
	}
	l.log("info", fmt.Sprintf("lab %s pronto: %s, %d pacotes, %.0f s", tag, res.Runtime, res.Pacotes, p.Segundos))
	return p, nil
}

func (l *Lab) montagensApp(p *Pronto, poc, sob string, pocGravavel bool) []docker.Montagem {
	m := []docker.Montagem{{Origem: p.App(), Destino: "/app", SomenteLeitura: true}}
	if poc != "" {
		m = append(m, docker.Montagem{Origem: poc, Destino: "/poc", SomenteLeitura: !pocGravavel})
	}
	if sob != "" {
		m = append(m, docker.Montagem{Origem: sob, Destino: "/lab", SomenteLeitura: true})
	}
	return m
}

// Conferir pergunta ao acoplador o runtime, as extensões e a versão do alvo no lab.
func (l *Lab) Conferir(ctx context.Context, p *Pronto, ext []string, sob, rodada string) (map[string]any, error) {
	r, err := l.SB.Rodar(ctx, sandbox.Comando{Digest: l.Reg.Digest, Comando: "executar", Args: []string{"--conferir"},
		Extras: l.montagensApp(p, "", sob, false), Rodada: rodada, Tempo: 3 * time.Minute, Memoria: 512 << 20,
		Env: []string{"BATEDOR_EXTENSOES=" + strings.Join(ext, ",")}})
	if err != nil {
		return nil, err
	}
	var conf map[string]any
	if e := sandbox.JSONDaSaida(r, &conf); e != nil || r.Codigo != 0 {
		return nil, sandbox.ErroComando("executar --conferir", r)
	}
	return conf, nil
}

func textoDe(m map[string]any, k string) string {
	s, _ := m[k].(string)
	return s
}

// versoesIntactas: runtime e alvo TÊM de ser os da rodada, e o alvo vem de /app.
func (l *Lab) versoesIntactas(p *Pronto, conf map[string]any, ext []string) string {
	rt, _ := conf["runtime"].(string)
	if p.Runtime != "" && rt != p.Runtime {
		return fmt.Sprintf("runtime %q, o da rodada é %q", rt, p.Runtime)
	}
	if c := l.Man.Lab.Conferir; c != nil {
		v, _ := conf["versao"].(string)
		de, _ := conf["de"].(string)
		esperada := p.Versao
		if p.VersaoDeclarada != "" {
			esperada = p.VersaoDeclarada
		}
		if v != esperada {
			return fmt.Sprintf("o alvo diz versão %q, a rodada é %q", v, p.Versao)
		}
		if !strings.HasPrefix(de, "/app/") {
			return fmt.Sprintf("a classe de versão veio de %q, não de /app", de)
		}
	}
	carregadas := map[string]bool{}
	if l, ok := conf["extensoes"].([]any); ok {
		for _, e := range l {
			if s, ok := e.(string); ok {
				carregadas[strings.ToLower(s)] = true
			}
		}
	}
	var faltam []string
	for _, e := range ext {
		if !carregadas[e] {
			faltam = append(faltam, e)
		}
	}
	if len(faltam) > 0 {
		return "extensão não carregou: " + strings.Join(faltam, ", ")
	}
	return ""
}

// PedidoPoC: um PoC para rodar.
type PedidoPoC struct {
	Dir      string // pasta da execução (sob Dados): recebe o PoC, a saída e a evidência
	Codigo   string // código do PoC
	Nonce    string
	Spec     *Spec  // nil = lab padrão
	Servidor string // código do servidor HTTP (quando Spec.HTTP)
	Rodada   string // rótulo dos containers/redes desta execução (limpeza)
}

// Etapa da montagem do lab sob medida (vai para a evidência).
type Etapa struct {
	Etapa    string  `json:"etapa"`
	OK       bool    `json:"ok"`
	Segundos float64 `json:"segundos"`
	Saida    string  `json:"saida,omitempty"`
}

type InfoSobMedida struct {
	Spec     *Spec   `json:"spec"`
	Etapas   []Etapa `json:"etapas"`
	Rede     string  `json:"rede"`
	Segundos float64 `json:"segundos"`
}

// ResultadoPoC: a execução, já com os marcadores lidos (quem julga é o núcleo, pela tabela).
type ResultadoPoC struct {
	nucleo.Execucao
	Saida     string         `json:"saida"`
	SobMedida *InfoSobMedida `json:"lab_sob_medida,omitempty"`
	Sobras    []string       `json:"sobras,omitempty"`
}

// RodarPoC roda o PoC no lab padrão (sem rede) ou num lab sob medida montado só para ele.
func (l *Lab) RodarPoC(ctx context.Context, p *Pronto, ped PedidoPoC) (*ResultadoPoC, error) {
	if len(ped.Nonce) < 12 {
		return nil, fmt.Errorf("nonce curto demais")
	}
	if err := os.MkdirAll(ped.Dir, 0o750); err != nil {
		return nil, err
	}
	arq := "poc" + l.Man.Lab.ExtensaoPoC
	if err := os.WriteFile(filepath.Join(ped.Dir, arq), []byte(ped.Codigo), 0o640); err != nil {
		return nil, err
	}
	if ped.Spec.Vazia() {
		res, err := l.executar(ctx, p, ped, arq, "none", "", nil, nil)
		if err != nil {
			return nil, err
		}
		if sobras, err := l.Docker.LimparRodada(context.WithoutCancel(ctx), ped.Rodada); err == nil {
			res.Sobras = sobras
		}
		return res, nil
	}
	return l.sobMedida(ctx, p, ped, arq)
}

func (l *Lab) executar(ctx context.Context, p *Pronto, ped PedidoPoC, arq, rede, sob string, ext []string, env map[string]string) (*ResultadoPoC, error) {
	tempo := l.Man.Lab.TempoPoC()
	vars := append(envLista(env), "BATEDOR_TEMPO="+strconv.Itoa(tempo), "BATEDOR_EXTENSOES="+strings.Join(ext, ","))
	r, err := l.SB.Rodar(ctx, sandbox.Comando{Digest: l.Reg.Digest, Comando: "executar", Args: []string{arq},
		Extras: l.montagensApp(p, ped.Dir, sob, true), Rodada: ped.Rodada, Rede: rede,
		Tempo: time.Duration(tempo+60) * time.Second, Memoria: 1 << 30, CPUs: 2, Pids: 512, Env: vars})
	if err != nil {
		return nil, err
	}
	saida := r.Saida
	if r.Erro != "" {
		saida += r.Erro
	}
	_ = os.WriteFile(filepath.Join(ped.Dir, "saida.txt"), []byte(saida), 0o640)
	estado := nucleo.EstadoPorCodigo(r.Codigo, l.Man.Lab.CodigosRodou)
	if r.EstourouTempo {
		estado = nucleo.ExecEstourouTempo
	}
	return &ResultadoPoC{
		Execucao: nucleo.Execucao{Estado: estado, Marcadores: nucleo.LerMarcadores(saida, ped.Nonce),
			CodigoDeSaida: r.Codigo, Arquivo: filepath.Join(ped.Dir, arq)},
		Saida: nucleo.Fim(saida, 4000),
	}, nil
}

func semLab(motivo string, info *InfoSobMedida) *ResultadoPoC {
	return &ResultadoPoC{Execucao: nucleo.Execucao{Estado: nucleo.ExecSemLab, PorQue: motivo}, SobMedida: info}
}

// sobMedida monta o lab da especificação, roda o PoC nele e APAGA TUDO no fim (containers, rede,
// vendor dos pacotes). A evidência (pedido, lock, servidor, saídas) fica na pasta da execução.
func (l *Lab) sobMedida(ctx context.Context, p *Pronto, ped PedidoPoC, arq string) (res *ResultadoPoC, errFinal error) {
	t0 := time.Now()
	s := ped.Spec
	ident := ped.Nonce[:12]
	info := &InfoSobMedida{Spec: s, Etapas: []Etapa{}, Rede: "batedor-" + ped.Rodada + " (interna)"}
	etapa := func(nome string, ok bool, saida string) bool {
		info.Etapas = append(info.Etapas, Etapa{nome, ok, float64(time.Since(t0).Milliseconds()) / 1000, nucleo.Fim(saida, 600)})
		return ok
	}
	_ = gravarJSON(filepath.Join(ped.Dir, "lab-pedido.json"), s)
	sob := ""
	limpeza := context.WithoutCancel(ctx)
	defer func() {
		sobras, err := l.Docker.LimparRodada(limpeza, ped.Rodada)
		if err != nil {
			sobras = append(sobras, err.Error())
		}
		if sob != "" {
			if err := os.RemoveAll(sob); err != nil {
				sobras = append(sobras, "pasta "+sob+": "+err.Error())
			}
		}
		info.Segundos = time.Since(t0).Seconds()
		if res != nil {
			res.Sobras = sobras
			res.SobMedida = info
		}
	}()

	// 1. pacotes numa pasta À PARTE (com rede, antes de qualquer serviço existir)
	if len(s.Pacotes) > 0 {
		sob = filepath.Join(p.Dir, "sob-medida-"+ident)
		_ = os.RemoveAll(sob)
		pk := map[string]string{}
		for _, x := range s.Pacotes {
			pk[x.Nome] = x.Versao
		}
		b, _ := json.Marshal(pk)
		r, err := l.SB.Rodar(ctx, sandbox.Comando{Digest: l.Reg.Digest, Comando: "preparar-lab", Args: []string{"extra"},
			Saida: sob, Extras: l.montagensApp(p, "", "", false), Rodada: ped.Rodada, Rede: "bridge", TmpfsTam: "1g",
			Memoria: 2 << 30, CPUs: 2, Pids: 512, Tempo: 16 * time.Minute,
			Env: []string{"BATEDOR_PACOTES=" + string(b), "BATEDOR_VERSAO=" + p.Versao, "BATEDOR_TEMPO=900"}})
		if err != nil {
			return nil, err
		}
		if !etapa("pacotes", r.Codigo == 0, r.Saida+r.Erro) {
			return semLab("o lab sob medida não montou (pacotes)", info), nil
		}
		if lock, err := os.ReadFile(filepath.Join(sob, "composer.lock")); err == nil {
			_ = os.WriteFile(filepath.Join(ped.Dir, "lab-pacotes.lock"), lock, 0o640)
		}
	}

	// 2. versões intactas: o runtime e o alvo são os da rodada, e as extensões pedidas carregam
	conf, err := l.Conferir(ctx, p, s.Extensoes, sob, ped.Rodada)
	if err != nil {
		etapa("versoes_intactas", false, err.Error())
		return semLab("o lab sob medida não montou (conferência)", info), nil
	}
	if motivo := l.versoesIntactas(p, conf, s.Extensoes); !etapa("versoes_intactas", motivo == "", motivo) {
		return semLab("o lab sob medida não montou: "+motivo, info), nil
	}

	// 3. rede SEM SAÍDA
	rede := "batedor-" + ped.Rodada
	if _, err := l.Docker.CriarRede(ctx, rede, ped.Rodada); !etapa("rede_interna", err == nil, errTxt(err)) {
		return semLab("o lab sob medida não montou (rede interna)", info), nil
	}

	// 4. serviços do catálogo (imagem local; download só se o proxy deixar)
	var alvos []string
	for _, x := range s.Servicos {
		c := Catalogo[x.Nome]
		img := c.ImagemCompleta(x.Versao)
		local, err := l.Docker.InspecionarImagem(ctx, img)
		if err == nil && local == nil {
			err = l.Docker.Baixar(ctx, c.Imagem, x.Versao)
		}
		if !etapa("imagem:"+img, err == nil, errTxt(err)) {
			return semLab("o lab sob medida não montou (imagem "+img+")", info), nil
		}
		var env []string
		for k, v := range c.Env {
			env = append(env, k+"="+v)
		}
		_, err = l.Docker.Iniciar(ctx, docker.Execucao{Imagem: img, Usuario: c.Usuario, Env: env, Rede: rede,
			Aliases: []string{x.Nome}, Rodada: ped.Rodada, MemoriaBytes: 1 << 30, CPUs: 2, Pids: 512,
			Tmpfs: tmpfsDoServico(c)}, x.Nome)
		if !etapa("servico:"+x.Nome, err == nil, errTxt(err)) {
			return semLab("o lab sob medida não montou (serviço "+x.Nome+")", info), nil
		}
		alvos = append(alvos, fmt.Sprintf("%s:%d", x.Nome, c.Porta))
	}

	env := EnvDoPoC(s, l.Man.Lab.PortaHTTP)
	// 5. servidor HTTP com N workers (o código dele é evidência: fica na pasta da execução)
	var idServidor string
	if s.HTTP != nil {
		arqS := "servidor" + l.Man.Lab.ExtensaoPoC
		if err := os.WriteFile(filepath.Join(ped.Dir, arqS), []byte(ped.Servidor), 0o640); err != nil {
			return nil, err
		}
		vars := append(envLista(env), "BATEDOR_WORKERS="+strconv.Itoa(s.HTTP.Workers), "BATEDOR_EXTENSOES="+strings.Join(s.Extensoes, ","))
		idServidor, err = l.SB.Iniciar(ctx, sandbox.Comando{Digest: l.Reg.Digest, Comando: "servidor", Args: []string{arqS},
			Extras: l.montagensApp(p, ped.Dir, sob, false), Rodada: ped.Rodada, Rede: rede, Aliases: []string{"app"},
			Memoria: 1 << 30, CPUs: 2, Pids: 512, Env: vars}, "app")
		if !etapa("http", err == nil, errTxt(err)) {
			return semLab("o lab sob medida não montou (servidor HTTP)", info), nil
		}
		alvos = append(alvos, fmt.Sprintf("app:%d", l.Man.Lab.PortaHTTP))
	}

	// 6. todos respondendo (pela imagem do Batedor, de dentro da rede do lab)
	if len(alvos) > 0 {
		r, err := l.Docker.Rodar(ctx, docker.Execucao{Imagem: l.ImagemBatedor,
			Comando: append([]string{"esperar-portas", "--tempo", "150s"}, alvos...), Usuario: sandbox.Usuario(),
			Rede: rede, Rodada: ped.Rodada, MemoriaBytes: 64 << 20, Pids: 32, Tempo: 3 * time.Minute})
		ok := err == nil && r.Codigo == 0
		if !etapa("prontos", ok, errTxt(err)+r.Saida+r.Erro) {
			if idServidor != "" {
				if lg, e := l.Docker.Logs(limpeza, idServidor, 200); e == nil {
					_ = os.WriteFile(filepath.Join(ped.Dir, "servidor-log.txt"), []byte(lg), 0o640)
				}
			}
			return semLab("serviço do lab sob medida não respondeu a tempo", info), nil
		}
	}

	// 7. o PoC, na rede interna
	res, err = l.executar(ctx, p, ped, arq, rede, sob, s.Extensoes, env)
	if err != nil {
		return nil, err
	}
	etapa("poc", true, fmt.Sprintf("código %d", res.CodigoDeSaida))
	if idServidor != "" {
		if lg, e := l.Docker.Logs(limpeza, idServidor, 400); e == nil {
			_ = os.WriteFile(filepath.Join(ped.Dir, "servidor-log.txt"), []byte(lg), 0o640)
		}
	}
	return res, nil
}

func tmpfsDoServico(c Servico) map[string]string {
	t := map[string]string{"/tmp": "rw,nosuid,size=128m,mode=1777"}
	for k, v := range c.Tmpfs {
		t[k] = v
	}
	return t
}

func errTxt(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
