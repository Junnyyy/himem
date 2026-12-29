package top

import (
	"testing"
)

func TestWidth(t *testing.T) {
	for text, want := range map[string]int{"abc": 3, "天気": 4, "cafe\u0301": 4, "👩💻": 4, "\x1b[1mab\x1b[m": 2, "한글": 4, "\u1112\u1161\u11ab": 2, "…": 1} {
		if got := width(text); got != want {
			t.Errorf("width(%q) = %d, want %d", text, got, want)
		}
	}
	for _, c := range []struct {
		path string
		n    int
		want string
	}{
		{"~/code/shop/web", 15, "~/code/shop/web"}, {"~/code/shop/web", 14, "…/shop/web"}, {"~/code/shop/web", 5, "…/web"},
		{"~/code/shop/webclient", 5, "webc…"}, {"/天気/気", 4, "…/気"}, {"~/a", 0, ""},
	} {
		if got := cutPath(c.path, c.n); got != c.want {
			t.Errorf("cutPath(%q, %d) = %q, want %q", c.path, c.n, got, c.want)
		}
	}
}
