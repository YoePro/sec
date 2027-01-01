package planning

import (
	"strings"
	"testing"

	"sec/internal/modules"
)

// Test scope consumes the active canonical production import graph. Observation
// neither reinterprets path spellings nor changes the loader's module identity.
// Rules: rules/tooling/cli.md — §12.3.2; rules/projects/modules.md — §§9–14.
func TestImportsResolvedObserver(t *testing.T) {
	root := writeProject(t, map[string]string{
		".sec/sec.toml":     importProject,
		"app/app.sec":       "module app\nimport alias \"orders\"\n@target(os: \"windows\")\nimport \"absent\"\nfn Main() int { return alias.Total() }\n",
		"orders/orders.sec": "module orders\nimport \"rates\"\nfn Total() int { return rates.Rate() }\n",
		"rates/rates.sec":   "module rates\nfn Rate() int { return 3 }\n",
	})
	var observed []string
	program, issues := loadImports(root, nil, func(imports *Imports) {
		imports.Resolved = func(identity modules.ModuleIdentity) {
			if identity.ImportRootIdentity == "" {
				t.Fatal("resolved module without canonical ownership")
			}
			observed = append(observed, identity.CanonicalImportPath)
			identity.CanonicalImportPath = "must-not-escape"
		}
	})
	if len(issues) != 0 || strings.Join(observed, " ") != "orders rates" {
		t.Fatal(observed, issues)
	}
	if got := functions(program); got != "Main orders.Total rates.Rate" {
		t.Fatal("observer changed module assembly", got)
	}
}
