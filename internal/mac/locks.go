package mac

import (
	"math"

	"golang.org/x/sys/unix"
)

// Holders lists other processes' shared locks on the queue. Each caller
// has a distinct range: F_GETLK cannot expose two locks on the same byte.
func Holders(fd int) ([]unix.Flock_t, error) {
	type span struct{ lo, hi int64 } // hi is exclusive, 0 means through EOF
	work := []span{{}}
	var holders []unix.Flock_t
	for len(work) > 0 {
		s := work[len(work)-1]
		work = work[:len(work)-1]
		lk := unix.Flock_t{Type: unix.F_WRLCK, Start: s.lo}
		if s.hi != 0 {
			lk.Len = s.hi - s.lo
		}
		if err := unix.FcntlFlock(uintptr(fd), unix.F_GETLK, &lk); err != nil {
			return nil, err
		}
		if lk.Type == unix.F_UNLCK {
			continue
		}
		if lk.Type == unix.F_RDLCK {
			holders = append(holders, lk)
		}
		// F_GETLK returns any conflict, so both gaps can still contain locks.
		if s.lo < lk.Start {
			work = append(work, span{s.lo, lk.Start})
		}
		if lk.Len != 0 && lk.Len <= math.MaxInt64-lk.Start {
			end := lk.Start + lk.Len
			if s.hi == 0 || end < s.hi {
				work = append(work, span{end, s.hi})
			}
		}
	}
	return holders, nil
}
