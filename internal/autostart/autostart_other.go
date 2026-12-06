//go:build !darwin && !windows

package autostart

func Set(bool) error { return nil }
