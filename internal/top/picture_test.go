package top

import (
	"fmt"
	"html"
	"math"
	"strings"
	"testing"
)

const pictureStyle = `
text { font: 14px ui-monospace, Menlo, Consolas, monospace; white-space: pre; fill: var(--text) }
.window { fill: var(--window); stroke: var(--edge) }
.bold { font-weight: 700 }
.dim { fill: var(--dim) }
.green { fill: var(--green) }
.yellow { fill: var(--yellow) }
.cyan { fill: var(--cyan) }
svg { --window: #1b1d20; --edge: #3a3d42; --text: #d9dbde; --dim: #868b92; --green: #98c379; --yellow: #e5c07b; --cyan: #56b6c2 }
@media (prefers-color-scheme: light) {
svg { --window: #ffffff; --edge: #d0d7de; --text: #1f2328; --dim: #6b7178; --green: #1a7f37; --yellow: #8a6100; --cyan: #0f7f8c }
}
`

func TestPictureInTheReadmeShowsTheScreen(t *testing.T) {
	const columns, cell, line, edge, bar = 102, 8.4, 20, 16, 34
	classes := map[string]string{"": "", "1": "bold", "2": "dim", "32": "green", "33": "yellow", "36": "cyan"}
	shades := map[rune]float64{'█': 1, '▓': 0.75, '▒': 0.45}

	lines := screen(view{State: example(t, "typical")}, nil, noon, columns, 40, false, pen{colour: true, home: sam.home})
	for lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	w, h := int(math.Ceil(columns*cell))+2*edge, len(lines)*line+bar+edge

	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" xml:space="preserve" viewBox="0 0 %d %d" width="%d" height="%d">`+"\n<style>%s</style>\n", w, h, w, h, pictureStyle)
	fmt.Fprintf(&b, `<rect class="window" x="0.5" y="0.5" width="%d" height="%d" rx="10"/>`+"\n", w-1, h-1)
	for i, colour := range []string{"#ff5f57", "#febc2e", "#28c840"} {
		fmt.Fprintf(&b, `<circle cx="%d" cy="18" r="5.5" fill="%s"/>`+"\n", 20+18*i, colour)
	}
	for row, text := range lines {
		column, class := 0, ""
		for _, part := range strings.SplitAfter(strings.ReplaceAll(text, "\x1b", "\x00\x1b"), "\x00") {
			part = strings.TrimSuffix(part, "\x00")
			if sequence, rest, ok := strings.Cut(part, "m"); ok && strings.HasPrefix(sequence, "\x1b[") {
				known := false
				if class, known = classes[sequence[2:]]; !known {
					t.Fatalf("the picture has no colour for %q", sequence)
				}
				part = rest
			}
			n := width(part)
			x, y := edge+float64(column)*cell, bar+row*line
			column += n
			first := []rune(part + " ")[0]
			switch shade, block := shades[first]; {
			case strings.TrimSpace(part) == "":
			case block:
				fmt.Fprintf(&b, `<rect class="%s" x="%.1f" y="%d" width="%.1f" height="14" opacity="%.2f"/>`+"\n", class, x, y+2, float64(n)*cell, shade)
			default:
				fmt.Fprintf(&b, `<text class="%s" x="%.1f" y="%d" textLength="%.1f">%s</text>`+"\n", class, x, y+14, float64(n)*cell, html.EscapeString(part))
			}
		}
	}
	b.WriteString("</svg>\n")
	golden(t, "../../../../assets/top.svg", b.String())
}
