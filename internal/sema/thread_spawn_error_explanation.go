package sema

// ThreadSpawnErrorExplanation exposes the canonical distinction between TLS
// infrastructure setup during thread creation and lazy user initialization.
// An empty variant requests the enum's explanation; other creation failures do
// not inherit the TLS-specific description. Only the resolved core identity wins.
// Rules: rules/concurrency/threads.md — §§19(1),51(3–5);
// rules/concurrency/thread_local.md — §38(1–5);
// rules/corrections/applied/thread-local-v2-cross-rulebook-correction-20260927.md — §17.
func ThreadSpawnErrorExplanation(typ Type, variant string) string {
	if typ.Kind != EnumType || !typ.Intrinsic || typ.Module != "core" || typ.Name != "ThreadSpawnError" {
		return ""
	}
	if variant != "" && variant != "ThreadLocalInitializationFailed" {
		return ""
	}
	return "ThreadSpawnError.ThreadLocalInitializationFailed means required runtime/target TLS infrastructure could not be established before user callable execution was committed. It does not represent a lazy user ThreadLocal factory failure or panic during later first access. User TLS factories remain lazy; creating or starting a thread does not execute them."
}
