package sourceimports

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	platformtarget "sec/internal/platform/target"
)

// `#target` and file-level `@target` choose files alike, and a selector that is
// not written restricts nothing.
// Rules: rules/foundations/attributes.md — §§ 15, 17, 25; rules/platform/platform_model.md — § 22.
func TestTargetSourcesFollowTheirDirectives(t *testing.T) {
	root := t.TempDir()
	texts := map[string]string{
		"all.sec":      "module m\n",
		"mention.sec":  "module m\n// see @target and #target\n",
		"legacy.sec":   "#target(os: \"linux\", arch: \"amd64\")\nmodule m\n",
		"any.sec":      "#target(os: \"linux\", arch: \"any\")\nmodule m\n",
		"os.sec":       "@target(os: \"linux\")\nmodule m\n",
		"arch.sec":     "@target(arch: \"arm64\")\nmodule m\n",
		"windows.sec":  "@target(os: \"windows\", arch: \"amd64\")\nmodule m\n",
		"declared.sec": "module m\n\n@target(os: \"windows\")\nfn F() int { return 1 }\n",
		"absent.sec":   "",
	}
	files := []string{}
	for name, text := range texts {
		file := filepath.Join(root, name)
		if files = append(files, file); text == "" {
			continue
		}
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	slices.Sort(files)
	for _, test := range []struct {
		target platformtarget.Target
		want   []string
	}{
		{platformtarget.Target{OS: "linux", Arch: "amd64"}, []string{"absent.sec", "all.sec", "any.sec", "declared.sec", "legacy.sec", "mention.sec", "os.sec"}},
		{platformtarget.Target{OS: "linux", Arch: "arm64"}, []string{"absent.sec", "all.sec", "any.sec", "arch.sec", "declared.sec", "mention.sec", "os.sec"}},
		{platformtarget.Target{OS: "windows", Arch: "amd64"}, []string{"absent.sec", "all.sec", "declared.sec", "mention.sec", "windows.sec"}},
	} {
		got := []string{}
		for _, file := range TargetSources(files, test.target, os.ReadFile) {
			got = append(got, filepath.Base(file))
		}
		if !slices.Equal(got, test.want) {
			t.Errorf("%v = %v, want %v", test.target, got, test.want)
		}
	}
}
