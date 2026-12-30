package diagnostics

import "fmt"

// Configuration diagnostics (namespace C) validate configuration syntax,
// schema, values and compatibility; a valid configuration a program fails to
// satisfy is reported by its analysis instead (diagnostics.md § 5(15)). No
// earlier registered identity covered these rules, so the C1xxx identities
// below are new allocations.
//
// Rules:
//   - rules/tooling/diagnostics.md — §§ 5(3), 5(14)-5(15), 9(6A)
//   - rules/projects/projects.md — Amendment stack budgets SB(3), SB(5)
const (
	// ConfigurationStackUnknownKey rejects a field of a stack table other
	// than measurement, main, thread, task and interrupt.
	ConfigurationStackUnknownKey = "C1001"
	// ConfigurationStackInvalidByteCount rejects a stack domain value that
	// is not a nonnegative TOML integer byte count.
	ConfigurationStackInvalidByteCount = "C1002"
	// ConfigurationStackInvalidMeasurement rejects a measurement other than
	// "machine" or "semantic".
	ConfigurationStackInvalidMeasurement = "C1003"
	// ConfigurationStackInvalidTable rejects a stack key that is not a TOML
	// table.
	ConfigurationStackInvalidTable = "C1004"
)

var configurationDefinitions = []Definition{
	{ID: ConfigurationStackUnknownKey, Name: "configuration.stack.unknown-key", Family: "configuration", DefaultSeverity: SeverityError, Mandatory: true},
	{ID: ConfigurationStackInvalidByteCount, Name: "configuration.stack.invalid-byte-count", Family: "configuration", DefaultSeverity: SeverityError, Mandatory: true},
	{ID: ConfigurationStackInvalidMeasurement, Name: "configuration.stack.invalid-measurement", Family: "configuration", DefaultSeverity: SeverityError, Mandatory: true},
	{ID: ConfigurationStackInvalidTable, Name: "configuration.stack.invalid-table", Family: "configuration", DefaultSeverity: SeverityError, Mandatory: true},
}

// init adds the configuration definitions to the central registry; an ID
// that is already registered, active or retired, is never reused (§ 5(9)).
// Rules: rules/tooling/diagnostics.md — §§ 5(8)-5(10).
func init() {
	for _, definition := range append(configurationDefinitions, buildOptionDefinitions...) {
		if _, exists := registry[definition.ID]; exists {
			panic(fmt.Sprintf("diagnostic %s is already registered", definition.ID))
		}
		registry[definition.ID] = definition
	}
}
