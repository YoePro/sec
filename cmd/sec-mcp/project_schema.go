package main

import (
	"reflect"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"sec/internal/platform/target"
)

// projectToolSchema uses canonical family identities and the resource snapshot
// for immutable facts whose private fields cannot be inferred by the SDK. No
// MCP dependency enters the compiler model; JSON import validates every value.
// Rules: rules/platform/target_profiles.md §§4,14-15,21-22,41; harness notes §5(7).
func projectToolSchema[T any]() *jsonschema.Schema {
	limitSchema := func(unit string) *jsonschema.Schema {
		schema, err := jsonschema.For[target.ResourceLimitSnapshot](nil)
		if err != nil {
			panic(err) // An unsupported compiled transport type is a server defect.
		}
		schema.Properties["state"].Enum = []any{target.KnownLimit, target.NoDeclaredLimit, target.UnknownLimit}
		schema.Properties["unit"].Enum = []any{unit}
		return schema
	}
	// Keep partial inspection's empty state distinct from a resolved family.
	familyNames := []any{""}
	for _, family := range target.ProfileFamilies() {
		familyNames = append(familyNames, family)
	}
	var counts target.ResourceLimit[target.ResourceCount]
	var bytes target.ResourceLimit[target.ResourceBytes]
	schema, err := jsonschema.For[T](&jsonschema.ForOptions{TypeSchemas: map[reflect.Type]*jsonschema.Schema{
		reflect.TypeFor[target.ProfileFamily]():                       {Type: "string", Enum: familyNames},
		reflect.TypeFor[target.ResourceLimit[target.ResourceCount]](): limitSchema(counts.Snapshot().Unit),
		reflect.TypeFor[target.ResourceLimit[target.ResourceBytes]](): limitSchema(bytes.Snapshot().Unit),
	}})
	if err != nil {
		panic(err)
	}
	return schema
}

// addProjectTool retains the SDK's typed input/output validation with canonical
// family/resource schemas on read responses and intact returned proposals.
// Rules: rules/platform/target_profiles.md §§4,14-15,22,41; harness notes §§5,7.
func addProjectTool[In, Out any](server *mcp.Server, tool *mcp.Tool, handler mcp.ToolHandlerFor[In, Out]) {
	tool.InputSchema = projectToolSchema[In]()
	tool.OutputSchema = projectToolSchema[Out]()
	mcp.AddTool(server, tool, handler)
}
