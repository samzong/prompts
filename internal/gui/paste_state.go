package gui

import "sync"

type clipboardGuard struct {
	mu             sync.Mutex
	seq            uint64
	pendingRestore bool
	savedClip      string
	activeText     string
}

func (g *clipboardGuard) begin(curClip string, hasCur bool, newText string) uint64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.seq++
	continuing := g.pendingRestore && hasCur && curClip == g.activeText
	if !continuing {
		if hasCur && curClip != newText {
			g.savedClip = curClip
			g.pendingRestore = true
		} else {
			g.savedClip = ""
			g.pendingRestore = false
		}
	} else if g.savedClip == newText {
		g.savedClip = ""
		g.pendingRestore = false
	}
	g.activeText = newText
	return g.seq
}

func (g *clipboardGuard) cancel(seq uint64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.seq == seq {
		g.pendingRestore = false
		g.savedClip = ""
		g.activeText = ""
	}
}

func (g *clipboardGuard) invalidate() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.seq++
	g.pendingRestore = false
	g.savedClip = ""
	g.activeText = ""
}

func (g *clipboardGuard) isCurrent(seq uint64) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.seq == seq
}

func (g *clipboardGuard) takeRestore(seq uint64, curClip string, ok bool, expectedText string) (string, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.seq != seq || !g.pendingRestore {
		return "", false
	}
	saved := g.savedClip
	g.pendingRestore = false
	g.savedClip = ""
	g.activeText = ""
	if !ok || curClip != expectedText || saved == expectedText {
		return "", false
	}
	return saved, true
}
