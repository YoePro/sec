package main

import (
	"fmt"
	"os"
	"strings"
	"sync"
)

// cliCPU is the --cpu of the running command; empty selects the manifest's
// CPU, or the target's default.
var cliCPU string

// cpuCommands are the commands that resolve a compilation plan and so accept
// --cpu.
var cpuCommands = map[string]bool{"build": true, "check": true, "analyse": true, "test": true,
	"emit-ir": true, "emit-sec-mlir": true, "emit-mlir": true, "emit-llvm": true}

// hostProcessor is this computer's target and what its operating system says
// about its processor. It is read once, so one command has one answer.
// Rules: rules/platform/platform_model.md — § 6.5.
func hostProcessor() (CompilerTarget, string) {
	return hostCompilerTarget(), hostCPUInfo()
}

var hostCPUInfo = sync.OnceValue(func() string {
	text, err := os.ReadFile("/proc/cpuinfo")
	if err != nil {
		return ""
	}
	return string(text)
})

// takeCPUOption removes `--cpu NAME` or `--cpu=NAME` from a command's
// arguments. The name is checked when the plan's target is known.
// Rules: rules/platform/platform_model.md — § 6.5; rules/tooling/cli.md — § 2.
func takeCPUOption(args []string) (rest []string, cpu string, err error) {
	for index := 0; index < len(args); index++ {
		name, inline := strings.CutPrefix(args[index], "--cpu=")
		switch {
		case args[index] == "--":
			return append(rest, args[index:]...), cpu, nil
		case args[index] == "--cpu":
			index++
			if index == len(args) || strings.HasPrefix(args[index], "-") {
				return nil, "", fmt.Errorf("--cpu requires a CPU name")
			}
			name = args[index]
		case !inline:
			rest = append(rest, args[index])
			continue
		}
		if name == "" || cpu != "" {
			return nil, "", fmt.Errorf("--cpu takes one CPU name, once")
		}
		cpu = name
	}
	return rest, cpu, nil
}
