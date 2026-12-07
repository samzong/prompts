package gui

import (
	"math/rand"
	"testing"
)

func TestPickActiveScreenAndDisconnectCentering(t *testing.T) {
	laptop := screenBounds{
		frame:   rect{x: 0, y: 0, w: 1512, h: 982},
		visible: rect{x: 0, y: 0, w: 1512, h: 944},
	}
	external := screenBounds{
		frame:   rect{x: 1512, y: -200, w: 2560, h: 1440},
		visible: rect{x: 1512, y: -140, w: 2560, h: 1355},
	}

	gotExternal := pickActiveScreen([]screenBounds{laptop, external}, 2600, 400, laptop)
	if gotExternal != external {
		t.Fatalf("expected external screen, got %+v", gotExternal)
	}
	gotSharedBorder := pickActiveScreen([]screenBounds{laptop, external}, 1512, 400, laptop)
	if gotSharedBorder != external {
		t.Fatalf("expected right-hand screen on shared border, got %+v", gotSharedBorder)
	}
	frameExt := computePickerFrame(gotExternal.workArea())
	wantExt := rect{x: 2502, y: 337, w: 580, h: 400}
	if frameExt != wantExt {
		t.Fatalf("external frame = %+v, want %+v", frameExt, wantExt)
	}

	gotAfterDisconnect := pickActiveScreen([]screenBounds{laptop}, 2600, 400, laptop)
	if gotAfterDisconnect != laptop {
		t.Fatalf("expected laptop screen after disconnect, got %+v", gotAfterDisconnect)
	}
	frameLaptop := computePickerFrame(gotAfterDisconnect.workArea())
	wantLaptop := rect{x: 466, y: 272, w: 580, h: 400}
	if frameLaptop != wantLaptop {
		t.Fatalf("laptop frame = %+v, want %+v", frameLaptop, wantLaptop)
	}
}

func TestPickActiveScreenNegativeCoordsAndEdgeMouse(t *testing.T) {
	leftDisplay := screenBounds{
		frame:   rect{x: -2560, y: 0, w: 2560, h: 1440},
		visible: rect{x: -2560, y: 0, w: 2560, h: 1415},
	}
	mainDisplay := screenBounds{
		frame:   rect{x: 0, y: 0, w: 1512, h: 982},
		visible: rect{x: 0, y: 0, w: 1512, h: 944},
	}

	got := pickActiveScreen([]screenBounds{mainDisplay, leftDisplay}, -2560, 1440, mainDisplay)
	if got != leftDisplay {
		t.Fatalf("expected left display on edge coordinate, got %+v", got)
	}
	frame := computePickerFrame(got.workArea())
	want := rect{x: -1570, y: 507, w: 580, h: 400}
	if frame != want {
		t.Fatalf("left frame = %+v, want %+v", frame, want)
	}
}

func TestComputePickerFrameClampsSmallDisplay(t *testing.T) {
	tiny := rect{x: 10, y: 20, w: 480, h: 320}
	got := computePickerFrame(tiny)
	want := rect{x: 10, y: 20, w: 480, h: 320}
	if got != want {
		t.Fatalf("small display frame = %+v, want %+v", got, want)
	}
}

func TestScreenBoundsWorkAreaFallback(t *testing.T) {
	s := screenBounds{frame: rect{x: 0, y: 0, w: 1440, h: 900}}
	if got := s.workArea(); got != s.frame {
		t.Fatalf("workArea = %+v, want %+v", got, s.frame)
	}
}

func TestPropertyPickerFrameAlwaysContained(t *testing.T) {
	rng := rand.New(rand.NewSource(77))
	for i := 0; i < 500; i++ {
		n := 1 + rng.Intn(5)
		screens := make([]screenBounds, n)
		for k := 0; k < n; k++ {
			fx := float64(rng.Intn(6000) - 3000)
			fy := float64(rng.Intn(4000) - 2000)
			fw := float64(200 + rng.Intn(3600))
			fh := float64(180 + rng.Intn(2200))
			insetL := float64(rng.Intn(20))
			insetB := float64(rng.Intn(60))
			vw := fw - insetL - float64(rng.Intn(20))
			vh := fh - insetB - float64(rng.Intn(40))
			if vw <= 0 {
				vw = fw
				insetL = 0
			}
			if vh <= 0 {
				vh = fh
				insetB = 0
			}
			screens[k] = screenBounds{
				frame:   rect{x: fx, y: fy, w: fw, h: fh},
				visible: rect{x: fx + insetL, y: fy + insetB, w: vw, h: vh},
			}
		}
		mx := float64(rng.Intn(8000) - 4000)
		my := float64(rng.Intn(6000) - 3000)
		target := pickActiveScreen(screens, mx, my, screens[0])
		work := target.workArea()
		got := computePickerFrame(work)
		if got.w <= 0 || got.h <= 0 || got.w > work.w || got.h > work.h {
			t.Fatalf("case %d: invalid size %+v for work %+v", i, got, work)
		}
		if got.x < work.x || got.y < work.y || got.x+got.w > work.x+work.w || got.y+got.h > work.y+work.h {
			t.Fatalf("case %d: frame %+v escapes work %+v", i, got, work)
		}
	}
}

func TestClipboardGuardRapidBackToBackPastesPreserveOriginal(t *testing.T) {
	var g clipboardGuard
	s1 := g.begin("user-original", true, "prompt-1")
	if !g.isCurrent(s1) {
		t.Fatal("s1 must be current")
	}
	s2 := g.begin("prompt-1", true, "prompt-2")
	if g.isCurrent(s1) || !g.isCurrent(s2) {
		t.Fatal("s2 must supersede s1")
	}
	if _, ok := g.takeRestore(s1, "prompt-2", true, "prompt-1"); ok {
		t.Fatal("stale s1 must not restore")
	}
	saved, ok := g.takeRestore(s2, "prompt-2", true, "prompt-2")
	if !ok || saved != "user-original" {
		t.Fatalf("rapid paste lost original clipboard: ok=%v saved=%q", ok, saved)
	}

	s3 := g.begin("user-original-2", true, "prompt-3")
	if _, ok := g.takeRestore(s3, "user-copied-during-delay", true, "prompt-3"); ok {
		t.Fatal("must not clobber clipboard modified by user during delay")
	}

	_ = g.begin("user-old", true, "prompt-a")
	s5 := g.begin("user-new", true, "prompt-b")
	savedNew, ok := g.takeRestore(s5, "prompt-b", true, "prompt-b")
	if !ok || savedNew != "user-new" {
		t.Fatalf("manual copy between rapid pastes was clobbered: ok=%v saved=%q", ok, savedNew)
	}
}
