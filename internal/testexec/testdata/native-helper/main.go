// Native transport fixture: an independent executable, not a Sec harness. It
// writes the hosted event records of the static harness to file descriptor 3
// for the two selected tests (TestId 1 and 2) of the provider tests.
package main

import (
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

var channel = os.NewFile(3, "events")

// gate reads the fail-fast gate before a test like the static harness: an
// unopened gate lets every test run, end of file stops scheduling.
func gate() bool {
	buffer := make([]byte, 1)
	count, err := os.NewFile(4, "gate").Read(buffer)
	return count == 1 || err != nil && err.Error() != "EOF"
}

func event(kind, test, assertion, payload uint32) {
	record := make([]byte, 16)
	for index, value := range []uint32{kind, test, assertion, payload} {
		binary.LittleEndian.PutUint32(record[index*4:], value)
	}
	if _, err := channel.Write(record); err != nil {
		panic(err)
	}
}

const (
	runStarted, testStarted, testFinished, runFinished = 1, 2, 3, 4
	expectFailed, skip, log, unexpectedError           = 16, 19, 20, 21
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "child" {
		time.Sleep(time.Minute)
		return
	}
	mode := filepath.Base(os.Args[0])
	switch mode {
	case "timeout", "cancel":
		child := exec.Command(os.Args[0], "child")
		if err := child.Start(); err != nil {
			panic(err)
		}
		// The marker makes cancellation tests wait for actual process startup.
		_ = os.WriteFile(os.Args[0]+".pid", []byte(fmt.Sprint(child.Process.Pid)), 0600)
		time.Sleep(time.Minute)
		return
	case "empty":
		return
	case "malformed":
		_, _ = channel.Write([]byte{1, 0, 0, 0, 2, 0, 0, 0, 0, 0})
		return
	case "crash":
		os.Exit(7)
	case "noisy":
		fmt.Print(strings.Repeat("x", 1<<20))
		fmt.Fprint(os.Stderr, strings.Repeat("y", 1<<20))
	}
	count := uint32(2)
	if mode == "count-mismatch" {
		count = 5
	}
	event(runStarted, 0, 0, count)
	for id := uint32(1); id <= 2; id++ {
		if !gate() {
			if mode != "failfast" {
				panic("the gate closed without fail-fast")
			}
			return
		}
		if mode == "unknown-test" {
			id = 9
		}
		event(testStarted, id, 0, 0)
		outcome := uint32(0)
		switch {
		case mode == "failed" && id == 1:
			event(expectFailed, id, 1, 0)
			event(log, id, 3, 0)
			outcome = 1
		case mode == "failfast" && id == 1:
			event(expectFailed, id, 1, 0)
			outcome = 1
		case mode == "skipped":
			event(skip, id, 2, 0)
			outcome = 2
		case mode == "unexpected":
			event(unexpectedError, id, 4, id)
			outcome = 1
		case mode == "unknown-assertion":
			event(expectFailed, id, 7, 0)
		case mode == "partial-crash" && id == 2:
			os.Exit(7)
		}
		event(testFinished, id, 0, outcome)
		if mode == "missing" {
			break
		}
	}
	event(runFinished, 0, 0, 2)
	if mode == "late-crash" {
		os.Exit(7)
	}
}
