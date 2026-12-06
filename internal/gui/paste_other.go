//go:build !darwin && !nogui

package gui

func axTrusted(bool) bool { return false }
func rememberFrontApp()   {}
func restoreFrontApp()    {}
func sendCmdV()           {}
