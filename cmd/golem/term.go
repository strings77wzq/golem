package main

import (
	"io"
	"os"
	"sync"

	"github.com/mattn/go-isatty"
)

var (
	isInputTTY = sync.OnceValue(func() bool {
		return isatty.IsTerminal(os.Stdin.Fd()) || isatty.IsCygwinTerminal(os.Stdin.Fd())
	})

	isOutputTTY = sync.OnceValue(func() bool {
		return isatty.IsTerminal(os.Stdout.Fd()) || isatty.IsCygwinTerminal(os.Stdout.Fd())
	})
)

func isPiped() bool {
	return !isInputTTY() || !isOutputTTY()
}

func readStdin() (string, error) {
	if isInputTTY() {
		return "", nil
	}
	data, err := io.ReadAll(os.Stdin)
	if err != nil {
		return "", err
	}
	return string(data), nil
}
