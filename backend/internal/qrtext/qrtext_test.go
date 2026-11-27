package qrtext

import (
	"strings"
	"testing"
)

func TestTerminalAndSVG(t *testing.T) {
	const url = "https://192.0.2.10:7341/#code=ABCD-EFGH"
	s, err := Terminal(url, false)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	// Version 3 (29 modules) + 2×2 quiet: 33 columns, 17 lines.
	if len(lines) < 10 || len([]rune(lines[0])) != len([]rune(lines[len(lines)-1])) {
		t.Fatalf("odd shape:\n%s", s)
	}
	if !strings.Contains(s, "▀") && !strings.Contains(s, "▄") {
		t.Errorf("no half blocks:\n%s", s)
	}
	c, err := Terminal(url, true)
	if err != nil || !strings.Contains(c, "\x1b[") || !strings.HasSuffix(strings.TrimRight(c, "\n"), "\x1b[0m") {
		t.Errorf("color: %v", err)
	}
	svg, err := SVG(url)
	if err != nil || !strings.HasPrefix(svg, "<svg") || !strings.Contains(svg, "<path d=\"M") {
		t.Errorf("svg %v: %.80s", err, svg)
	}
}
