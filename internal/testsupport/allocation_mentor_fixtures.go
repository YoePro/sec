package testsupport

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// AllocationMentorFixture describes one source-backed diagnostic acceptance
// case shared by semantic analysis, the CLI and LSP consumers.
// Rules: rules/memory/allocation.md — §§28–30.
type AllocationMentorFixture struct {
	Name, File, ID, Target string
	Message, Help          []string
	Source                 string `json:"-"`
}

// LoadAllocationMentorFixtures loads the same seven-category contract for all
// consumers. It supplies test inputs, never a second diagnostic implementation.
// Rules: rules/memory/allocation.md — §§28–30.
func LoadAllocationMentorFixtures(root string) ([]AllocationMentorFixture, error) {
	data, err := os.ReadFile(filepath.Join(root, "cases.json"))
	if err != nil {
		return nil, err
	}
	var fixtures []AllocationMentorFixture
	if err := json.Unmarshal(data, &fixtures); err != nil {
		return nil, err
	}
	for index := range fixtures {
		fixture := &fixtures[index]
		fixture.File = filepath.Join(root, fixture.File)
		source, err := os.ReadFile(fixture.File)
		if err != nil {
			return nil, err
		}
		fixture.Source = string(source)
	}
	return fixtures, nil
}
