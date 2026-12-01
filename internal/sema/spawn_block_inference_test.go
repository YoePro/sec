package sema

import (
	"strings"
	"testing"
)

const spawnBlockInferencePrelude = `module main

type LoadError enum error { Failed }

type Token struct {
    id: int,
}

impl Token {
    free {
    }
}

fn Calculate() int {
    return 42
}

fn Load() Result[int, LoadError] {
    return Ok(1)
}

`

func spawnBlockErrors(t *testing.T, body string) []string {
	t.Helper()
	var messages []string
	for _, err := range analyzeSourceRaw(t, spawnBlockInferencePrelude+body+"\nfn main() int {\n    return 0\n}\n") {
		messages = append(messages, err.Message)
	}
	return messages
}

// MD-133: a task or thread spawn block infers its complete normal result T
// from its own explicit value-bearing returns; the raw creation result is
// Result[Task[T], TaskSpawnError] (or the thread form). Literals are shaped
// against a typed return, nested callables do not contribute, an owning local
// transfers by ordinary return, a Result keeps its full type, and a naked try
// uses the child's own channel once a typed return establishes it. A
// terminating path needs no value and a diverging body without value
// returns stays void.
// Rules: rules/concurrency/spawn.md §§ 2, 3A(1)-(7), 25(5).
func TestSpawnBlockReturnInference(t *testing.T) {
	for name, body := range map[string]string{
		"T05 task call":         "fn F() Result[Task[int], TaskSpawnError] {\n    return spawn {\n        return Calculate()\n    }\n}\n",
		"T06 explicit task":     "fn F() Result[Task[int], TaskSpawnError] {\n    return spawn task {\n        return Calculate()\n    }\n}\n",
		"T06 thread":            "fn F() Result[Thread[int], ThreadSpawnError] {\n    return spawn thread {\n        return Calculate()\n    }\n}\n",
		"T10 literal":           "fn F() Result[Task[int], TaskSpawnError] {\n    return spawn {\n        return 40 + 2\n    }\n}\n",
		"T11 typed local":       "fn F() Result[Task[int64], TaskSpawnError] {\n    return spawn {\n        let value: int64 := 7\n        return value\n    }\n}\n",
		"T16 two paths":         "fn F() Result[Task[int], TaskSpawnError] {\n    return spawn {\n        if Calculate() > 1 {\n            return 1\n        }\n        return Calculate()\n    }\n}\n",
		"T22 nested lambda":     "fn F() Result[Task[void], TaskSpawnError] {\n    return spawn {\n        let f := fn() int { return 1 }\n        discard f()\n    }\n}\n",
		"T25 owning local":      "fn F() Result[Task[Token], TaskSpawnError] {\n    return spawn {\n        let t := Token { id: 1 }\n        return t\n    }\n}\n",
		"T29 nested Result":     "fn F() Result[Task[Result[int, LoadError]], TaskSpawnError] {\n    return spawn {\n        return Load()\n    }\n}\n",
		"T20 panic path":        "fn F() Result[Task[int], TaskSpawnError] {\n    return spawn {\n        if Calculate() > 1 {\n            return 1\n        }\n        panic \"no value\"\n    }\n}\n",
		"T21 diverging void":    "fn F() Result[Task[void], TaskSpawnError] {\n    return spawn {\n        while true {\n        }\n    }\n}\n",
		"T30 child try channel": "fn F() Result[Task[Result[int, LoadError]], TaskSpawnError] {\n    return spawn {\n        let v := try Load()\n        if v > 1 {\n            return Load()\n        }\n        return Ok(v)\n    }\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			if errors := spawnBlockErrors(t, body); len(errors) != 0 {
				t.Fatalf("rejected: %v", errors)
			}
		})
	}
}

// Conflicting types, a bare return beside a value return, a missing value on
// a reachable path, a parent-only error channel and a return value with no
// type of its own are mandatory diagnostics; none is resolved by coercion,
// wrapping or a void default (T17-T19, T31, T32).
// Rules: rules/concurrency/spawn.md § 3A(3)-(4); rules/errors/errorhandling.md § 12.
func TestSpawnBlockReturnInferenceDiagnostics(t *testing.T) {
	for name, test := range map[string]struct{ body, want string }{
		"T17 conflict":       {"fn F() Result[Task[int], TaskSpawnError] {\n    return spawn {\n        if Calculate() > 1 {\n            return 3\n        }\n        return \"text\"\n    }\n}\n", "spawn block must return string, got int"},
		"T18 bare and value": {"fn F() Result[Task[int], TaskSpawnError] {\n    return spawn {\n        if Calculate() > 1 {\n            return\n        }\n        return Calculate()\n    }\n}\n", "spawn block must return int"},
		"T19 fallthrough":    {"fn F() Result[Task[int], TaskSpawnError] {\n    return spawn {\n        if Calculate() > 1 {\n            return 3\n        }\n    }\n}\n", "spawn block must return int"},
		"T31 parent channel": {"fn F() Result[Task[int], TaskSpawnError] {\n    return spawn {\n        let v := try Load()\n        return v\n    }\n}\n", "bodyless try propagates LoadError"},
		"T32 None":           {"fn F() Result[Task[int], TaskSpawnError] {\n    return spawn {\n        return None\n    }\n}\n", "cannot infer the result type of this spawn block from None"},
		"T32 Ok":             {"fn F() Result[Task[int], TaskSpawnError] {\n    return spawn {\n        return Ok(1)\n    }\n}\n", "cannot infer the result type of this spawn block from Ok(1)"},
	} {
		t.Run(name, func(t *testing.T) {
			errors := spawnBlockErrors(t, test.body)
			if len(errors) == 0 || !strings.Contains(errors[0], test.want) {
				t.Fatalf("want %q first, got %v", test.want, errors)
			}
		})
	}
}
