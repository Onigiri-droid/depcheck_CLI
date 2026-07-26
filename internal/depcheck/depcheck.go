// Package depcheck умеет клонировать Git-репозиторий и с помощью
// стандартной команды `go list` получать данные о его Go-модуле:
// путь модуля, версию Go из go.mod и список зависимостей, для
// которых доступны более новые версии.
package depcheck

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// ModuleInfo описывает основной (анализируемый) модуль репозитория.
type ModuleInfo struct {
	Path      string // путь модуля, как указан в go.mod (директива module)
	GoVersion string // версия Go из директивы go в go.mod
}

// Update описывает одну зависимость, для которой доступно обновление.
type Update struct {
	Path      string // путь модуля-зависимости
	Current   string // текущая используемая версия
	Available string // доступная более новая версия
}

// goListModule — структура одной записи из вывода `go list -m -json`.
// Используются только интересующие нас поля; остальные поля JSON
// (Dir, GoMod, Query и т.д.) игнорируются декодером автоматически.
type goListModule struct {
	Path      string
	Version   string
	Main      bool
	GoVersion string
	Update    *struct {
		Version string
	}
}

// CloneRepo клонирует репозиторий (URL по http(s)/ssh или локальный
// путь — оба варианта поддерживает сам git) в новую временную папку
// и возвращает путь к ней и функцию очистки, которую нужно вызвать
// после использования (обычно через defer).
func CloneRepo(ctx context.Context, repoAddr string) (dir string, cleanup func(), err error) {
	tmpDir, err := os.MkdirTemp("", "depcheck-repo-*")
	if err != nil {
		return "", nil, fmt.Errorf("не удалось создать временную папку: %w", err)
	}
	cleanup = func() { _ = os.RemoveAll(tmpDir) }

	// --depth 1: нам нужно только текущее состояние репозитория
	// (go.mod и исходники), полная история не требуется.
	cmd := exec.CommandContext(ctx, "git", "clone", "--depth", "1", repoAddr, tmpDir)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		cleanup()
		return "", nil, fmt.Errorf("не удалось клонировать репозиторий %q: %w (%s)", repoAddr, err, stderr.String())
	}

	if _, err := os.Stat(filepath.Join(tmpDir, "go.mod")); err != nil {
		cleanup()
		return "", nil, errors.New("в корне репозитория не найден go.mod (это не Go-модуль или go.mod лежит в подпапке)")
	}

	return tmpDir, cleanup, nil
}

// runGoList запускает `go list <args...>` в указанной директории
// и возвращает stdout.
func runGoList(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "go", append([]string{"list"}, args...)...)
	cmd.Dir = dir

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("go list %v завершился с ошибкой: %w (%s)", args, err, stderr.String())
	}

	return stdout.Bytes(), nil
}

// decodeModules декодирует поток из нескольких JSON-объектов,
// которые печатает `go list -json` (не единый массив, а объекты подряд).
func decodeModules(data []byte) ([]goListModule, error) {
	dec := json.NewDecoder(bytes.NewReader(data))

	var modules []goListModule
	for {
		var m goListModule
		if err := dec.Decode(&m); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, fmt.Errorf("не удалось разобрать вывод go list: %w", err)
		}
		modules = append(modules, m)
	}

	return modules, nil
}

// GetModuleInfo возвращает путь модуля и версию Go из go.mod в dir.
// Для этого используется только локальный go.mod, сетевой доступ
// не требуется.
func GetModuleInfo(ctx context.Context, dir string) (ModuleInfo, error) {
	out, err := runGoList(ctx, dir, "-m", "-json")
	if err != nil {
		return ModuleInfo{}, err
	}

	modules, err := decodeModules(out)
	if err != nil {
		return ModuleInfo{}, err
	}
	if len(modules) == 0 {
		return ModuleInfo{}, errors.New("go list не вернул информацию о модуле")
	}

	m := modules[0]
	return ModuleInfo{Path: m.Path, GoVersion: m.GoVersion}, nil
}

// GetAvailableUpdates обходит все зависимости модуля в dir и
// возвращает те, для которых `go list -u` нашёл более новую версию.
// Требует сетевого доступа к настроенному GOPROXY.
func GetAvailableUpdates(ctx context.Context, dir string) ([]Update, error) {
	out, err := runGoList(ctx, dir, "-m", "-u", "-json", "all")
	if err != nil {
		return nil, err
	}

	modules, err := decodeModules(out)
	if err != nil {
		return nil, err
	}

	var updates []Update
	for _, m := range modules {
		if m.Main || m.Update == nil {
			continue
		}
		updates = append(updates, Update{
			Path:      m.Path,
			Current:   m.Version,
			Available: m.Update.Version,
		})
	}

	return updates, nil
}

// Analyze — основная точка входа пакета: клонирует репозиторий,
// собирает информацию о модуле и список доступных обновлений.
func Analyze(ctx context.Context, repoAddr string) (ModuleInfo, []Update, error) {
	dir, cleanup, err := CloneRepo(ctx, repoAddr)
	if err != nil {
		return ModuleInfo{}, nil, err
	}
	defer cleanup()

	info, err := GetModuleInfo(ctx, dir)
	if err != nil {
		return ModuleInfo{}, nil, err
	}

	updates, err := GetAvailableUpdates(ctx, dir)
	if err != nil {
		return ModuleInfo{}, nil, err
	}

	return info, updates, nil
}

// DefaultTimeout — таймаут по умолчанию на всю операцию (клонирование
// + сетевые запросы go list к прокси модулей).
const DefaultTimeout = 3 * time.Minute
