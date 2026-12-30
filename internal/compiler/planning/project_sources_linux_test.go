package planning

import (
	"path/filepath"
	"syscall"
	"testing"

	"sec/internal/project/selection"
)

// Non-regular source names must not be opened while collecting file targets.
// Rules: rules/tooling/cli.md §12.2.3; rules/projects/projects.md §§13-15.
func TestProjectSourceRegistryNeverReadsNamedPipes(t *testing.T) {
	request, root := sourceRegistryFixture(t)
	if err := syscall.Mkfifo(filepath.Join(root, "pipe_test.sec"), 0600); err != nil {
		t.Fatal(err)
	}
	registry, err := request.ProjectSourceRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Select(selection.Request{Files: []string{"pipe_test.sec"}, TestsOnly: true}); err == nil {
		t.Fatal("named pipe became a source")
	}
}
