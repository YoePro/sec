package sema

import (
	"strings"
	"testing"
)

// MD-133 T42: creation of a value-returning spawn block can fail. The Err
// path carries only the execution kind's creation error (TaskSpawnError or
// ThreadSpawnError), never the inferred child T, binds no handle, and a bare
// block acquires no enclosing local, so an owned local of the creator stays
// available on both paths (MD-128 prepared-input ownership). The Ok path
// binds the owning handle whose awaited outcome carries T.
//
// Rules:
//   - rules/concurrency/spawn.md — §§ 3A(6), 6(7), 10(8), 11(7)
//   - rules/corrections/applied/MD-133-spawn-block-return-type-correction-2026-11-24-20261124.md — T42
func TestSpawnBlockCreationFailure(t *testing.T) {
	for name, body := range map[string]string{
		"task match": `fn F() int {
    let token := Token { id: 1 }
    match spawn {
        return Calculate()
    } {
        Ok(worker) => {
            discard await worker
        }
        Err(error) => {
            let reason: TaskSpawnError := error
            discard reason
        }
    }
    return token.id
}
`,
		"thread match": `fn F() int {
    let token := Token { id: 1 }
    match spawn thread {
        return Calculate()
    } {
        Ok(worker) => {
            detach worker discard
        }
        Err(error) => {
            let reason: ThreadSpawnError := error
            discard reason
        }
    }
    return token.id
}
`,
		"try handler": `fn F() Result[int, LoadError] {
    let token := Token { id: 1 }
    let worker := try spawn {
        return Calculate()
    } {
        Err(error) => {
            discard error
            return Ok(token.id)
        }
    }
    discard await worker
    return Ok(token.id)
}
`,
	} {
		t.Run(name, func(t *testing.T) {
			if errors := spawnBlockErrors(t, body); len(errors) != 0 {
				t.Fatalf("valid creation-failure handling rejected:\n%s", strings.Join(errors, "\n"))
			}
		})
	}

	for name, check := range map[string]struct{ body, want string }{
		"error is not the child result": {`fn F() void {
    match spawn {
        return Calculate()
    } {
        Ok(worker) => {
            discard worker
        }
        Err(error) => {
            let value: int := error
            discard value
        }
    }
}
`, "cannot initialize int with TaskSpawnError"},
		"no handle on Err": {`fn F() void {
    match spawn {
        return Calculate()
    } {
        Ok(worker) => {
            discard worker
        }
        Err(error) => {
            discard error
            discard worker
        }
    }
}
`, "undefined variable worker"},
		"creation error not discarded": {`fn F() void {
    let worker := spawn {
        return Calculate()
    }
    discard await worker
}
`, "Result[Task[int], TaskSpawnError]"},
	} {
		t.Run(name, func(t *testing.T) {
			errors := strings.Join(spawnBlockErrors(t, check.body), "\n")
			if !strings.Contains(errors, check.want) {
				t.Fatalf("missing %q in:\n%s", check.want, errors)
			}
		})
	}
}
