//go:build linux

package testexec

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// assertNativeChildStopped accepts a reaped or dead zombie descendant, never a
// still-running process left by cancellation. Linux init owns orphan reaping.
// Rules: rules/tooling/testing.md §§35.1,37.4–37.6.
func assertNativeChildStopped(t *testing.T, pid int) {
	t.Helper()
	if pid <= 0 {
		t.Fatal("missing child PID")
	}
	deadline := time.Now().Add(time.Second)
	for {
		data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
		if os.IsNotExist(err) || errors.Is(err, syscall.ESRCH) {
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		end := strings.LastIndex(string(data), ")")
		if end >= 0 && strings.HasPrefix(string(data[end+1:]), " Z") {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("child %d still running: %s", pid, data)
		}
		time.Sleep(5 * time.Millisecond)
	}
}
