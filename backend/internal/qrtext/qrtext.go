// Package qrtext draws QR codes for a phone to scan: in a terminal (two rows
// of modules per line, with half blocks) and as SVG for the web dashboard.
package qrtext

import (
	"fmt"
	"strings"

	"rsc.io/qr"
)

// quiet is the margin around the code, in modules (the standard asks for 4;
// 2 scans fine on a screen and keeps the terminal code small).
const quiet = 2

func encode(text string) (*qr.Code, error) { return qr.Encode(text, qr.L) }

// Terminal draws text as a QR code for a terminal. With color, each line
// sets black and white explicitly (ANSI), so it scans on dark and light
// themes alike; without, dark modules are spaces and light ones blocks,
// right for a dark terminal.
func Terminal(text string, color bool) (string, error) {
	c, err := encode(text)
	if err != nil {
		return "", err
	}
	n := c.Size + 2*quiet
	dark := func(x, y int) bool {
		x, y = x-quiet, y-quiet
		return x >= 0 && y >= 0 && x < c.Size && y < c.Size && c.Black(x, y)
	}
	var b strings.Builder
	for y := 0; y < n; y += 2 {
		if color {
			b.WriteString("\x1b[97;40m") // white on black, set per pair of rows below
		}
		for x := 0; x < n; x++ {
			top, bot := dark(x, y), y+1 < n && dark(x, y+1)
			if y+1 >= n {
				bot = false
			}
			if color {
				// ▀: the top half in the foreground, the bottom in the background.
				fg, bg := 97, 107
				if top {
					fg = 30
				}
				if bot {
					bg = 40
				}
				fmt.Fprintf(&b, "\x1b[%d;%dm▀", fg, bg)
				continue
			}
			switch {
			case top && bot:
				b.WriteString(" ")
			case top:
				b.WriteString("▄")
			case bot:
				b.WriteString("▀")
			default:
				b.WriteString("█")
			}
		}
		if color {
			b.WriteString("\x1b[0m")
		}
		b.WriteString("\n")
	}
	return b.String(), nil
}

// SVG draws text as a QR code: black modules on white, one path, scaled by
// the page (viewBox in modules).
func SVG(text string) (string, error) {
	c, err := encode(text)
	if err != nil {
		return "", err
	}
	n := c.Size + 2*quiet
	var p strings.Builder
	for y := 0; y < c.Size; y++ {
		for x := 0; x < c.Size; x++ {
			if c.Black(x, y) {
				fmt.Fprintf(&p, "M%d %dh1v1h-1z", x+quiet, y+quiet)
			}
		}
	}
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges"><rect width="%d" height="%d" fill="#fff"/><path d="%s" fill="#000"/></svg>`,
		n, n, n, n, p.String()), nil
}
