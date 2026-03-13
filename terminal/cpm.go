// Package terminal provides CP/M terminal emulation, translating H19/Z19-style
// escape sequences into ANSI escape sequences for modern terminals.
package terminal

import (
	"fmt"
	"io"
)

// CPMWriter wraps an io.Writer and translates CP/M escape sequences to ANSI.
//
// Supported sequences:
//
//	ESC Y row col  — cursor positioning (row/col offset by 32)
//	ESC E          — clear screen
//	ESC F          — enter graphics (line-drawing) mode
//	ESC G          — exit graphics mode
//	ESC p          — reverse video on
//	ESC q          — reverse video off
//	ESC x 5        — cursor off
//	ESC y 5        — cursor on
type CPMWriter struct {
	out      io.Writer
	state    cpmState
	row      byte // buffered row for ESC Y
	graphics bool // in graphics/line-drawing mode
	col      int  // tracked cursor column (0-based)
}

// Col returns the current cursor column (0-based), tracking cursor moves
// and visible character output so the interpreter can use it for TAB/SPC.
func (c *CPMWriter) Col() int {
	return c.col
}

type cpmState int

const (
	stateNormal cpmState = iota
	stateEsc             // saw ESC, waiting for command byte
	stateCursorRow       // saw ESC Y, waiting for row
	stateCursorCol       // saw ESC Y row, waiting for col
	stateSetMode         // saw ESC x, waiting for mode byte
	stateResetMode       // saw ESC y, waiting for mode byte
)

// H19 graphics charset → DEC Special Graphics charset mapping.
// H19 uses ESC F to enter line-drawing mode; modern terminals use ESC(0
// with the DEC Special Graphics character set, which uses different code points.
var graphicsMap = map[byte]byte{
	'`': 'x', // vertical line:    │
	'a': 'q', // horizontal line:  ─
	'b': 'n', // crossing:         ┼
	'c': 'k', // upper-right:      ┐
	'd': 'j', // lower-right:      ┘
	'e': 'm', // lower-left:       └
	'f': 'l', // upper-left:       ┌
	'g': 'g', // plus/minus:       ±  (same in both)
	's': 'w', // top tee:          ┬
	't': 'u', // right tee:        ┤
	'u': 'v', // bottom tee:       ┴
	'v': 't', // left tee:         ├
}

func NewCPMWriter(w io.Writer) *CPMWriter {
	return &CPMWriter{out: w}
}

// Reset restores the terminal to a clean state: exits graphics mode (if active),
// shows the cursor, and resets video attributes.
func (c *CPMWriter) Reset() {
	if c.graphics {
		fmt.Fprint(c.out, "\033(B")
		c.graphics = false
	}
	fmt.Fprint(c.out, "\033[?25h") // cursor on
	fmt.Fprint(c.out, "\033[0m")   // reset attributes
}

func (c *CPMWriter) Write(p []byte) (int, error) {
	consumed := len(p)
	for _, b := range p {
		if err := c.writeByte(b); err != nil {
			return 0, err
		}
	}
	return consumed, nil
}

func (c *CPMWriter) writeByte(b byte) error {
	switch c.state {
	case stateNormal:
		if b == 0x1B { // ESC
			c.state = stateEsc
			return nil
		}
		if c.graphics {
			if mapped, ok := graphicsMap[b]; ok {
				b = mapped
			}
		}
		_, err := c.out.Write([]byte{b})
		if err == nil {
			if b == '\n' || b == '\r' {
				c.col = 0
			} else {
				c.col++
			}
		}
		return err

	case stateEsc:
		switch b {
		case 'Y': // cursor addressing: ESC Y row col
			c.state = stateCursorRow
		case 'E': // clear screen
			c.state = stateNormal
			c.col = 0
			_, err := fmt.Fprint(c.out, "\033[2J\033[H")
			return err
		case 'F': // enter graphics/line-drawing mode
			c.state = stateNormal
			c.graphics = true
			_, err := fmt.Fprint(c.out, "\033(0")
			return err
		case 'G': // exit graphics/line-drawing mode
			c.state = stateNormal
			c.graphics = false
			_, err := fmt.Fprint(c.out, "\033(B")
			return err
		case 'p': // reverse video on
			c.state = stateNormal
			_, err := fmt.Fprint(c.out, "\033[7m")
			return err
		case 'q': // reverse video off
			c.state = stateNormal
			_, err := fmt.Fprint(c.out, "\033[27m")
			return err
		case 'x': // set mode: ESC x n
			c.state = stateSetMode
		case 'y': // reset mode: ESC y n
			c.state = stateResetMode
		default:
			// Unknown escape — pass through ESC + byte
			c.state = stateNormal
			_, err := c.out.Write([]byte{0x1B, b})
			return err
		}
		return nil

	case stateCursorRow:
		c.row = b
		c.state = stateCursorCol
		return nil

	case stateCursorCol:
		// CP/M cursor: row and col are ASCII value minus 32, 0-based
		// ANSI cursor: 1-based
		col := int(b) - 32
		row := int(c.row) - 32 + 1
		c.col = col
		c.state = stateNormal
		_, err := fmt.Fprintf(c.out, "\033[%d;%dH", row, col+1)
		return err

	case stateSetMode: // ESC x n
		c.state = stateNormal
		switch b {
		case '5': // cursor off
			_, err := fmt.Fprint(c.out, "\033[?25l")
			return err
		}
		return nil

	case stateResetMode: // ESC y n
		c.state = stateNormal
		switch b {
		case '5': // cursor on
			_, err := fmt.Fprint(c.out, "\033[?25h")
			return err
		}
		return nil
	}
	return nil
}
