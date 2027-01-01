package main

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	mlirtoolchain "sec/internal/mlir"
	"sec/internal/testsupport"
)

// TestNativeTrackBuildsAndRuns builds programs through the single compilation
// track (Semantic IR -> Sec dialect -> standard MLIR -> LLVM dialect -> LLVM
// IR -> clang) and runs them: command status, loops, short-circuit logic,
// unsigned division, and checked-arithmetic failures reaching the minimal
// panic endpoint (MD-101).
//
// Rules:
//   - rules/compiler/compiler_pipeline.md — §§ 32–34
//   - rules/compiler/initialization.md — §§ 21, 23, 28
//   - rules/errors/panic.md — §§ 8.1, 12(2)
func TestNativeTrackBuildsAndRuns(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	for _, test := range []struct {
		fixture string
		status  int
		trap    bool
	}{
		{"add", 5, false},
		{"explicit_return", 0, false},
		{"loop", 5, false},
		{"unsigned", 0, false},
		{"overflow_trap", 0, true},
		{"division_trap", 0, true},
		{"for_loops", 0, false},
		{"switch", 0, false},
		{"switch_partial_relations", 0, false},
		{"availability_paths", 0, false},
		{"availability_dynamic", 0, false},
		{"defer_owner_ends", 0, false},
		{"switch_loop_control", 0, false},
		{"logical_contexts", 0, false},
		{"call_transport", 0, false},
		{"foreign_scalars", 0, false},
		{"foreign_runtime_symbols", 0, false},
		{"foreign_variadics", 0, false},
		{"foreign_variadic_no_fixed", 0, false},
		{"foreign_callbacks", 0, false},
		{"foreign_owner_transfer", 0, false},
		{"foreign_callback_panics", 0, true},
		{"generic_callbacks", 0, false},
		{"generic_enum_members", 0, false},
		{"generic_self", 0, false},
		{"init_free_defaults", 0, false},
		{"array_constant_length", 0, false},
		{"type_tostring", 0, false},
		{"registers", 0, false},
		{"register_init", 0, false},
		{"raw_pointer_aggregates", 0, false},
		{"raw_pointer_named", 0, false},
		{"overload_identity", 0, false},
		{"overload_specialization_identity", 0, false},
		{"overload_nominal_identity", 0, false},
		{"overload_variadic_identity", 0, false},
		{"integer_conversions", 0, false},
		{"characters", 0, false},
		{"character_predicates", 0, false},
		{"enums", 0, false},
		{"enum_switch_classes", 0, false},
		{"range_steps", 0, false},
		{"bool_switch", 0, false},
		{"discard", 0, false},
		{"statics", 0, false},
		{"associated_statics", 0, false},
		{"generic_statics", 0, false},
		{"generic_static_order", 0, false},
		{"defer_allocates", 0, false},
		{"constraint_calls", 0, false},
		{"constraint_effects", 0, false},
		{"static_fields", 0, false},
		{"static_tagged_values", 0, false},
		{"string_enums", 0, false},
		{"aggregate_equality", 0, false},
		{"shift_count_named", 0, false},
		{"generic_type_members", 0, false},
		{"generic_constraint_members", 0, false},
		{"nested_generic_types", 0, false},
		{"static_order_and_layout", 0, false},
		{"static_owned_values", 0, false},
		{"static_owned_uses", 0, false},
		{"result_locals", 0, false},
		{"string_membership", 0, false},
		{"switch_subjects", 0, false},
		{"scalar_ranges", 0, false},
		{"unmarked_mutable_borrows", 0, false},
		{"register_constants", 0, false},
		{"variant_field_borrows", 0, false},
		{"reference_receivers", 0, false},
		{"generic_union_fields", 0, false},
		{"generic_union_owned_fields", 0, false},
		{"borrowed_union_fields", 0, false},
		{"conditional_ownership", 0, false},
		{"discard_receiver_fields", 0, false},
		{"discard_places", 0, false},
		{"named_numeric_conversions", 0, false},
		{"scalar_membership", 0, false},
		{"dynamic_fields_through_references", 0, false},
		{"dynamic_owner_paths", 0, false},
		{"property_references", 0, false},
		{"receiver_field_slices", 0, false},
		{"reference_identity", 0, false},
		{"owned_array_equality", 0, false},
		{"generic_named_types", 0, false},
		{"generic_owned_unions", 0, false},
		{"generic_enums", 0, false},
		{"owned_state_tests", 0, false},
		{"match_decided_owners", 0, false},
		{"literal_conversions", 0, false},
		{"union_empty_state", 0, false},
		{"union_empty_owned", 0, false},
		{"init_construction", 0, false},
		{"init_owned_fields", 0, false},
		{"init_self", 0, false},
		{"append_owned", 0, false},
		{"slice_fields", 0, false},
		{"mutable_slice_fields", 0, false},
		{"aggregate_borrow_end", 0, false},
		{"init_references", 0, false},
		{"assignment_borrow_end", 0, false},
		{"symbolic_ranges", 42, false},
		{"property_footprints", 42, false},
		{"init_moves", 0, false},
		{"receiver_field_moves", 0, false},
		{"init_generic", 0, false},
		{"init_temporaries", 0, false},
		{"init_conditional_fields", 0, false},
		{"loop_reinitialization", 0, false},
		{"static_order", 0, false},
		{"nested_impl", 0, false},
		{"nested_partial_moves", 0, false},
		{"generic_structs", 0, false},
		{"impl_source_order", 0, false},
		{"membership_fixed_values", 0, false},
		{"membership_owned_values", 0, false},
		{"open_errors", 0, false},
		{"open_error_ownership", 0, false},
		{"generic_errors", 0, false},
		{"owned_type_packs", 0, false},
		{"constrained_type_packs", 0, false},
		{"type_pack_demand", 0, false},
		{"nocopy_arguments", 0, false},
		{"utf8_decoding", 0, false},
		{"string_array_materialization", 0, false},
		{"guarded_conversions", 0, false},
		{"integer_parse", 0, false},
		{"string_view_text", 0, false},
		{"temporal_values", 0, false},
		{"float_quantities", 0, false},
		{"rounded_targets", 0, false},
		{"string_concat_parts", 0, false},
		{"whole_array_slices", 0, false},
		{"slice_element_receivers", 0, false},
		{"unit_quotient_conversion", 0, false},
		{"named_bool_conditions", 0, false},
		{"rounded_fixed_scale", 0, false},
		{"result_elements", 0, false},
		{"computed_borrows", 0, false},
		{"defer_loops", 0, false},
		{"defer_loop_parts", 0, false},
		{"defer_loop_owners", 0, false},
		{"defer_order_matrix", 0, false},
		{"defer_views", 0, false},
		{"defer_loop_releases", 0, false},
		{"defer_loop_arenas", 0, false},
		{"defer_loop_moves", 0, false},
		{"defer_referenced_owners", 0, false},
		{"defer_arena_invalidation", 0, false},
		{"defer_transitive_reset", 0, false},
		{"match_binding_modes", 0, false},
		{"switch_ownership", 0, false},
		{"switch_subject_matrix", 0, false},
		{"switch_integer_coverage", 0, false},
		{"defer_properties", 0, false},
		{"defer_rebound_holders", 0, false},
		{"exact_unit_carriers", 0, false},
		{"unit_dimension_storage", 0, false},
		{"quantity_updates", 0, false},
		{"static_quantities", 0, false},
		{"static_decimal_aggregates", 0, false},
		{"whole_owner_arguments", 0, false},
		{"open_error_sets", 0, false},
		{"string_try_append", 0, false},
		{"membership_slices", 0, false},
		{"slice_values", 0, false},
		{"slice_element_fields", 0, false},
		{"dynamic_array_temporaries", 0, false},
		{"length_forms", 0, false},
		{"temporary_field_paths", 0, false},
		{"temporary_field_reads", 0, false},
		{"constrained_updates", 0, false},
		{"constrained_update_arithmetic", 42, false},
		{"named_float_storage", 0, false},
		{"shift_count_types", 0, false},
		{"string_ordering", 0, false},
		{"compound_places", 0, false},
		{"constrained_operators", 0, false},
		{"string_fill", 0, false},
		{"size_of_layout", 0, false},
		{"slice_text", 0, false},
		{"generic_tostring", 0, false},
		{"pack_forwarding", 0, false},
		{"pack_forwarded_references", 0, false},
		{"type_pack_evaluation", 0, false},
		{"explicit_type_defaults", 0, false},
		{"named_aggregate_equality", 0, false},
		{"owned_struct_moves", 0, false},
		{"static_edges", 0, false},
		{"volatile_access", 0, false},
		{"volatile_boundaries", 0, false},
		{"arena_from_buffer", 0, false},
		{"fixed_storage", 0, false},
		{"large_arrays", 0, false},
		{"generic_effects", 0, false},
		{"over_aligned_storage", 0, false},
		{"allocation_extremes", 0, false},
		{"destruction_timing", 0, false},
		{"struct_spread_updates", 0, false},
		{"spread_through_reference", 0, false},
		{"named_aggregate_values", 0, false},
		{"named_scalar_values", 0, false},
		{"unique_contract_elements", 0, false},
		{"unique_contract_trap", 0, true},
		{"variadic_packs", 0, false},
		{"variadic_pack_methods", 0, false},
		{"variadic_pack_elements", 0, false},
		{"variadic_pack_forwarding", 0, false},
		{"receiver_field_updates", 0, false},
		{"iterator_loop_facts", 0, false},
		{"fallible_property_compound", 0, false},
		{"static_cte", 0, false},
		{"panic_trap", 0, true},
		{"defer_panic", 0, true},
		{"assert_trap", 0, true},
		{"stale_index_value", 0, true},
		{"integer_enums", 0, false},
		{"enum_known_narrowing", 0, false},
		{"enum_known_bindings", 0, false},
		{"float_core", 0, false},
		{"floats", 0, false},
		{"float_literals", 0, false},
		{"float_operator_matrix", 0, false},
		{"integer_operator_matrix", 0, false},
		{"unit_integer_arithmetic", 0, false},
		{"explicit_unit_conversion", 0, false},
		{"fixed_scale_conversion", 0, false},
		{"float_core_matrix", 0, false},
		{"bit_extract", 0, false},
		{"string_values", 0, false},
		{"string_search", 0, false},
		{"string_positions", 0, false},
		{"named_strings", 0, false},
		{"string_aggregates", 0, false},
		{"aggregate_values", 0, false},
		{"tagged_values", 0, false},
		{"error_variant_patterns", 0, false},
		{"try_handler_forms", 0, false},
		{"named_scalars", 0, false},
		{"named_integer_storage", 0, false},
		{"named_integer_storage_overflow", 0, true},
		{"try_positions", 0, false},
		{"match_loop_control", 0, false},
		{"state_tests", 0, false},
		{"static_initialization", 0, false},
		{"enum_from_integer", 0, false},
		{"bit_enum", 0, false},
		{"slice_branches", 0, false},
		{"slice_owned_arrays", 0, false},
		{"view_ranges", 0, false},
		{"sequence_for", 0, false},
		{"sequence_for_ref", 0, false},
		{"foreign_references", 0, false},
		{"foreign_structs", 0, false},
		{"self_pointers", 0, false},
		{"foreign_enums", 0, false},
		{"foreign_bitfields", 0, false},
		{"c_bool_conversion", 0, false},
		{"foreign_flexible", 0, false},
		{"foreign_text", 0, false},
		{"dynamic_array_pointer", 0, false},
		{"long_double", 0, false},
		{"raw_array_member_address", 0, false},
		{"foreign_unions", 0, false},
		{"float_signs", 0, false},
		{"static_tables", 0, false},
		{"static_values", 0, false},
		{"string_trim", 0, false},
		{"place_assignment", 0, false},
		{"register_checked_conversion", 0, false},
		{"enum_checked_conversion", 0, false},
		{"character_literal_conversion", 0, false},
		{"reference_places", 0, false},
		{"string_append_places", 0, false},
		{"iterator_temporaries", 19, false},
		{"iterator_owned_values", 0, false},
		{"iterator_plans", 0, false},
		{"path_dependent_owners", 0, false},
		{"owned_element_temporaries", 0, false},
		{"parameter_mutation", 0, false},
		{"raw_references", 26, false},
		{"receiver_collections", 0, false},
		{"arena_new_values", 0, false},
		{"arena_reference_rebinding", 0, false},
		{"slice_zero_sizes", 0, false},
		{"arena_reference_arguments", 0, false},
		{"arena_preserving_calls", 0, false},
		{"arena_returned_references", 0, false},
		{"arena_returned_arguments", 0, false},
		{"arena_derived_references", 0, false},
		{"arena_places", 0, false},
		{"payload_borrows", 0, false},
		{"result_references", 0, false},
		{"construction_failures", 0, false},
		{"implicit_field_reborrow", 0, false},
		{"union_defaults", 0, false},
		{"slice_range_trap", 0, true},
		{"string_split", 0, false},
		{"match_diverging", 0, false},
		{"interface_dispatch", 0, false},
		{"interface_tostring", 0, false},
		{"interface_memory", 0, false},
		{"interface_stale_argument", 0, true},
		{"io_transfer", 0, false},
		{"list_values", 0, false},
		{"list_capacity", 0, false},
		{"list_operations", 0, false},
		{"array_fill_reserve", 0, false},
		{"fallible_element_replacement", 0, false},
		{"fallible_element_panic", 0, true},
		{"match_payload_views", 0, false},
		{"function_values", 0, false},
		{"function_value_storage", 0, false},
		{"function_value_ownership", 0, false},
		{"callback_lambdas", 0, false},
		{"closures", 0, false},
		{"closure_frames", 0, false},
		{"closure_references", 0, false},
		{"callable_copyability", 0, false},
		{"defer_control_flow", 0, false},
		{"free_allocates", 0, false},
		{"assert_false", 0, false},
		{"rounded_logarithms", 0, false},
		{"returned_held_slices", 0, false},
		{"for_progressions", 42, false},
		{"for_zero_step", 0, true},
		{"for_contract_step", 0, true},
		{"switch_order", 42, false},
	} {
		t.Run(test.fixture, func(t *testing.T) {
			program := filepath.Join(t.TempDir(), test.fixture)
			_, stderr, code := runCLIForDiagnostics(t, "build", "../../testdata/build/native/"+test.fixture+".sec", "-o", program, "--keep-mlir")
			if code != 0 {
				t.Fatalf("build: %d %s", code, stderr)
			}
			// A build trusts its producer; the inspection checks hold it to that.
			if err := mlirtoolchain.NewToolchain("").VerifySecInspection(program + ".mlir"); err != nil {
				t.Fatalf("inspection: %v", err)
			}
			// A wrong loop-control target can otherwise hang this regression.
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			err := exec.CommandContext(ctx, program).Run()
			if ctx.Err() != nil {
				t.Fatalf("program did not terminate: %v", ctx.Err())
			}
			var exit *exec.ExitError
			switch {
			case test.trap:
				if !errors.As(err, &exit) || exit.Exited() {
					t.Fatalf("checked failure did not trap: %v", err)
				}
			case test.status == 0:
				if err != nil {
					t.Fatalf("status: %v", err)
				}
			default:
				if !errors.As(err, &exit) || exit.ExitCode() != test.status {
					t.Fatalf("status = %v, want %d", err, test.status)
				}
			}
		})
	}
}

// TestNativeTrackNamesUnloweredConstructs keeps the track honest: a valid
// program using a construct the track does not lower yet fails as an
// implementation capability limit naming the construct and its source
// position, with no output and no fallback backend. A string payload is
// represented (layout.md § 20(6)) and so are an owning dynamic array and an
// Arena, also over a caller's buffer; a run of Arena elements is not yet (MD-167).
func TestNativeTrackNamesUnloweredConstructs(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	program := filepath.Join(t.TempDir(), "alloc")
	stdout, stderr, code := runCLIForDiagnostics(t, "build", "../../testdata/build/native/unsupported_arena_alloc.sec", "-o", program)
	if code != 4 || stdout != "" || !strings.Contains(stderr, "[unsupported-lowering]") ||
		!strings.Contains(stderr, "sec.arena.alloc") || !strings.Contains(stderr, "unsupported_arena_alloc.sec:") {
		t.Fatalf("%d %s %s", code, stdout, stderr)
	}
	if _, err := exec.LookPath(program); err == nil {
		t.Fatal("a rejected build produced a program")
	}
}

// Statics reach the artifact as compile-time initialized storage: no global
// constructor, no startup function and no runtime-initialization call exists,
// even when an initializer calls Sec functions, and a runtime-free program
// acquires no runtime startup.
// Rules: rules/compiler/initialization.md — §§ 4, 6, 7, 11, 45.2, 45.3.
func TestStaticInitializationHasNoHiddenStartup(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	stdout, stderr, code := runCLIForDiagnostics(t, "emit-llvm", "../../testdata/build/native/static_initialization.sec", "-o", "-")
	if code != 0 {
		t.Fatalf("emit-llvm: %d %s", code, stderr)
	}
	for _, want := range []string{"= internal constant i64 4096", "= internal constant i64 2048", "= internal global i64 4", "define i32 @main()"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("LLVM lacks %q:\n%s", want, stdout)
		}
	}
	for _, forbidden := range []string{"global_ctors", "sec_runtime_init"} {
		if strings.Contains(stdout, forbidden) {
			t.Errorf("LLVM contains hidden startup %q", forbidden)
		}
	}
}
