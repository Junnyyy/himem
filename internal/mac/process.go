package mac

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"slices"
	"unsafe"

	"golang.org/x/sys/unix"
)

type Process struct {
	Usage
	Parent int
	Dir    string
	Path   string // of the executed file, as given to exec
	Argv   []string
	Env    map[string]string
}

// ReadProcess reads launch details once. Only named variables leave the parser.
func ReadProcess(pid int, names ...string) (Process, error) {
	var p Process
	before, err := ReadUsage(pid)
	if err != nil {
		return p, err
	}
	info, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		return p, err
	}
	p.Parent = int(info.Eproc.Ppid)
	p.Dir, err = directory(pid)
	if err != nil {
		return p, err
	}
	b, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil {
		return p, err
	}
	if err := p.parseArgs(b, names); err != nil {
		return Process{}, err
	}
	p.Usage, err = ReadUsage(pid)
	if err != nil {
		return Process{}, err
	}
	if before.ID != p.ID {
		return Process{}, unix.ESRCH
	}
	return p, nil
}

func directory(pid int) (string, error) {
	// PROC_PIDVNODEPATHINFO returns two vnode_info_path records, cwd then root.
	var paths [2]struct {
		info [152]byte
		path [unix.PathMax]byte
	}
	n, _, _ := call(procPIDInfo, uintptr(pid), 9, 0, uintptr(unsafe.Pointer(&paths)), unsafe.Sizeof(paths), 0)
	if n != unsafe.Sizeof(paths) {
		return "", fmt.Errorf("proc_pidinfo: no working directory for pid %d", pid)
	}
	return unix.ByteSliceToString(paths[0].path[:]), nil
}

func (p *Process) parseArgs(b []byte, names []string) error {
	if len(b) < 4 {
		return io.ErrUnexpectedEOF
	}
	argc := int(binary.NativeEndian.Uint32(b))
	// Darwin rounds the NUL-terminated path to a pointer boundary. Skipping
	// all NULs loses an empty argv[0] and pulls an environment entry into argv.
	b = b[4:]
	path, _, ok := bytes.Cut(b, []byte{0})
	offset := (len(path) + 8) &^ 7
	if !ok || offset > len(b) {
		return io.ErrUnexpectedEOF
	}
	p.Path = string(path)
	b = b[offset:]
	for range argc {
		arg, rest, ok := bytes.Cut(b, []byte{0})
		if !ok {
			return io.ErrUnexpectedEOF
		}
		p.Argv = append(p.Argv, string(arg))
		b = rest
	}
	p.Env = make(map[string]string)
	for item := range bytes.SplitSeq(b, []byte{0}) {
		if len(item) == 0 {
			break
		}
		key, value, ok := bytes.Cut(item, []byte("="))
		if ok && slices.Contains(names, string(key)) {
			p.Env[string(key)] = string(value)
		}
	}
	return nil
}
