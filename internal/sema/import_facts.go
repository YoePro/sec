package sema

import (
	"sec/internal/ast"
	"sec/internal/modules"
	"sec/internal/sourceimports"
)

// Structured arguments of a diagnostic about an import.
// Rules: rules/projects/modules.md — § 21; rules/tooling/diagnostics.md — § 7.
const (
	importPathArgument      = "import_path"
	importIdentityArgument  = "module_identity"
	importQualifierArgument = "local_qualifier"
	importAccessArgument    = "access_cause"
	importPlanArgument      = "compilation_plan"
)

// importArguments holds what the import itself says: its path as written, and
// the name it binds in its source file.
// Rules: rules/projects/modules.md — §§ 9-11, 21.
func importArguments(stmt *ast.ImportStatement) map[string]string {
	return map[string]string{importPathArgument: stmt.Path, importQualifierArgument: sourceimports.LocalQualifier(stmt)}
}

// WithImportFacts adds to diagnostics about imports the identity of the
// module, where it resolved, and the compilation plan that selected its
// sources. Other diagnostics are left as they are.
// Rules: rules/projects/modules.md — § 21.
func WithImportFacts(issues []Error, plan string, identity *modules.ModuleIdentity) []Error {
	for _, issue := range issues {
		if issue.Arguments[importPathArgument] == "" {
			continue
		}
		if identity != nil {
			issue.Arguments[importIdentityArgument] = identity.String()
		}
		if plan != "" {
			issue.Arguments[importPlanArgument] = plan
		}
	}
	return issues
}
