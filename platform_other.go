//go:build !windows

package main

import (
	"errors"
	"fmt"
)

// На других ОС разрешены только демонстрация и тесты. Изменений сети нет.
const windowsHost = false

var notWindows = errors.New("Эта функция доступна в Windows")

func readPaths(game string) (link, [4]adapter) { return link{}, [4]adapter{} }
func probe(source, target string) int          { return missing }
func executables() []string                    { return []string{} }
func elevate(port, key string) error           { return notWindows }
func openPanel(url string) error               { return notWindows }
func showError(text string)                    { fmt.Println(text) }
func shell(src string, env []string) error     { return notWindows }
