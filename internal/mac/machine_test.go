package mac_test

import (
	"fmt"
	"os/exec"
	"strings"
	"testing"

	"github.com/Junnyyy/himem/internal/mac"
)

func TestCapacityMatchesSysctl(t *testing.T) {
	cpus, ram, err := mac.Capacity()
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("/usr/sbin/sysctl", "-n", "hw.ncpu", "hw.memsize").Output()
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Join(strings.Fields(string(out)), " ")
	if have := fmt.Sprintf("%d %d", cpus, ram); have != want {
		t.Errorf("capacity = %s, want %s", have, want)
	}
}
