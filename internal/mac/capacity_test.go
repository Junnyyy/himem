package mac_test

import (
	"fmt"
	"os/exec"
	"strings"
	"testing"

	"github.com/Junnyyy/himem/internal/mac"
)

func TestReadCapacityMatchesSysctl(t *testing.T) {
	got, err := mac.ReadCapacity()
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("/usr/sbin/sysctl", "-n", "hw.ncpu", "hw.memsize").Output()
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Join(strings.Fields(string(out)), " ")
	if have := fmt.Sprintf("%d %d", got.CPUs, got.Memory); have != want {
		t.Errorf("capacity = %s, want %s", have, want)
	}
}
