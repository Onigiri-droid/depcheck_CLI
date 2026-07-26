// Command depcheck — CLI, которая для указанного Git-репозитория
// выводит данные о его Go-модуле и список зависимостей, доступных
// для обновления.
//
// Входные данные: адрес Git-репозитория одним аргументом командной
// строки — это может быть http(s)/ssh URL (например,
// https://github.com/user/repo.git) или локальный путь к git-репозиторию.
//
// Результат: путь модуля (директива module из go.mod), версия Go
// (директива go из go.mod) и список зависимостей с текущей и доступной
// более новой версией — либо сообщение, что обновлений нет.
package main

import (
	"context"
	"fmt"
	"os"

	"depcheck/internal/depcheck"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "ошибка:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) != 1 || args[0] == "-h" || args[0] == "--help" {
		fmt.Println("Использование: depcheck <адрес Git-репозитория>")
		fmt.Println()
		fmt.Println("Пример:")
		fmt.Println("  depcheck https://github.com/user/repo.git")
		fmt.Println()
		fmt.Println("Выводит путь модуля, версию Go и список зависимостей,")
		fmt.Println("доступных для обновления.")
		if len(args) != 1 {
			return fmt.Errorf("нужно передать ровно один аргумент — адрес репозитория")
		}
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), depcheck.DefaultTimeout)
	defer cancel()

	info, updates, err := depcheck.Analyze(ctx, args[0])
	if err != nil {
		return err
	}

	fmt.Printf("Модуль: %s\n", info.Path)
	fmt.Printf("Версия Go: %s\n", valueOrDash(info.GoVersion))
	fmt.Println()

	if len(updates) == 0 {
		fmt.Println("Доступных обновлений зависимостей не найдено.")
		return nil
	}

	fmt.Println("Доступные обновления зависимостей:")
	for _, u := range updates {
		fmt.Printf("  %s: %s -> %s\n", u.Path, u.Current, u.Available)
	}

	return nil
}

func valueOrDash(s string) string {
	if s == "" {
		return "не указана в go.mod"
	}
	return s
}
