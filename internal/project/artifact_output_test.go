package project

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

const outputManifest = `[build]
profile = "debug"
[variant.linux]
os = "linux"
[variant.windows]
os = "windows"
[target.app]
variants = ["linux"]
[target.tool]
variants = ["linux"]
`

func withOutput(output, extra string) string {
	return strings.Replace(outputManifest, "[target.app]\n", "[target.app]\noutput = "+output+"\n", 1) + extra
}

// projects.md § 26(7)–(8): only a path inside the Project is an output path.
func TestOutputPathSpelling(t *testing.T) {
	for _, valid := range []string{`"bin/myapp"`, `"myapp"`, `"out/v1..2/my app"`, `"./bin/app"`} {
		if problems := ValidateOutputPaths(withOutput(valid, ""), ""); len(problems) != 0 {
			t.Errorf("%s rejected: %v", valid, problems)
		}
	}
	for _, invalid := range []string{`"/opt/myapp"`, `"../../myapp"`, `"bin/../myapp"`, `".."`, `"C:/app"`, `"C:app"`, `'bin\app'`, `'\\server\app'`, `""`, `" "`, `"bin/"`, `"."`, `".sec/sec.toml"`, `"cmd/main.sec"`, `3`} {
		problems := ValidateOutputPaths(withOutput(invalid, ""), "")
		if len(problems) != 1 || problems[0].ID != diagnostics.ConfigurationOutputPathInvalid || problems[0].Line != 8 || !strings.Contains(problems[0].Message, "target.app.output") {
			t.Errorf("%s: %v", invalid, problems)
		}
	}
}

// projects.md § 26(9): no two artifacts of the Project share a path.
func TestOutputPathCollisions(t *testing.T) {
	for _, test := range []struct{ name, text, profile, want string }{
		{"platform names differ", strings.Replace(withOutput(`"bin/app"`, ""), `["linux"]`, `["linux", "windows"]`, 1), "", ""},
		{"two variants", strings.Replace(withOutput(`"bin/app"`, "[variant.other]\nos = \"linux\"\n"), `["linux"]`, `["linux", "other"]`, 1), "", "Variant other"},
		{"two profiles", withOutput(`"bin/app"`, "[profile.release]\n"), "", "profile release"},
		{"invocation profile", withOutput(`"bin/app"`, ""), "release", "profile release"},
		{"other target", withOutput(`"bin/tool/linux/debug/tool"`, ""), "", "is also the output of Target tool"},
		{"letter case", withOutput(`"bin/Tool/linux/debug/TOOL"`, ""), "", "is also the output of Target tool"},
		{"directory", withOutput(`"bin/tool"`, ""), "", "one path is a directory of the other"},
		{"derived path", withOutput(`"bin/app/linux/debug/app"`, ""), "", ""},
		{"two fixed outputs", strings.Replace(withOutput(`"bin/x"`, ""), "[target.tool]\n", "[target.tool]\noutput = \"./bin/x\"\n", 1), "", "Target tool"},
	} {
		t.Run(test.name, func(t *testing.T) {
			problems := ValidateOutputPaths(test.text, test.profile)
			if test.want == "" {
				if len(problems) != 0 {
					t.Fatal(problems)
				}
				return
			}
			if len(problems) == 0 || problems[0].ID != diagnostics.ConfigurationOutputPathCollision || !strings.Contains(problems[0].Message, test.want) {
				t.Fatalf("want %q, got %v", test.want, problems)
			}
		})
	}
}

// projects.md § 26(1), (3), (7): derived and fixed paths, with the platform's
// file-name extension.
func TestArtifactPath(t *testing.T) {
	artifact := Artifact{Target: "app", Variant: "v", Profile: "debug", OS: "linux", Name: "tool"}
	if got := artifact.Path(); got != "bin/app/v/debug/tool" {
		t.Fatal(got)
	}
	artifact.OS, artifact.Output = "windows", "./out/tool"
	if got := artifact.Path(); got != "out/tool.exe" {
		t.Fatal(got)
	}
}

// projects.md § 26(8), (10): the real destination stays inside the Project,
// also through links, and nothing is written before that is verified.
func TestPublishArtifact(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	staged := filepath.Join(outside, "staged")
	if err := os.WriteFile(staged, []byte("new"), 0o755); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := PublishArtifact(root, "bin/app/tool", staged); err != nil {
			t.Fatal(err)
		}
	}
	info, err := os.Stat(filepath.Join(root, "bin", "app", "tool"))
	if err != nil || runtime.GOOS != "windows" && info.Mode().Perm()&0o100 == 0 {
		t.Fatalf("artifact = %v, %v", info, err)
	}
	if entries, _ := os.ReadDir(filepath.Join(root, "bin", "app")); len(entries) != 1 {
		t.Fatalf("partial file left behind: %v", entries)
	}
	if err := PublishArtifact(root, "bin/app", staged); err == nil {
		t.Fatal("a directory was replaced")
	}
	if err := PublishArtifact(root, "bin/app/tool/x", staged); err == nil {
		t.Fatal("a file was used as a directory")
	}
	victim := filepath.Join(outside, "victim")
	if err := os.WriteFile(victim, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	for link, to := range map[string]string{"away": outside, "file": victim, "dangling": filepath.Join(outside, "none"), "inside": "bin"} {
		if err := os.Symlink(to, filepath.Join(root, link)); err != nil {
			t.Skip(err)
		}
	}
	for _, path := range []string{"away/victim", "away/new", "file", "dangling", "dangling/x"} {
		if CheckOutputDestination(root, path) == nil || PublishArtifact(root, path, staged) == nil {
			t.Errorf("%s was accepted", path)
		}
	}
	if data, _ := os.ReadFile(victim); string(data) != "old" {
		t.Fatal("a file outside the Project was written")
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 2 {
		t.Fatalf("files were created outside the Project: %v", entries)
	}
	if err := PublishArtifact(root, "inside/other", staged); err != nil {
		t.Fatalf("a link inside the Project was rejected: %v", err)
	}
}
