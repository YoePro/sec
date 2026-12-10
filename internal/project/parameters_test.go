package project

import (
	"strings"
	"testing"
)

// The project declares typed parameters; a Target override keeps the type
// and cannot introduce a parameter.
// Rules: rules/projects/projects.md — § 24.
func TestParseManifestParameters(t *testing.T) {
	manifest := `[project]
name = "shop"

[parameters]
audit = true
level = 2
name = "Shop"
ratio = 0.5

[target.shop]
kind = "command"
source = "src"

[target.shop.parameters]
audit = false
level = "high"
extra = true
`
	parameters, problems := ParseManifestParameters(manifest, "shop")
	if parameters["audit"].Kind != "bool" || parameters["audit"].Bool || parameters["level"].Kind != "integer" || parameters["level"].Text != "2" ||
		parameters["name"].Text != "Shop" || parameters["ratio"].Kind != "float" {
		t.Errorf("parameters = %+v", parameters)
	}
	text := []string{}
	for _, problem := range problems {
		text = append(text, problem.Error())
	}
	joined := strings.Join(text, "\n")
	if len(problems) != 2 || !strings.Contains(joined, "overrides parameter extra, which [parameters] does not declare") ||
		!strings.Contains(joined, "overrides integer parameter level with a different type") {
		t.Errorf("problems = %v", problems)
	}
	if base, _ := ParseManifestParameters(manifest, ""); !base["audit"].Bool {
		t.Errorf("project-level value = %+v", base)
	}
}

// Variant, Target and Target-and-Variant parameter overrides apply from
// least to most specific; each keeps the declared type and cannot introduce
// a parameter, and an unselected scope is ignored.
// Rules: rules/projects/projects.md — § 24(8)-(12), § 25(2).
func TestParseManifestParametersVariantPrecedence(t *testing.T) {
	manifest := `[parameters]
service = "plain"
level = 1
native = false

[variant.windows-amd64.parameters]
service = "variant"
native = true

[target.shop.parameters]
service = "target"
level = 2

[target.shop.variant.windows-amd64.parameters]
service = "both"
extra = 1

[target.shop.variant.linux-amd64.parameters]
level = "wrong"
`
	parameters, problems := ParseManifestParameters(manifest, "shop", "windows-amd64")
	if parameters["service"].Text != "both" || parameters["level"].Text != "2" || !parameters["native"].Bool {
		t.Fatalf("parameters = %+v", parameters)
	}
	if len(problems) != 1 || !strings.Contains(problems[0].Error(), "target.shop.variant.windows-amd64 overrides parameter extra") {
		t.Fatalf("problems = %v", problems)
	}
	variantOnly, problems := ParseManifestParameters(manifest, "", "windows-amd64")
	if len(problems) != 0 || variantOnly["service"].Text != "variant" || variantOnly["level"].Text != "1" {
		t.Fatalf("variant-only parameters = %+v %v", variantOnly, problems)
	}
	targetOnly, problems := ParseManifestParameters(manifest, "shop")
	if len(problems) != 0 || targetOnly["service"].Text != "target" || targetOnly["native"].Bool {
		t.Fatalf("target-only parameters = %+v %v", targetOnly, problems)
	}
	_, problems = ParseManifestParameters(manifest, "shop", "linux-amd64")
	if len(problems) != 1 || !strings.Contains(problems[0].Error(), "target.shop.variant.linux-amd64 overrides integer parameter level with a different type") {
		t.Fatalf("linux problems = %v", problems)
	}
}
