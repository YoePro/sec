package planning

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
	platformtarget "sec/internal/platform/target"
	"sec/internal/sema"
)

const (
	taskProgram   = "    let job := try spawn task Work() { Err(_) => { return 1 } }\n    await job\n"
	threadProgram = "    let worker := try spawn thread Work() { Err(_) => { return 1 } }\n    join worker\n"
	detachProgram = "    let worker := try spawn task Work() { Err(_) => { return 1 } }\n    detach worker\n"
)

// What a program needs to run is answered by the profile of its own target:
// a hosted system has tasks, threads and detached execution, an RTOS has only
// tasks, and bare metal has none of them. The refusal is at the operation and
// names its cause.
// Rules: rules/platform/target_profiles.md — §§ 6, 8, 29, 35; rules/compiler/initialization.md — § 39.
func TestRuntimeFacilitiesFollowTheTargetProfile(t *testing.T) {
	linux := platformtarget.Target{OS: "linux", Arch: "amd64"}
	rtos := platformtarget.Target{OS: "freertos", Arch: "cortex-m4"}
	bare := platformtarget.Target{OS: "baremetal", Arch: "cortex-m4"}
	for _, test := range []struct {
		name, body string
		platform   platformtarget.Target
		refused    string
		cause      diagnostics.PlatformCause
	}{
		{"task on linux", taskProgram, linux, "", ""},
		{"thread on linux", threadProgram, linux, "", ""},
		{"detach on linux", detachProgram, linux, "", ""},
		{"task on an RTOS", taskProgram, rtos, "", ""},
		{"thread on an RTOS", threadProgram, rtos, "a thread started in main", diagnostics.MissingRequiredCapability},
		{"detach on an RTOS", detachProgram, rtos, "detached execution", diagnostics.MissingRequiredCapability},
		{"task on bare metal", taskProgram, bare, "a task spawned in main", diagnostics.DisabledCapability},
		{"thread on bare metal", threadProgram, bare, "a thread started in main", diagnostics.MissingRequiredCapability},
		{"nothing on bare metal", "", bare, "", ""},
	} {
		definition, _ := platformtarget.Find(test.platform)
		plan, problems := Request{Platform: test.platform}.ScalarPlan(definition)
		if len(problems) != 0 {
			t.Fatal(problems)
		}
		source := "module main\n\nfn Work() void {\n}\n\nfn main() int {\n" + test.body + "    return 0\n}\n"
		program := parser.New(lexer.NewWithFile(source, "main.sec")).ParseProgram()
		analyzer := sema.NewAnalyzerWithScalarPlan(plan)
		if errors := analyzer.Analyze(program); len(errors) != 0 {
			t.Errorf("%s: %v", test.name, errors)
			continue
		}
		_, _, errors := analyzer.ProgramPlans(sema.ProgramTargetCommand, "main", lexer.Token{})
		if test.refused == "" {
			if len(errors) != 0 {
				t.Errorf("%s: %v", test.name, errors)
			}
			continue
		}
		if len(errors) != 1 || errors[0].ID != diagnostics.ProgramRuntimeUnsupported || !strings.Contains(errors[0].Message, test.refused) ||
			errors[0].Line < 7 || errors[0].Arguments[diagnostics.PlatformCauseArgument] != string(test.cause) {
			t.Errorf("%s: %+v", test.name, errors)
		}
	}
}
