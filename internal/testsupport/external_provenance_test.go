package testsupport

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestExternalVersionProcessFixture(t *testing.T) {
	if len(os.Args) < 2 || !strings.HasPrefix(os.Args[len(os.Args)-1], "external-version=") {
		return
	}
	switch strings.TrimPrefix(os.Args[len(os.Args)-1], "external-version=") {
	case "good":
		fmt.Println("fixture tool revision 1")
	case "new":
		fmt.Println("fixture tool revision 2")
	case "empty":
	case "failure":
		fmt.Println("misleading version 1")
		os.Exit(1)
	case "large":
		fmt.Print(strings.Repeat("x", 65<<10))
	case "timeout":
		time.Sleep(time.Minute)
	}
	os.Exit(0)
}

func TestExternalToolCaptureAndReplay(t *testing.T) {
	tool, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	capture := func(mode string) (ExternalToolEvidence, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if mode == "timeout" {
			cancel()
			ctx, cancel = context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()
		}
		return CaptureExternalTool(ctx, "fixture-verifier", "llvm", tool, "-test.run=^TestExternalVersionProcessFixture$", "--", "external-version="+mode)
	}
	original, err := capture("good")
	if err != nil || original.Version != "fixture tool revision 1" {
		t.Fatal(original, err)
	}
	again, err := capture("good")
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckExternalTools([]ExternalToolEvidence{original}, []ExternalToolEvidence{again}); err != nil {
		t.Fatal(err)
	}
	changed, err := capture("new")
	if err != nil {
		t.Fatal(err)
	}
	if CheckExternalTools([]ExternalToolEvidence{original}, []ExternalToolEvidence{changed}) == nil {
		t.Fatal("version drift accepted")
	}
	for _, mode := range []string{"empty", "failure", "large", "timeout"} {
		got, err := capture(mode)
		if err == nil || got != (ExternalToolEvidence{}) {
			t.Fatal(mode, "incomplete query published evidence", got, err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	for _, path := range []string{"relative-tool", filepath.Join(t.TempDir(), "missing")} {
		if got, err := CaptureExternalTool(ctx, "tool", "llvm", path, "--version"); err == nil || got != (ExternalToolEvidence{}) {
			t.Fatal("missing/unresolved executable", got, err)
		}
	}
	if _, err := CaptureExternalTool(context.Background(), "tool", "llvm", tool, "--version"); err == nil {
		t.Fatal("unbounded query")
	}
	if _, err := CaptureExternalTool(nil, "tool", "llvm", tool, "--version"); err == nil {
		t.Fatal("nil context")
	}
	// Digest changes must remain observable even if the version string is unchanged.
	rebuilt := original
	rebuilt.ExecutableSHA256 = strings.Repeat("a", 64)
	if CheckExternalTools([]ExternalToolEvidence{original}, []ExternalToolEvidence{rebuilt}) == nil {
		t.Fatal("rebuilt executable hidden by version text")
	}
}

func TestExternalEvidenceValidationAndVersionMatrix(t *testing.T) {
	first := ExternalToolEvidence{ID: "llvm", Kind: "llvm", Version: "LLVM 1", ExecutableSHA256: strings.Repeat("a", 64)}
	second := first
	second.Version = "LLVM 2"
	second.ExecutableSHA256 = strings.Repeat("b", 64)
	for _, bad := range []ExternalToolEvidence{{}, {ID: "x", Kind: "unknown", Version: "1", ExecutableSHA256: strings.Repeat("a", 64)}, {ID: "x", Kind: "llvm", Version: "1", ExecutableSHA256: "latest"}} {
		if CheckExternalTools([]ExternalToolEvidence{first}, []ExternalToolEvidence{bad}) == nil {
			t.Fatal("invalid evidence")
		}
	}
	if CheckExternalTools(nil, nil) == nil {
		t.Fatal("absent evidence accepted")
	}
	if CheckExternalTools([]ExternalToolEvidence{first, first}, []ExternalToolEvidence{first}) == nil {
		t.Fatal("duplicate identities")
	}
	cases := []ExternalVersionCase{{CaseID: "old", Tools: []ExternalToolEvidence{first}}, {CaseID: "new", Tools: []ExternalToolEvidence{second}}}
	if CheckExternalVersionMatrix(cases) == nil {
		t.Fatal("unexplained version variation accepted")
	}
	for i := range cases {
		cases[i].Dimensions = map[string]string{"external-version/llvm": cases[i].Tools[0].ExecutableSHA256}
	}
	if err := CheckExternalVersionMatrix(cases); err != nil {
		t.Fatal(err)
	}
	cases[1].Dimensions["external-version/llvm"] = first.ExecutableSHA256
	if CheckExternalVersionMatrix(cases) == nil {
		t.Fatal("incorrect version dimension accepted")
	}
	cases[1].Dimensions = map[string]string{"external-version/missing": second.ExecutableSHA256}
	if CheckExternalVersionMatrix(cases) == nil {
		t.Fatal("unbound version dimension accepted")
	}
	if CheckExternalVersionMatrix(nil) == nil {
		t.Fatal("empty matrix")
	}
	conflict := second
	conflict.ExecutableSHA256 = first.ExecutableSHA256
	if CheckExternalVersionMatrix([]ExternalVersionCase{{CaseID: "one", Tools: []ExternalToolEvidence{first}}, {CaseID: "two", Tools: []ExternalToolEvidence{conflict}}}) == nil {
		t.Fatal("same executable with conflicting version accepted")
	}
	cases[1] = cases[0]
	if CheckExternalVersionMatrix(cases) == nil {
		t.Fatal("duplicate executions")
	}
	other := first
	other.ID = "linker"
	other.Kind = "linker"
	if err := CheckExternalTools([]ExternalToolEvidence{first, other}, []ExternalToolEvidence{other, first}); err != nil {
		t.Fatal("order-dependent tool evidence", err)
	}
	// The actual host tool is queried only by an explicitly optional integration
	// test below; these fixtures never certify a native target capability.
}
