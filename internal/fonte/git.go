// Package fonte cuida do clone do repositório do alvo e de tirar dele o código de uma tag.
// Regras (herdadas do antigo, D5/§3.4): o clone é um espelho só do Batedor; a fonte de uma tag sai
// por `git archive` (nunca checkout); argumentos vindos de fora são validados antes de chegar ao git.
package fonte

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"batedor/internal/mapa"
)

type Repo struct {
	Dir string // clone espelho (bare)
}

var (
	refValida     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/+-]{0,120}$`)
	caminhoValido = regexp.MustCompile(`^[A-Za-z0-9_.][A-Za-z0-9_./+-]{0,250}$`)
)

func ValidarRef(r string) error {
	if !refValida.MatchString(r) || strings.Contains(r, "..") || strings.HasSuffix(r, ".lock") {
		return fmt.Errorf("referência git inválida: %q", r)
	}
	return nil
}

func validarCaminho(c string) error {
	if c == "" {
		return nil
	}
	if !caminhoValido.MatchString(c) || strings.Contains(c, "..") {
		return fmt.Errorf("caminho inválido: %q", c)
	}
	return nil
}

// git roda um comando git sem shell, com prazo e ambiente mínimo (sem credenciais, sem prompt).
func git(ctx context.Context, dir string, prazo time.Duration, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, prazo)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = []string{"PATH=/usr/local/bin:/usr/bin:/bin", "HOME=/tmp", "GIT_TERMINAL_PROMPT=0",
		"GIT_CONFIG_NOSYSTEM=1", "GIT_ASKPASS=/bin/false", "LC_ALL=C"}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if len(msg) > 400 {
			msg = msg[len(msg)-400:]
		}
		return out.Bytes(), fmt.Errorf("git %s: %v: %s", args[0], err, msg)
	}
	return out.Bytes(), nil
}

func linhas(b []byte) []string {
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		if l = strings.TrimRight(l, "\r"); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// Clonar cria o espelho se ainda não existe. `url` vem do manifesto (https, já validada).
func Clonar(ctx context.Context, url, dir string) (*Repo, error) {
	if _, err := os.Stat(filepath.Join(dir, "HEAD")); err == nil {
		return &Repo{Dir: dir}, nil
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o750); err != nil {
		return nil, err
	}
	tmp := dir + ".clonando"
	_ = os.RemoveAll(tmp)
	// --bare e não --mirror: o --mirror traz refs/* inteiro, e no GitHub isso inclui milhares de
	// refs/pull/* (código de PRs de terceiros, que não é do alvo e só pesa).
	if _, err := git(ctx, "", 2*time.Hour, "clone", "--bare", "--quiet", "--", url, tmp); err != nil {
		_ = os.RemoveAll(tmp)
		return nil, err
	}
	if _, err := git(ctx, tmp, time.Minute, "config", "remote.origin.fetch", refRamos); err != nil {
		_ = os.RemoveAll(tmp)
		return nil, err
	}
	if err := os.Rename(tmp, dir); err != nil {
		return nil, err
	}
	return &Repo{Dir: dir}, nil
}

const (
	refRamos = "+refs/heads/*:refs/heads/*"
	refTags  = "refs/tags/*:refs/tags/*" // sem +: tag que mudou no upstream não sobrescreve a local
)

// BuscarTags traz tags novas do remoto (sem apagar nada local).
func (r *Repo) BuscarTags(ctx context.Context) error {
	// Refspec explícito: vale também para espelhos antigos feitos com --mirror (+refs/*:refs/*).
	_, err := git(ctx, r.Dir, 15*time.Minute, "-c", "fetch.prune=false", "fetch", "--quiet", "origin", refRamos, refTags)
	return err
}

// TagsRemotas lista as tags do remoto sem baixar nada.
func (r *Repo) TagsRemotas(ctx context.Context) ([]string, error) {
	out, err := git(ctx, r.Dir, time.Minute, "ls-remote", "--tags", "--refs", "origin")
	if err != nil {
		return nil, err
	}
	var tags []string
	for _, l := range linhas(out) {
		if i := strings.Index(l, "refs/tags/"); i >= 0 {
			tags = append(tags, l[i+len("refs/tags/"):])
		}
	}
	return tags, nil
}

func (r *Repo) Tags(ctx context.Context) ([]string, error) {
	out, err := git(ctx, r.Dir, time.Minute, "tag", "--list")
	if err != nil {
		return nil, err
	}
	return linhas(out), nil
}

func (r *Repo) Existe(ctx context.Context, ref string) bool {
	if ValidarRef(ref) != nil {
		return false
	}
	_, err := git(ctx, r.Dir, 30*time.Second, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
	return err == nil
}

// Arvores: componentes (subpastas diretas de `raiz` na tag, mais cada pasta avulsa inteira) com
// seus arquivos, para a partição. Avulsa que não existe na tag é pulada.
func (r *Repo) Arvores(ctx context.Context, tag, raiz string, avulsas ...string) ([]mapa.ArvoreDaParte, error) {
	if err := ValidarRef(tag); err != nil {
		return nil, err
	}
	if err := validarCaminho(raiz); err != nil {
		return nil, err
	}
	out, err := git(ctx, r.Dir, time.Minute, "ls-tree", "-d", "--name-only", tag+":"+raiz)
	if err != nil {
		return nil, err
	}
	var arv []mapa.ArvoreDaParte
	pastas := map[string]bool{}
	for _, l := range linhas(out) {
		pastas[l] = true
	}
	// Arquivos direto na raiz (lib/http.js com raiz "lib") viram uma parte com o nome da raiz.
	if raiz != "" {
		todos, err := git(ctx, r.Dir, time.Minute, "ls-tree", "--name-only", tag+":"+raiz)
		if err != nil {
			return nil, err
		}
		var soltos []string
		for _, l := range linhas(todos) {
			if !pastas[l] {
				soltos = append(soltos, l)
			}
		}
		nome := raiz[strings.LastIndex(raiz, "/")+1:]
		if len(soltos) > 0 && !pastas[nome] {
			arv = append(arv, mapa.ArvoreDaParte{Nome: nome, Arquivos: soltos, Caminho: raiz, Soltos: true})
		}
	}
	for _, l := range linhas(out) {
		nome := l[strings.LastIndex(strings.TrimRight(l, "/"), "/")+1:]
		sub := nome
		if raiz != "" {
			sub = raiz + "/" + nome
		}
		arqs, err := git(ctx, r.Dir, time.Minute, "ls-tree", "-r", "--name-only", tag+":"+sub)
		if err != nil {
			return nil, err
		}
		arv = append(arv, mapa.ArvoreDaParte{Nome: nome, Arquivos: linhas(arqs)})
	}
	for _, a := range avulsas {
		if err := validarCaminho(a); err != nil || a == "" {
			return nil, fmt.Errorf("parte avulsa inválida %q", a)
		}
		arqs, err := git(ctx, r.Dir, time.Minute, "ls-tree", "-r", "--name-only", tag+":"+a)
		if err != nil {
			continue
		}
		arv = append(arv, mapa.ArvoreDaParte{Nome: a[strings.LastIndex(a, "/")+1:], Arquivos: linhas(arqs), Caminho: a})
	}
	return arv, nil
}

// Extrair grava em `destino` os `caminhos` da tag, via `git archive`. Recusa entrada com caminho
// absoluto, "..", link ou tipo especial: a árvore é de terceiro.
func (r *Repo) Extrair(ctx context.Context, tag string, caminhos []string, destino string) (int, error) {
	if err := ValidarRef(tag); err != nil {
		return 0, err
	}
	args := []string{"archive", "--format=tar", tag, "--"}
	for _, c := range caminhos {
		if err := validarCaminho(c); err != nil {
			return 0, err
		}
		args = append(args, c)
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = r.Dir
	cmd.Env = []string{"PATH=/usr/local/bin:/usr/bin:/bin", "HOME=/tmp", "GIT_CONFIG_NOSYSTEM=1", "LC_ALL=C"}
	var errb bytes.Buffer
	cmd.Stderr = &errb
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return 0, err
	}
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	n, errTar := extrairTar(pipe, destino)
	_, _ = io.Copy(io.Discard, pipe)
	errCmd := cmd.Wait()
	if errCmd != nil {
		return n, fmt.Errorf("git archive %s: %v: %s", tag, errCmd, strings.TrimSpace(errb.String()))
	}
	return n, errTar
}

func extrairTar(r io.Reader, destino string) (int, error) {
	if err := os.MkdirAll(destino, 0o750); err != nil {
		return 0, err
	}
	base, err := filepath.Abs(destino)
	if err != nil {
		return 0, err
	}
	tr := tar.NewReader(r)
	n := 0
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return n, nil
		}
		if err != nil {
			return n, err
		}
		nome := filepath.Clean(filepath.FromSlash(h.Name))
		if filepath.IsAbs(nome) || nome == ".." || strings.HasPrefix(nome, ".."+string(filepath.Separator)) {
			return n, fmt.Errorf("entrada insegura no arquivo da tag: %q", h.Name)
		}
		alvo := filepath.Join(base, nome)
		if !strings.HasPrefix(alvo, base+string(filepath.Separator)) && alvo != base {
			return n, fmt.Errorf("entrada fora do destino: %q", h.Name)
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(alvo, 0o750); err != nil {
				return n, err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(alvo), 0o750); err != nil {
				return n, err
			}
			// o bit de execução da tag vem junto: um alvo que se compila (php-src: buildconf,
			// build/shtool) roda scripts dele mesmo.
			modo := os.FileMode(0o640)
			if h.Mode&0o111 != 0 {
				modo = 0o750
			}
			f, err := os.OpenFile(alvo, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, modo)
			if err != nil {
				return n, err
			}
			if _, err := io.Copy(f, io.LimitReader(tr, 256<<20)); err != nil {
				f.Close()
				return n, err
			}
			if err := f.Close(); err != nil {
				return n, err
			}
			n++
		case tar.TypeXGlobalHeader:
		default:
			// links e especiais ficam de fora: o acoplador nunca vê nada que aponte para fora
		}
	}
}

// Para o corpus (etapa 0): consultas só de leitura.

func (r *Repo) TagAnterior(ctx context.Context, tag string) (string, error) {
	if err := ValidarRef(tag); err != nil {
		return "", err
	}
	out, err := git(ctx, r.Dir, time.Minute, "describe", "--tags", "--abbrev=0", tag+"^")
	return strings.TrimSpace(string(out)), err
}

func (r *Repo) ArquivosDoDiff(ctx context.Context, de, ate string) ([]string, error) {
	if ValidarRef(de) != nil || ValidarRef(ate) != nil {
		return nil, fmt.Errorf("referência inválida")
	}
	out, err := git(ctx, r.Dir, 2*time.Minute, "diff", "--name-only", de+".."+ate)
	return linhas(out), err
}

type Commit struct {
	Sha     string
	Assunto string
}

func (r *Repo) Commits(ctx context.Context, de, ate string) ([]Commit, error) {
	if ValidarRef(de) != nil || ValidarRef(ate) != nil {
		return nil, fmt.Errorf("referência inválida")
	}
	out, err := git(ctx, r.Dir, 2*time.Minute, "log", "--format=%H\t%s", de+".."+ate)
	if err != nil {
		return nil, err
	}
	var cs []Commit
	for _, l := range linhas(out) {
		sha, assunto, ok := strings.Cut(l, "\t")
		if ok {
			cs = append(cs, Commit{sha, assunto})
		}
	}
	return cs, nil
}

func (r *Repo) ArquivosDoCommit(ctx context.Context, sha string) ([]string, error) {
	if ValidarRef(sha) != nil {
		return nil, fmt.Errorf("sha inválido")
	}
	out, err := git(ctx, r.Dir, time.Minute, "show", "--name-only", "--format=", sha)
	return linhas(out), err
}

func (r *Repo) Diff(ctx context.Context, de, ate, arquivo string) (string, error) {
	if ValidarRef(de) != nil || ValidarRef(ate) != nil || validarCaminho(arquivo) != nil {
		return "", fmt.Errorf("argumento inválido")
	}
	out, err := git(ctx, r.Dir, time.Minute, "diff", de+".."+ate, "--", arquivo)
	return string(out), err
}

// Para a etapa 8 (portão 1, ineditismo): consultas só de leitura no espelho.

// CommitDe devolve o commit de uma referência (tag, ramo, HEAD).
func (r *Repo) CommitDe(ctx context.Context, ref string) (string, error) {
	if ref != "HEAD" && ValidarRef(ref) != nil {
		return "", fmt.Errorf("referência inválida")
	}
	out, err := git(ctx, r.Dir, time.Minute, "rev-list", "-n", "1", ref)
	return strings.TrimSpace(string(out)), err
}

// CommitDatado: commit com data curta (o que o laudo mostra).
type CommitDatado struct {
	Sha     string `json:"commit"`
	Data    string `json:"data"`
	Assunto string `json:"assunto"`
}

// CommitsAposNoArquivo: commits que NÃO estão na tag e tocam o arquivo, nos ramos que contêm a
// tag (a linha de desenvolvimento dela e as que vieram depois) — a correção silenciosa.
func (r *Repo) CommitsAposNoArquivo(ctx context.Context, tag, arquivo string) ([]CommitDatado, []string, error) {
	if ValidarRef(tag) != nil || validarCaminho(arquivo) != nil || arquivo == "" {
		return nil, nil, fmt.Errorf("argumento inválido")
	}
	out, err := git(ctx, r.Dir, time.Minute, "for-each-ref", "--contains", tag, "--format=%(refname)", "refs/heads")
	if err != nil {
		return nil, nil, err
	}
	ramos := linhas(out)
	if len(ramos) == 0 {
		return nil, nil, nil
	}
	args := append([]string{"log", "--format=%H%x09%ad%x09%s", "--date=short", "--max-count=200"}, ramos...)
	args = append(args, "^"+tag, "--", arquivo)
	out, err = git(ctx, r.Dir, 2*time.Minute, args...)
	if err != nil {
		return nil, ramos, err
	}
	var cs []CommitDatado
	for _, l := range linhas(out) {
		p := strings.SplitN(l, "\t", 3)
		if len(p) == 3 {
			cs = append(cs, CommitDatado{Sha: p[0], Data: p[1], Assunto: p[2]})
		}
	}
	return cs, ramos, nil
}

// Mostrar devolve um arquivo numa referência (até 4 MiB). Arquivo ausente = erro.
func (r *Repo) Mostrar(ctx context.Context, ref, caminho string) (string, error) {
	if (ref != "HEAD" && ValidarRef(ref) != nil) || validarCaminho(caminho) != nil || caminho == "" {
		return "", fmt.Errorf("argumento inválido")
	}
	out, err := git(ctx, r.Dir, time.Minute, "show", ref+":"+caminho)
	if err != nil {
		return "", err
	}
	if len(out) > 4<<20 {
		out = out[:4<<20]
	}
	return string(out), nil
}

// HeadRemoto: o HEAD do upstream, sem baixar nada (vazio se não deu para consultar).
func (r *Repo) HeadRemoto(ctx context.Context) string {
	out, err := git(ctx, r.Dir, time.Minute, "ls-remote", "origin", "HEAD")
	if err != nil {
		return ""
	}
	l := linhas(out)
	if len(l) == 0 {
		return ""
	}
	sha, _, _ := strings.Cut(l[0], "\t")
	return strings.TrimSpace(sha)
}

// ContarApos: commits entre a tag e o HEAD do espelho.
func (r *Repo) ContarApos(ctx context.Context, tag string) string {
	if ValidarRef(tag) != nil {
		return "?"
	}
	out, err := git(ctx, r.Dir, time.Minute, "rev-list", "--count", tag+"..HEAD")
	if err != nil {
		return "?"
	}
	return strings.TrimSpace(string(out))
}
