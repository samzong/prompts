//go:build !darwin && !nogui

package gui

func axTrusted(bool) bool { return false }
func rememberFrontApp()   {}
func clearFrontApp()      {}
func restoreFrontApp() bool { return false }
func sendCmdV()           {}
