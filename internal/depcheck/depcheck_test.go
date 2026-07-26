package depcheck

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestDecodeModules(t *testing.T) {
	input := []byte(`{
	"Path": "example.com/main",
	"Main": true,
	"GoVersion": "1.22"
}
{
	"Path": "example.com/dep",
	"Version": "v1.0.0",
	"Update": {
		"Version": "v1.2.0"
	}
}
{
	"Path": "example.com/dep2",
	"Version": "v2.0.0"
}
`)

	modules, err := decodeModules(input)
	if err != nil {
		t.Fatalf("decodeModules() вернул ошибку: %v", err)
	}
	if len(modules) != 3 {
		t.Fatalf("len(modules) = %d, ожидалось 3", len(modules))
	}

	if !modules[0].Main || modules[0].GoVersion != "1.22" {
		t.Fatalf("modules[0] = %+v, ожидался главный модуль с GoVersion 1.22", modules[0])
	}

	if modules[1].Update == nil || modules[1].Update.Version != "v1.2.0" {
		t.Fatalf("modules[1].Update = %+v, ожидалась версия v1.2.0", modules[1].Update)
	}

	if modules[2].Update != nil {
		t.Fatalf("modules[2].Update = %+v, обновлений быть не должно", modules[2].Update)
	}
}

func TestDecodeModulesEmpty(t *testing.T) {
	modules, err := decodeModules([]byte(""))
	if err != nil {
		t.Fatalf("decodeModules() вернул ошибку на пустом вводе: %v", err)
	}
	if len(modules) != 0 {
		t.Fatalf("len(modules) = %d, ожидалось 0", len(modules))
	}
}

// newTestRepo создаёт локальный git-репозиторий с go.mod и одним файлом,
// пригодный для клонирования через CloneRepo без обращения к сети.
func newTestRepo(t *testing.T, goMod string) string {
	t.Helper()

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatalf("не удалось записать go.mod: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatalf("не удалось записать main.go: %v", err)
	}

	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@test.com",
			"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@test.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}

	run("init", "-q")
	run("add", "-A")
	run("commit", "-q", "-m", "init")

	return dir
}

func TestCloneRepoAndGetModuleInfo(t *testing.T) {
	repo := newTestRepo(t, "module example.com/uptodate\n\ngo 1.22\n")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	dir, cleanup, err := CloneRepo(ctx, repo)
	if err != nil {
		t.Fatalf("CloneRepo() вернул ошибку: %v", err)
	}
	defer cleanup()

	info, err := GetModuleInfo(ctx, dir)
	if err != nil {
		t.Fatalf("GetModuleInfo() вернул ошибку: %v", err)
	}
	if info.Path != "example.com/uptodate" {
		t.Fatalf("info.Path = %q, ожидалось example.com/uptodate", info.Path)
	}
	if info.GoVersion != "1.22" {
		t.Fatalf("info.GoVersion = %q, ожидалось 1.22", info.GoVersion)
	}
}

func TestCloneRepoWithoutGoMod(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@test.com",
			"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@test.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "f.txt"), []byte("hi\n"), 0o644); err != nil {
		t.Fatalf("не удалось записать файл: %v", err)
	}
	run("init", "-q")
	run("add", "-A")
	run("commit", "-q", "-m", "init")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if _, _, err := CloneRepo(ctx, dir); err == nil {
		t.Fatal("CloneRepo() должен был вернуть ошибку для репозитория без go.mod")
	}
}

func TestCloneRepoInvalidSource(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if _, _, err := CloneRepo(ctx, "/no/such/path/on/disk"); err == nil {
		t.Fatal("CloneRepo() должен был вернуть ошибку для несуществующего пути")
	}
}
