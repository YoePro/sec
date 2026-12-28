package governance

// initialMigrationPrefixes is the locked initial registry, never a filename
// abbreviation heuristic. New fragments need an explicit policy update.
// This one-time conversion policy is removable after accepted migration.
// Contract: governance/governance-schema-v2.md §3.2.
var initialMigrationPrefixes = map[string]string{
	"allocation.yaml": "ALLOC", "analysis.yaml": "ANALYSIS", "ast.yaml": "AST", "attributes.yaml": "ATTR",
	"collections.yaml": "COLL", "compiler.yaml": "COMP", "concurrency_atomics.yaml": "ATOM", "concurrency_await.yaml": "AWAIT",
	"concurrency_blocking.yaml": "BLOCK", "concurrency_cancellation.yaml": "CANCEL", "concurrency_channels.yaml": "CHAN", "concurrency_events.yaml": "EVENT",
	"concurrency_ipc.yaml": "IPC", "concurrency_memory_model.yaml": "CMEM", "concurrency_model.yaml": "CONC", "concurrency_mutex.yaml": "MUTEX",
	"concurrency_process.yaml": "PROC", "concurrency_scheduling.yaml": "SCHED", "concurrency_select.yaml": "SELECT", "concurrency_spawn.yaml": "SPAWN",
	"concurrency_structured.yaml": "STRUCTCONC", "concurrency_task.yaml": "TASK", "concurrency_thread.yaml": "THREAD", "concurrency_thread_local.yaml": "TLS",
	"control_flow.yaml": "CF", "core.yaml": "CORE", "declarations.yaml": "DECL", "errors.yaml": "ERR", "errors_diagnostics.yaml": "DIAG",
	"ffi.yaml": "FFI", "formatting.yaml": "FMT", "generics.yaml": "GEN", "governance.yaml": "GOV", "lexer.yaml": "LEX",
	"lifetime.yaml": "LIFE", "lowering.yaml": "LOWER", "memory.yaml": "MEM", "parser.yaml": "PARSE", "platform.yaml": "PLAT",
	"sema.yaml": "SEMA", "stdlib.yaml": "STDLIB", "testing.yaml": "TEST", "tooling.yaml": "TOOL", "tooling_lsp.yaml": "LSP",
	"tooling_projects.yaml": "PROJ", "types.yaml": "TYPE",
}
