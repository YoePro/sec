// Native transport fixture: an independent executable, not a Sec harness.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "child" {
		time.Sleep(time.Minute)
		return
	}
	var request struct {
		Protocol, RunID, PlanID, Variant string
		Tests                            []struct {
			Identity json.RawMessage
			Source   struct{ File string }
		}
		FailFast bool
	}
	if err := json.NewDecoder(os.Stdin).Decode(&request); err != nil {
		panic(err)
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
		fmt.Print("not json")
		return
	case "overflow":
		fmt.Print(strings.Repeat("x", 9<<20))
		return
	case "crash":
		os.Exit(7)
	}
	invocations := []any{}
	for _, test := range request.Tests {
		outcome := "passed"
		if mode == "failed" {
			outcome = "failed"
		}
		if mode == "skipped" {
			outcome = "skipped"
		}
		invocations = append(invocations, map[string]any{"Identity": test.Identity, "Outcome": outcome})
	}
	report := map[string]any{"RunID": request.RunID, "PlanID": request.PlanID, "Invocations": invocations}
	protocol := request.Protocol
	if mode == "wrong-plan" {
		report["PlanID"] = "foreign"
	}
	if mode == "wrong-run" {
		report["RunID"] = "foreign"
	}
	if mode == "wrong-protocol" {
		protocol = "sec.test.native/999"
	}
	if mode == "missing" {
		report["Invocations"] = invocations[:0]
	}
	if mode == "failfast" {
		if !request.FailFast || request.Variant != "native-debug" {
			panic("request metadata lost")
		}
		invocations[0].(map[string]any)["Outcome"] = "failed"
		report["Invocations"] = invocations[:1]
		report["NotRun"] = []any{request.Tests[1].Identity}
	}
	response := map[string]any{"Protocol": protocol, "Report": report}
	if mode == "unknown-field" {
		response["Surprise"] = true
	}
	if err := json.NewEncoder(os.Stdout).Encode(response); err != nil {
		panic(err)
	}
	if mode == "extra" {
		fmt.Print("{}")
	}
	if mode == "partial-crash" {
		os.Exit(7)
	}
}
