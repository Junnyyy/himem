package caller

import (
	"hash/fnv"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

const ProjectMask = 1<<44 - 1

// Resolve Git's worktree pointers here. Only the hash crosses into the
// daemon, whose filesystem access may be wider than the caller's.
func project(cwd string) int64 {
	h := fnv.New64a()
	for dir := cwd; ; dir = filepath.Dir(dir) {
		git := filepath.Join(dir, ".git")
		if st, err := os.Stat(git); err == nil {
			if !st.IsDir() {
				git = pointer(git, "gitdir: ")
				if git == "" {
					break
				}
				if common := pointer(filepath.Join(git, "commondir"), ""); common != "" {
					git = common
				}
			}
			if real, err := filepath.EvalSymlinks(git); err == nil {
				git = real
			}
			h.Write([]byte(git + "\x00"))
			cwd, _ = filepath.Rel(dir, cwd)
			break
		}
		if dir == filepath.Dir(dir) {
			break
		}
	}
	h.Write([]byte(cwd))
	return int64(h.Sum64() & ProjectMask)
}

func pointer(path, prefix string) string {
	// A repository may supply a FIFO, device or arbitrarily long file.
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return ""
	}
	defer unix.Close(fd)
	var st unix.Stat_t
	if unix.Fstat(fd, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFREG {
		return ""
	}
	var buf [unix.PathMax + 16]byte
	n, err := unix.Read(fd, buf[:])
	if err != nil || n == len(buf) {
		return ""
	}
	dir, ok := strings.CutPrefix(strings.TrimRight(string(buf[:n]), "\r\n"), prefix)
	if !ok || dir == "" {
		return ""
	}
	if filepath.IsAbs(dir) {
		return dir
	}
	return filepath.Join(filepath.Dir(path), dir)
}
