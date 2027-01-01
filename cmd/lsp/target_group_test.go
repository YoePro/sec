package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	platformtarget "sec/internal/platform/target"
)

// The editor selects source as the commands do: a sibling file that #target
// excludes only explains what is missing, the imports of an excluded group
// are not resolved, and a changed target or group changes the analysis. Hover
// names the whole condition of an excluded member.
// Rules: rules/foundations/attributes.md — §§ 16.1, 24, 31, 79, 81; MD-163 T02, T05, T07, T10.
func TestLSPTargetGroups(t *testing.T) {
	root := t.TempDir()
	host := platformtarget.Host()
	other := "windows"
	if host.OS == other {
		other = "linux"
	}
	source := `module main

@target(os: "OTHER") {
    import "missing/group"

    @when(config.audit)
    fn Member() void {
    }
}

fn main() int {
    return Native()
}
`
	source = strings.ReplaceAll(source, "OTHER", other)
	path := filepath.Join(root, "main.sec")
	files := map[string]string{
		".sec/sec.toml": "[project]\nname = \"groups\"\n\n[parameters]\naudit = true\n",
		"main.sec":      source,
		"native.sec":    "#target(os: \"" + other + "\")\n\nmodule main\n\nfn Native() int {\n    return 1\n}\n",
	}
	for name, text := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	uri := uriFromPath(path)
	overlay := func(native string) sourceOverlay {
		return sourceOverlay{Sources: map[string]string{normalizedSourcePath(filepath.Join(root, "native.sec")): native}}
	}
	reported := analyze(uri, source, overlay(files["native.sec"]))
	if len(reported) != 1 || reported[0].Code != diagnostics.NoActiveVariant || !strings.Contains(reported[0].Message, `os = "`+other+`"`) {
		t.Errorf("excluded sibling: %+v", reported)
	}
	hover, ok := hoverForSource(uri, source, offsetPosition(source, strings.Index(source, "Member")))
	if !ok || !strings.Contains(hover.Contents.Value, "`os = \""+other+"\"`") || !strings.Contains(hover.Contents.Value, "`when config.audit`") {
		t.Errorf("excluded member hover = %q", hover.Contents.Value)
	}
	for name, native := range map[string]string{
		"target removed":   strings.Replace(files["native.sec"], "#target(os: \""+other+"\")\n\n", "", 1),
		"target wildcard":  strings.Replace(files["native.sec"], "os: \""+other+"\"", "arch: \"any\"", 1),
		"group around one": "module main\n\n@target(os: \"" + host.OS + "\") {\n    fn Native() int {\n        return 1\n    }\n}\n",
	} {
		if reported := analyze(uri, source, overlay(native)); len(reported) != 0 {
			t.Errorf("%s: %+v", name, reported)
		}
	}
	if reported := analyze(uri, strings.Replace(source, `@target(os: "`+other, `@target(os: "`+host.OS, 1), overlay(files["native.sec"])); !strings.Contains(joinMessages(reported), "missing/group") {
		t.Errorf("an active group resolves its imports: %+v", reported)
	}
}

func joinMessages(reported []diagnostic) string {
	messages := []string{}
	for _, item := range reported {
		messages = append(messages, item.Message)
	}
	return strings.Join(messages, "\n")
}

// #target is completed where a file directive may stand, with the selectors
// of @target, and the old file-level form has a quick fix.
// Rules: rules/foundations/attributes.md — §§ 15, 81, 82(4); rules/tooling/lsp.md — "Completion", "Code actions".
func TestLSPFileTargetEditing(t *testing.T) {
	for source, want := range map[string]string{
		"// header\n#|\nmodule main\n":                "target",
		"module main\n\n#|\n":                         "",
		"#target(|\nmodule main\n":                    "os,arch,cpu,device,board",
		"#target(os: \"linux\", |\nmodule main\n":     "arch,cpu,device,board",
		"#target(os: \"li|\nmodule main\n":            "linux",
		"#noAlloc(|\nmodule main\n":                   "",
		"module main\n\n@target(os: \"linux\", |\n\n": "arch,cpu,device,board",
	} {
		offset := strings.Index(source, "|")
		items, ok := attributeCompletionItems(source[:offset]+source[offset+1:], offset)
		labels := []string{}
		for _, item := range items {
			labels = append(labels, item.Label)
		}
		if got := strings.Join(labels, ","); !ok || got != want {
			t.Errorf("%q completes %q, want %q", source, got, want)
		}
	}
	source := "@target(os: \"linux\")\nmodule main\n"
	reported := analyze("file:///former.sec", source)
	actions := attributeCodeActions("file:///former.sec", source, reported)
	if len(actions) != 1 || len(actions[0].Edit.Changes["file:///former.sec"]) != 1 || actions[0].Edit.Changes["file:///former.sec"][0].NewText != "#" {
		t.Errorf("former file target: %+v, actions %+v", reported, actions)
	}
	source = "#target(os: \"linux\")\nmodule main\n"
	if hover, ok := hoverForSource("file:///former.sec", source, offsetPosition(source, 2)); !ok || !strings.Contains(hover.Contents.Value, "**#target**") {
		t.Errorf("#target hover = %q", hover.Contents.Value)
	}
}
