package fonte

import (
	"archive/tar"
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func tarCom(t *testing.T, entradas ...*tar.Header) *bytes.Buffer {
	t.Helper()
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	for _, h := range entradas {
		if h.Typeflag == tar.TypeReg {
			h.Size = 2
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			tw.Write([]byte("ok"))
		}
	}
	tw.Close()
	return &b
}

func TestExtrairTarRecusaFugaEIgnoraLinks(t *testing.T) {
	for _, nome := range []string{"../fora.php", "/etc/x", "a/../../fora"} {
		dst := t.TempDir()
		if _, err := extrairTar(tarCom(t, &tar.Header{Name: nome, Typeflag: tar.TypeReg, Mode: 0o644}), dst); err == nil {
			t.Errorf("%q: aceitou entrada insegura", nome)
		}
	}
	dst := t.TempDir()
	n, err := extrairTar(tarCom(t,
		&tar.Header{Name: "src/", Typeflag: tar.TypeDir, Mode: 0o755},
		&tar.Header{Name: "src/link", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"},
		&tar.Header{Name: "src/duro", Typeflag: tar.TypeLink, Linkname: "src/a.php"},
		&tar.Header{Name: "src/a.php", Typeflag: tar.TypeReg, Mode: 0o644},
	), dst)
	if err != nil || n != 1 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	for _, l := range []string{"src/link", "src/duro"} {
		if _, err := os.Lstat(filepath.Join(dst, l)); !os.IsNotExist(err) {
			t.Errorf("%s foi criado", l)
		}
	}
}

func TestValidarRef(t *testing.T) {
	for r, ok := range map[string]bool{"v13.37.0": true, "php-8.4.1": true, "-x": false, "a..b": false, "": false, "a b": false, "--upload-pack=x": false} {
		if (ValidarRef(r) == nil) != ok {
			t.Errorf("%q: esperado %v", r, ok)
		}
	}
}

func TestRepositorioLocal(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("sem git")
	}
	ctx := context.Background()
	orig := t.TempDir()
	rodar := func(args ...string) {
		t.Helper()
		c := exec.Command("git", args...)
		c.Dir = orig
		c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t", "HOME="+orig)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	rodar("init", "-q", "-b", "main")
	for _, f := range []string{"src/A/um.php", "src/A/dois.php", "src/B/tres.php", "fora/x.php"} {
		os.MkdirAll(filepath.Join(orig, filepath.Dir(f)), 0o755)
		os.WriteFile(filepath.Join(orig, f), []byte("<?php\n"), 0o644)
	}
	os.Symlink("/etc/passwd", filepath.Join(orig, "src/A/link.php"))
	rodar("add", "-A")
	rodar("commit", "-q", "-m", "um")
	rodar("tag", "v1.0.0")
	os.WriteFile(filepath.Join(orig, "src/B/tres.php"), []byte("<?php // corrigido\n"), 0o644)
	rodar("commit", "-q", "-am", "fix")
	rodar("tag", "v1.0.1")

	dir := filepath.Join(t.TempDir(), "espelho.git")
	repo, err := Clonar(ctx, orig, dir)
	if err != nil {
		t.Fatal(err)
	}
	tags, err := repo.Tags(ctx)
	if err != nil || len(tags) != 2 {
		t.Fatalf("tags %v %v", tags, err)
	}
	if !repo.Existe(ctx, "v1.0.0") || repo.Existe(ctx, "v9.9.9") {
		t.Fatal("Existe errado")
	}
	dst := t.TempDir()
	n, err := repo.Extrair(ctx, "v1.0.0", []string{"src"}, dst)
	if err != nil || n != 3 {
		t.Fatalf("extraiu %d: %v", n, err)
	}
	if _, err := os.Stat(filepath.Join(dst, "fora")); !os.IsNotExist(err) {
		t.Error("extraiu fora dos caminhos pedidos")
	}
	if _, err := os.Lstat(filepath.Join(dst, "src/A/link.php")); !os.IsNotExist(err) {
		t.Error("link simbólico extraído")
	}
	arv, err := repo.Arvores(ctx, "v1.0.0", "src")
	if err != nil || len(arv) != 2 {
		t.Fatalf("árvores %+v %v", arv, err)
	}
	// pasta avulsa (fora da raiz) vira uma parte inteira; avulsa que não existe é pulada
	arv, err = repo.Arvores(ctx, "v1.0.0", "src", "fora", "nao/existe")
	if err != nil || len(arv) != 3 || arv[2].Nome != "fora" || arv[2].Caminho != "fora" || len(arv[2].Arquivos) == 0 {
		t.Fatalf("árvores com avulsa %+v %v", arv, err)
	}
	// arquivos direto na raiz viram a parte "Soltos", com o nome da raiz
	arv, err = repo.Arvores(ctx, "v1.0.0", "src/A")
	if err != nil || len(arv) != 1 || arv[0].Nome != "A" || !arv[0].Soltos || arv[0].Caminho != "src/A" || len(arv[0].Arquivos) < 2 {
		t.Fatalf("árvores com soltos %+v %v", arv, err)
	}
	if _, err := repo.Arvores(ctx, "v1.0.0", "src", "../x"); err == nil {
		t.Fatal("avulsa com .. devia ser recusada")
	}
	ant, err := repo.TagAnterior(ctx, "v1.0.1")
	if err != nil || ant != "v1.0.0" {
		t.Fatalf("anterior %q %v", ant, err)
	}
	arqs, err := repo.ArquivosDoDiff(ctx, "v1.0.0", "v1.0.1")
	if err != nil || len(arqs) != 1 || arqs[0] != "src/B/tres.php" {
		t.Fatalf("diff %v %v", arqs, err)
	}

	// Atualização: commit e tag novos no upstream chegam; refs que não são ramo nem tag, não.
	os.WriteFile(filepath.Join(orig, "src/A/um.php"), []byte("<?php // sanitize\n"), 0o644)
	rodar("commit", "-q", "-am", "Sanitize um")
	rodar("tag", "v1.0.2")
	rodar("update-ref", "refs/pull/1/head", "HEAD~1")
	if err := repo.BuscarTags(ctx); err != nil {
		t.Fatal(err)
	}
	if !repo.Existe(ctx, "v1.0.2") {
		t.Fatal("tag nova não chegou")
	}
	cs, _, err := repo.CommitsAposNoArquivo(ctx, "v1.0.1", "src/A/um.php")
	if err != nil || len(cs) != 1 || cs[0].Assunto != "Sanitize um" {
		t.Fatalf("commits após %+v %v", cs, err)
	}
	if out, _ := git(ctx, repo.Dir, time.Minute, "for-each-ref", "refs/pull"); len(out) != 0 {
		t.Fatalf("espelho trouxe refs/pull: %s", out)
	}
}

func TestExtrairTarGuardaBitDeExecucao(t *testing.T) {
	dst := t.TempDir()
	if _, err := extrairTar(tarCom(t,
		&tar.Header{Name: "buildconf", Typeflag: tar.TypeReg, Mode: 0o755},
		&tar.Header{Name: "a.c", Typeflag: tar.TypeReg, Mode: 0o644},
	), dst); err != nil {
		t.Fatal(err)
	}
	for nome, quer := range map[string]os.FileMode{"buildconf": 0o750, "a.c": 0o640} {
		st, err := os.Stat(filepath.Join(dst, nome))
		if err != nil || st.Mode().Perm() != quer {
			t.Errorf("%s: modo %v (err %v), esperado %v", nome, st.Mode().Perm(), err, quer)
		}
	}
}
