//go:build nogui

package gui

import (
	"errors"

	"github.com/samzong/prompts/internal/store"
)

func Run(*store.Store, string) error {
	return errors.New("desktop GUI disabled in nogui build; use 'prompts web' or CLI subcommands")
}
