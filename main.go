// Command himem schedules the heavy commands that coding agents run on one Mac.
package main

import (
	"fmt"
	"os"

	"github.com/Junnyyy/himem/internal/mac"
)

func main() {
	capacity, err := mac.ReadCapacity()
	if err != nil {
		fmt.Fprintln(os.Stderr, "himem:", err)
		os.Exit(1)
	}
	fmt.Printf("%d CPUs, %d GiB memory\n", capacity.CPUs, capacity.Memory/mac.GiB)
}
