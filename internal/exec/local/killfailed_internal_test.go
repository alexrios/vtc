//go:build unix

package local

import (
	"syscall"
	"testing"
)

func TestOnlyAGuardedGroupMayRefuseTheLastKill(t *testing.T) {
	for _, c := range []struct {
		err             error
		guarded, failed bool
	}{
		{nil, true, false},
		{syscall.ESRCH, false, false},
		{syscall.ESRCH, true, false},
		{syscall.EPERM, false, true},
		{syscall.EPERM, true, false},
		{syscall.EINVAL, true, true},
	} {
		if got := killFailed(c.err, c.guarded); got != c.failed {
			t.Errorf("killFailed(%v, %t) = %t, want %t", c.err, c.guarded, got, c.failed)
		}
	}
}
