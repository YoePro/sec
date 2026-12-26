package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"

	"sec/internal/testsupport"
)

// utf8Corners are the bytes at which RFC 3629 § 4 changes its answer.
var utf8Corners = []byte{0x00, 0x41, 0x7F, 0x80, 0x8F, 0x90, 0x9F, 0xA0, 0xBF, 0xC0, 0xC1, 0xC2, 0xDF, 0xE0, 0xE1, 0xEC, 0xED, 0xEE, 0xEF, 0xF0, 0xF1, 0xF3, 0xF4, 0xF5, 0xFF}

// firstMalformed is the independent answer: the start of the first malformed
// sequence according to unicode/utf8, or -1 for valid text.
// Rules: rules/library/core-library.md — § 5.2.
func firstMalformed(data []byte) int {
	for at := 0; at < len(data); {
		_, width := utf8.DecodeRune(data[at:])
		if width == 1 && data[at] >= utf8.RuneSelf {
			return at
		}
		at += width
	}
	return -1
}

// string.FromByteArray agrees with unicode/utf8 on every sequence of zero to
// four corner bytes (over 400 000): valid text keeps its bytes and malformed
// text reports the exact offset. Each first byte has its own digest, so a
// failure names the lead byte.
// Rules: rules/library/core-library.md — § 5.2;
// rules/compiler/compiler_known_members.md — "Internal core string materialization" (MD-091).
func TestUtf8DecodingMatchesIndependentOracle(t *testing.T) {
	count := len(utf8Corners)
	digests := make([]string, count)
	for lead := range utf8Corners {
		digest := uint64(0)
		for combination := 0; combination < count*count*count; combination++ {
			data := []byte{utf8Corners[lead], utf8Corners[combination/count/count], utf8Corners[combination/count%count], utf8Corners[combination%count]}
			for length := 0; length <= 4; length++ {
				if length < 4 && combination%count != 0 {
					continue
				}
				verdict := uint64(7)
				if at := firstMalformed(data[:length]); at >= 0 {
					verdict = uint64(at)
				}
				digest = (digest*31 + verdict) % 1000003
			}
		}
		digests[lead] = fmt.Sprint(digest)
	}
	corners := make([]string, count)
	for index, corner := range utf8Corners {
		corners[index] = fmt.Sprint(corner)
	}
	source := strings.NewReplacer("COUNT", fmt.Sprint(count), "CORNERS", strings.Join(corners, ", "), "DIGESTS", strings.Join(digests, ", ")).Replace(`module main

fn Verdict(data: ref byte[]) uint {
    match string.FromByteArray(data) {
        Ok(text) => {
            let mut index: uint := 0
            for value in data {
                if text.ByteAt(index) != value {
                    return 9
                }
                index += 1
            }
            return 7
        }
        Err(problem) => {
            match problem {
                StringError.InvalidUtf8(offset) => {
                    return offset
                }
                _ => {
                    return 8
                }
            }
        }
    }
}

fn main() int {
    let corners: byte[COUNT] := [CORNERS]
    let digests: uint[COUNT] := [DIGESTS]
    for lead in 0..<COUNT {
        let mut digest: uint := 0
        for second in 0..<COUNT {
            for third in 0..<COUNT {
                for fourth in 0..<COUNT {
                    let data: byte[4] := [corners[lead], corners[second], corners[third], corners[fourth]]
                    if fourth == 0 {
                        digest = (digest * 31 + Verdict(ref data[0..<0])) % 1000003
                        digest = (digest * 31 + Verdict(ref data[0..<1])) % 1000003
                        digest = (digest * 31 + Verdict(ref data[0..<2])) % 1000003
                        digest = (digest * 31 + Verdict(ref data[0..<3])) % 1000003
                    }
                    digest = (digest * 31 + Verdict(ref data[..])) % 1000003
                }
            }
        }
        if digest != digests[lead] {
            return lead + 1
        }
    }
    return 0
}
`)
	path := filepath.Join(t.TempDir(), "main.sec")
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runNativeProgram(t, path); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() > 0 && exit.ExitCode() <= count {
			t.Fatalf("decoding of a sequence starting with %#02x differs from unicode/utf8", utf8Corners[exit.ExitCode()-1])
		}
		t.Fatal(err)
	}
}

// A refused allocation is Err(StringError.Allocation(OutOfMemory)) for both
// array constructors and StringView.ToString; malformed bytes are reported before any allocation, and
// the empty text needs none.
// Rules: rules/library/core-library.md — § 5.2; rules/memory/allocation.md — § 10(7).
func TestStringArrayConstructorsReportRefusedAllocation(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil || runtime.GOOS != "linux" {
		t.Skip("needs clang and an interposable malloc")
	}
	program := `module main

fn Outcome(result: Result[string, StringError]) int {
    match result {
        Ok(_) => {
            return 1
        }
        Err(problem) => {
            match problem {
                StringError.Allocation(reason) => {
                    if reason == AllocationError.OutOfMemory {
                        return 2
                    }
                    return 3
                }
                StringError.InvalidUtf8(offset) => {
                    if offset == 1 {
                        return 4
                    }
                    return 5
                }
                _ => {
                    return 6
                }
            }
        }
    }
}

fn main() int {
    let valid: byte[2] := [65, 66]
    let malformed: byte[2] := [65, 0xFF]
    let runes: rune[2] := ['a', 'b']
    let empty: byte[] := []
    if Outcome(string.FromByteArray(ref valid)) != 2 {
        return 1
    }
    if Outcome(string.FromByteArray(ref malformed)) != 4 {
        return 2
    }
    if Outcome(string.FromRuneArray(ref runes)) != 2 {
        return 3
    }
    if Outcome(string.FromByteArray(ref empty)) != 1 {
        return 4
    }
    let source := "aΩb"
    if Outcome(source[1..].ToString()) != 2 {
        return 5
    }
    return 0
}
`
	if err := runWithRefusedArenaChunk(t, program); err != nil {
		t.Fatalf("status = %v, want 0 (another status names the failing case)", err)
	}
}
