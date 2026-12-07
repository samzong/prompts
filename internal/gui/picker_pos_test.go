//go:build !nogui

package gui

import "testing"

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
