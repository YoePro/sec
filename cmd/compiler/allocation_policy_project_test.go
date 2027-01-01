package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// What a program may allocate follows the resolved profile of its plan: the
// project's allocation table and the target's qualified heap. The name of the
// profile decides nothing. Storage that the program supplies itself works on
// every target, except in a project that forbids all allocation, and then no
// allocator is linked.
// Rules: rules/platform/target_profiles.md — §§ 41(3), 41(8)-(9), 41A(2), (10);
// rules/memory/allocation.md — §§ 22(4), 22(7)-(9).
func TestAllocationFollowsTheProjectPolicy(t *testing.T) {
	manifest := `[project]
name = "policy"
uuid = "550e8400-e29b-41d4-a716-446655440000"

[version]
major = 0
minor = 1
revision = 1
build = 0
format = "[major].[minor].[revision]"

[target.app]
kind = "command"
source = "app"
variants = ["v"]

[variant.v]
os = "OS"
arch = "ARCH"
`
	const unqualified = "has no qualified heap provider"
	for _, test := range []struct {
		name, os, arch, table string
		heap, supplied        []string // what the two programs are told; none is accepted
	}{
		{"qualified", "linux", "amd64", "", nil, nil},
		{"unqualified", "linux", "arm64", "", []string{
			"Arena.WithCapacity needs backing from an allocation provider, but linux/arm64",
			"string concatenation (+) requires new storage for the resulting string and needs an allocation context, but linux/arm64 (Variant v) " + unqualified + " (allocation policy hosted)",
			"collection growth needs an allocation context, but linux/arm64 (Variant v) " + unqualified}, nil},
		{"bare metal", "baremetal", "cortex-m4", "", []string{
			"Arena.WithCapacity needs backing", "string concatenation (+) requires new storage", "collection growth needs an allocation context, but baremetal/cortex-m4 (Variant v) " + unqualified + " (allocation policy noalloc)"}, nil},
		// The build profile chooses build options and never an allocator.
		{"bare metal release", "baremetal", "cortex-m4", "profile = \"baremetal\"\n\n[build]\nprofile = \"release\"\n\n[profile.release]\nstrip = true\n", []string{
			"collection growth needs an allocation context, but baremetal/cortex-m4 (Variant v) " + unqualified + " (allocation policy noalloc)"}, nil},
		{"embedded arena without a provider", "baremetal", "cortex-m4", "\n[variant.v.allocation]\nmode = \"embedded-arena\"\n",
			[]string{"no verified default provider"}, []string{"no verified default provider"}},
		{"noalloc", "linux", "amd64", "\n[variant.v.allocation]\nmode = \"noalloc\"\n", []string{`target profile "noalloc" provides none`},
			[]string{"noalloc profile requires an allocation-free reachable graph from main"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			for _, directory := range []string{".sec", "app"} {
				if err := os.Mkdir(filepath.Join(root, directory), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			text := strings.NewReplacer("OS", test.os, "ARCH", test.arch).Replace(manifest) + test.table
			if err := os.WriteFile(filepath.Join(root, ".sec", "sec.toml"), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(root, "app", "main.sec")
			for program, want := range map[string][]string{"heap": test.heap, "supplied": test.supplied} {
				source, err := os.ReadFile("../../testdata/projects/allocation_policy/" + program + ".sec")
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, source, 0o644); err != nil {
					t.Fatal(err)
				}
				_, stderr, code := runCLIForDiagnostics(t, "check", "--target", test.os+"-"+test.arch, path)
				if (code == 0) != (len(want) == 0) {
					t.Errorf("%s: status %d\n%s", program, code, stderr)
				}
				for _, part := range want {
					if !strings.Contains(stderr, part) {
						t.Errorf("%s: %q is missing in\n%s", program, part, stderr)
					}
				}
				if program == "supplied" && test.name == "qualified" {
					runWithoutAllocator(t, path)
				}
			}
		})
	}
}

// runWithoutAllocator builds and runs the program and requires that nothing in
// it refers to an allocator.
// Rules: rules/platform/target_profiles.md — §§ 41(8), 41A(4).
func runWithoutAllocator(t *testing.T, path string) {
	t.Helper()
	bin := os.Getenv("SEC_MLIR_BIN")
	if bin == "" {
		return
	}
	program := filepath.Join(t.TempDir(), "supplied")
	if _, stderr, code := runCLIForDiagnostics(t, "build", path, "-o", program, "--keep-llvm", "--mlir-bin", bin); code != 0 {
		t.Fatalf("build: status %d\n%s", code, stderr)
	}
	if output, err := exec.Command(program).CombinedOutput(); err != nil {
		t.Errorf("run: %v\n%s", err, output)
	}
	text, err := os.ReadFile(program + ".ll")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(text), "@malloc") || strings.Contains(string(text), "@free") {
		t.Error("the program refers to an allocator it does not need")
	}
}
