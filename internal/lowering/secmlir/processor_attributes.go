package secmlir

import (
	"fmt"
	"strings"

	"sec/internal/layout"
)

// processorModuleAttributes carries the frozen plan's processor requirements
// in Sec module metadata. Final lowering attaches them to each LLVM function,
// so inlining/LTO cannot lose them when object command-line options are gone. These are already resolved
// physical facts, not call-ABI decisions or a second target-resolution service.
// Tuning remains independent from instruction availability.
// Rules: rules/platform/platform_model.md — §§ 6, 8–9;
// rules/platform/inline_assembly.md — §§ 110–111, 115–117.
func processorModuleAttributes(cpu layout.CPUModel) (string, error) {
	values := map[string]string{}
	for _, option := range cpu.Codegen {
		prefix, value, found := strings.Cut(option, "=")
		var name string
		switch prefix {
		case "-mcpu":
			name = "sec.processor_cpu"
		case "-mattr":
			name = "sec.processor_features"
		case "-mtune":
			name = "sec.processor_tune"
		default:
			return "", fmt.Errorf("cannot preserve processor option %q in LLVM function attributes", option)
		}
		if !found || value == "" || values[name] != "" {
			return "", fmt.Errorf("invalid or duplicate processor option %q", option)
		}
		values[name] = value
	}
	var pairs []string
	for _, name := range []string{"sec.processor_cpu", "sec.processor_features", "sec.processor_tune"} {
		if value := values[name]; value != "" {
			pairs = append(pairs, name+" = "+mlirString(value))
		}
	}
	if len(pairs) == 0 {
		return "", nil
	}
	return strings.Join(pairs, ", ") + ", ", nil
}
