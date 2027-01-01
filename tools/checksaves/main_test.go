package main

import (
	"os"
	"strings"
	"testing"

	"github.com/Junnyyy/himem/internal/words"
)

func TestTextNeverLooksLikeADenial(t *testing.T) {
	err := &os.PathError{Op: "read", Path: "settings.json", Err: os.ErrPermission}
	got := message(err.Error())
	if words.Denial.MatchString(got) || !strings.Contains(got, err.Path) {
		t.Errorf("%v became %q", err, got)
	}
}
