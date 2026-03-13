package terminal

import (
	"bytes"
	"testing"
)

func TestCursorPositioning(t *testing.T) {
	var buf bytes.Buffer
	w := NewCPMWriter(&buf)

	// ESC Y ! ! = row 1, col 1 (0-based) → ANSI row 2, col 2
	w.Write([]byte{0x1B, 'Y', '!', '!'})
	if got := buf.String(); got != "\033[2;2H" {
		t.Errorf("got %q, want %q", got, "\033[2;2H")
	}
}

func TestCursorOrigin(t *testing.T) {
	var buf bytes.Buffer
	w := NewCPMWriter(&buf)

	// ESC Y SP SP = row 0, col 0 → ANSI 1;1
	w.Write([]byte{0x1B, 'Y', ' ', ' '})
	if got := buf.String(); got != "\033[1;1H" {
		t.Errorf("got %q, want %q", got, "\033[1;1H")
	}
}

func TestClearScreen(t *testing.T) {
	var buf bytes.Buffer
	w := NewCPMWriter(&buf)

	w.Write([]byte{0x1B, 'E'})
	want := "\033[2J\033[H"
	if got := buf.String(); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestGraphicsMode(t *testing.T) {
	var buf bytes.Buffer
	w := NewCPMWriter(&buf)

	// Enter graphics mode, draw top border, exit
	w.Write([]byte{0x1B, 'F'})          // ESC F → ESC(0
	w.Write([]byte("faaasaaaac"))        // line-drawing chars
	w.Write([]byte{0x1B, 'G'})          // ESC G → ESC(B

	// f→l (┌), a→q (─), s→w (┬), c→k (┐)
	want := "\033(0" + "lqqqwqqqqk" + "\033(B"
	if got := buf.String(); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestGraphicsAllBoxChars(t *testing.T) {
	tests := []struct {
		h19  byte
		dec  byte
		name string
	}{
		{'`', 'x', "vertical"},
		{'a', 'q', "horizontal"},
		{'b', 'n', "crossing"},
		{'c', 'k', "upper-right"},
		{'d', 'j', "lower-right"},
		{'e', 'm', "lower-left"},
		{'f', 'l', "upper-left"},
		{'g', 'g', "plus/minus"},
		{'s', 'w', "top tee"},
		{'t', 'u', "right tee"},
		{'u', 'v', "bottom tee"},
		{'v', 't', "left tee"},
	}
	for _, tt := range tests {
		var buf bytes.Buffer
		w := NewCPMWriter(&buf)
		w.Write([]byte{0x1B, 'F'})
		w.Write([]byte{tt.h19})
		w.Write([]byte{0x1B, 'G'})

		want := "\033(0" + string(tt.dec) + "\033(B"
		if got := buf.String(); got != want {
			t.Errorf("%s: H19 %q → got %q, want %q", tt.name, string(tt.h19), got, want)
		}
	}
}

func TestGraphicsModePassthroughUnmapped(t *testing.T) {
	var buf bytes.Buffer
	w := NewCPMWriter(&buf)

	// Characters without a mapping pass through unchanged
	w.Write([]byte{0x1B, 'F'})
	w.Write([]byte("z"))
	w.Write([]byte{0x1B, 'G'})

	want := "\033(0" + "z" + "\033(B"
	if got := buf.String(); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestNormalModeNoMapping(t *testing.T) {
	var buf bytes.Buffer
	w := NewCPMWriter(&buf)

	// Outside graphics mode, 'f' stays 'f'
	w.Write([]byte("fac"))
	if got := buf.String(); got != "fac" {
		t.Errorf("got %q, want %q", got, "fac")
	}
}

func TestReverseVideo(t *testing.T) {
	var buf bytes.Buffer
	w := NewCPMWriter(&buf)

	w.Write([]byte{0x1B, 'p'})
	w.Write([]byte("hello"))
	w.Write([]byte{0x1B, 'q'})

	want := "\033[7m" + "hello" + "\033[27m"
	if got := buf.String(); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestCursorVisibility(t *testing.T) {
	var buf bytes.Buffer
	w := NewCPMWriter(&buf)

	w.Write([]byte{0x1B, 'x', '5'}) // cursor off
	w.Write([]byte{0x1B, 'y', '5'}) // cursor on

	want := "\033[?25l" + "\033[?25h"
	if got := buf.String(); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestPassthrough(t *testing.T) {
	var buf bytes.Buffer
	w := NewCPMWriter(&buf)

	w.Write([]byte("Hello, world!\n"))
	if got := buf.String(); got != "Hello, world!\n" {
		t.Errorf("got %q, want %q", got, "Hello, world!\n")
	}
}

func TestColTracking(t *testing.T) {
	var buf bytes.Buffer
	w := NewCPMWriter(&buf)

	// Escape sequences don't advance col
	w.Write([]byte{0x1B, 'F'})  // enter graphics
	w.Write([]byte{0x1B, 'E'})  // clear screen
	w.Write([]byte{0x1B, 'x', '5'}) // cursor off
	if w.Col() != 0 {
		t.Errorf("after escapes: col = %d, want 0", w.Col())
	}

	// Cursor positioning sets col
	w.Write([]byte{0x1B, 'Y', ' ' + 3, ' ' + 7}) // row 3, col 7
	if w.Col() != 7 {
		t.Errorf("after cursor pos: col = %d, want 7", w.Col())
	}

	// Visible characters advance col
	w.Write([]byte("Hello"))
	if w.Col() != 12 {
		t.Errorf("after Hello: col = %d, want 12", w.Col())
	}

	// Newline resets col
	w.Write([]byte("\n"))
	if w.Col() != 0 {
		t.Errorf("after newline: col = %d, want 0", w.Col())
	}
}

func TestEscapeSplitAcrossWrites(t *testing.T) {
	var buf bytes.Buffer
	w := NewCPMWriter(&buf)

	// ESC x 5 split across three writes
	w.Write([]byte{0x1B})
	w.Write([]byte{'x'})
	w.Write([]byte{'5'})

	if got := buf.String(); got != "\033[?25l" {
		t.Errorf("got %q, want %q", got, "\033[?25l")
	}
}
