package planning

import (
	"path/filepath"
	"strings"
	"testing"

	platformtarget "sec/internal/platform/target"
)

// TestRequestBuildInfoUsesSelectedProfile prevents a manifest default from
// replacing the actual invocation profile in compile-time metadata.
// Rules: rules/compiler/compiler_known_members.md §113B(1)-(4);
// rules/projects/projects.md §§22,25; rules/tooling/cli.md §12.5.
func TestRequestBuildInfoUsesSelectedProfile(t *testing.T) {
	root := writeProject(t, map[string]string{".sec/sec.toml": planManifest, "main.sec": planSource})
	request := ForSources([]string{filepath.Join(root, "main.sec")}, platformtarget.Target{OS: "linux", Arch: "amd64"})
	if info := request.BuildInfo(); info == nil || info.BuildProfile != "debug" {
		t.Fatal(info)
	}
	request.BuildProfile = "checked"
	if info := request.BuildInfo(); info == nil || info.BuildProfile != "checked" || info.VersionBuild != 4 {
		t.Fatal("invocation profile or stored version lost", info)
	}
	request.Manifest = strings.Replace(request.Manifest, "profile = \"debug\"", "", 1)
	if info := request.BuildInfo(); info == nil || info.BuildProfile != "checked" {
		t.Fatal("explicit profile depended on a manifest default", info)
	}
}
