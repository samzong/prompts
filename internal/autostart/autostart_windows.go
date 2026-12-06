//go:build windows

package autostart

import (
	"os"
	"os/exec"
)

const runKey = `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`

func Set(enabled bool) error {
	if !enabled {
		_ = exec.Command("reg", "delete", runKey, "/v", "Prompts", "/f").Run()
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return exec.Command("reg", "add", runKey, "/v", "Prompts", "/t", "REG_SZ", "/d", `"`+exe+`"`, "/f").Run()
}
