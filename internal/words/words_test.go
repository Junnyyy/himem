package words

import "testing"

func TestName(t *testing.T) {
	for name, want := range map[string]string{
		"~/code/shop":             "~/code/shop",
		"/tmp/Sandbox/app":        "/tmp/S…/app",
		"/tmp/sand\u200dbox":      "/tmp/s…", // a joiner that goes must not leave the word behind
		"a\x1b[2J\nb":             "a?[2J?b",
		"dev-👩\u200d💻":            "dev-👩💻",
		"read-only file system/x": "r…/x",
	} {
		if got := Name(name); got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
}
