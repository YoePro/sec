package governance

import (
	"fmt"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
)

type MigrationReportPrivacyRoot struct{ Name, Path string }
type MigrationReportRedaction struct {
	Pointer        string   `json:"pointer"`
	OriginalSHA256 string   `json:"original_sha256"`
	Variables      []string `json:"variables"`
}

var migrationReportVariable = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)

func validateMigrationReportPrivacy(roots []MigrationReportPrivacyRoot) error {
	for _, root := range roots {
		if !migrationReportVariable.MatchString(root.Name) || !filepath.IsAbs(root.Path) || filepath.Clean(root.Path) == string(filepath.Separator) {
			return fmt.Errorf("report privacy roots require a named variable and an absolute non-root directory")
		}
	}
	return nil
}

// redactMigrationReport changes only the diagnostic artifact, never source or
// candidate bytes. Known private roots become named variables; every affected
// report string retains an exact original hash and a report JSON-pointer record.
// This is an explicit reporting deviation, not an unreported semantic rewrite.
// Contract: governance/governance-schema-v2.md §12; codex.md private-path policy.
func redactMigrationReport(report *MigrationReport, roots []MigrationReportPrivacyRoot) {
	if len(roots) == 0 {
		return
	}
	ordered := append([]MigrationReportPrivacyRoot(nil), roots...)
	for i := range ordered {
		ordered[i].Path = filepath.Clean(ordered[i].Path)
	}
	sort.SliceStable(ordered, func(i, j int) bool { return len(ordered[i].Path) > len(ordered[j].Path) })
	redactions := []MigrationReportRedaction{}
	var visit func(reflect.Value, string)
	visit = func(value reflect.Value, pointer string) {
		switch value.Kind() {
		case reflect.Pointer:
			if !value.IsNil() {
				visit(value.Elem(), pointer)
			}
		case reflect.Struct:
			for i := 0; i < value.NumField(); i++ {
				field := value.Type().Field(i)
				name := strings.Split(field.Tag.Get("json"), ",")[0]
				if name == "-" {
					continue
				}
				if name == "" {
					name = field.Name
				}
				if value.Field(i).CanSet() {
					visit(value.Field(i), migrationReportPointer(pointer, name))
				}
			}
		case reflect.Slice:
			for i := 0; i < value.Len(); i++ {
				visit(value.Index(i), migrationReportNumber(pointer, i))
			}
		case reflect.String:
			original := value.String()
			updated := original
			variables := []string{}
			for _, root := range ordered {
				variable := "${" + root.Name + "}"
				changed := false
				for _, pattern := range []string{root.Path, strings.ReplaceAll(strings.ReplaceAll(root.Path, "~", "~0"), "/", "~1")} {
					if strings.Contains(updated, pattern) {
						updated = strings.ReplaceAll(updated, pattern, variable)
						changed = true
					}
				}
				if changed {
					variables = append(variables, root.Name)
				}
			}
			if updated != original {
				value.SetString(updated)
				redactions = append(redactions, MigrationReportRedaction{Pointer: pointer, OriginalSHA256: migrationSourceHash([]byte(original)), Variables: variables})
			}
		}
	}
	visit(reflect.ValueOf(report).Elem(), "")
	report.Redactions = append(report.Redactions, redactions...)
}
