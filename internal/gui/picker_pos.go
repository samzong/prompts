//go:build !nogui

package gui

import "math"

const (
	pickerDefaultWidth  = 580
	pickerDefaultHeight = 400
	pickerMinWidth      = 440
	pickerMinHeight     = 220
)

type rect struct {
	x float64
	y float64
	w float64
	h float64
}

type screenBounds struct {
	frame   rect
	visible rect
}

func (s screenBounds) workArea() rect {
	if s.visible.w > 0 && s.visible.h > 0 {
		return s.visible
	}
	return s.frame
}

func pointInRect(x, y float64, r rect) bool {
	return x >= r.x && x < r.x+r.w && y >= r.y && y < r.y+r.h
}

func pointInRectInclusive(x, y float64, r rect) bool {
	return x >= r.x && x <= r.x+r.w && y >= r.y && y <= r.y+r.h
}

func pickActiveScreen(screens []screenBounds, mouseX, mouseY float64, fallback screenBounds) screenBounds {
	for _, s := range screens {
		if pointInRect(mouseX, mouseY, s.frame) {
			return s
		}
	}
	for _, s := range screens {
		if pointInRectInclusive(mouseX, mouseY, s.frame) {
			return s
		}
	}
	if fallback.frame.w > 0 && fallback.frame.h > 0 {
		return fallback
	}
	if len(screens) > 0 {
		return screens[0]
	}
	return screenBounds{}
}

func computePickerFrame(work rect) rect {
	if work.w <= 0 || work.h <= 0 {
		return rect{w: pickerDefaultWidth, h: pickerDefaultHeight}
	}
	w := math.Min(pickerDefaultWidth, work.w)
	h := math.Min(pickerDefaultHeight, work.h)
	x := math.Floor(work.x + (work.w-w)/2)
	y := math.Floor(work.y + (work.h-h)/2)
	if x < work.x {
		x = work.x
	}
	if y < work.y {
		y = work.y
	}
	if x+w > work.x+work.w {
		x = work.x + work.w - w
	}
	if y+h > work.y+work.h {
		y = work.y + work.h - h
	}
	return rect{x: x, y: y, w: w, h: h}
}
