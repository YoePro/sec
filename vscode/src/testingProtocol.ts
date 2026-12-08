// Read-only compiler discovery protocol and the sec test --json result
// schema. No Sec source text is parsed here.
// Rules: rules/tooling/testing.md §§6,31.5,39.1–39.7; cmd/lsp/TEST_DISCOVERY.md.
import * as path from "path";
import { fileURLToPath } from "url";

export interface CompilerTest {
  module: string;
  identity: string[];
  name: string;
  category: "white-box" | "integration";
  location: { uri: string; range: { start: Point; end: Point } };
  actions: { kind: "run" | "debug"; available: boolean; reason: string; selection: {
    scope: "test"; module: string; identity: string[]; files: string[]; run: string;
    targetOS: string; targetArch: string; logicalTarget?: string; variant?: string;
  }; command?: string[] }[];
}
interface Point { line: number; character: number }
export interface TestDiscovery {
  compilationValid: boolean;
  tests: CompilerTest[];
}

const record = (value: unknown): value is Record<string, unknown> => typeof value === "object" && value !== null && !Array.isArray(value);
const text = (value: unknown): value is string => typeof value === "string" && value.length > 0;
const point = (value: unknown): value is Point => record(value) && Number.isSafeInteger(value.line) && Number(value.line) >= 0 && Number.isSafeInteger(value.character) && Number(value.character) >= 0;
const precedes = (a: Point, b: Point) => a.line < b.line || (a.line === b.line && a.character <= b.character);

// Check the server capability before querying an optional extension method.
// Rules: rules/tooling/testing.md §§35.3,39.1–39.7.
export function supportsTestDiscovery(capabilities: unknown): boolean {
  if (!record(capabilities) || !record(capabilities.experimental)) { return false; }
  const value = capabilities.experimental.testDiscovery;
  return record(value) && value.method === "sec/tests" && Array.isArray(value.scopes) && value.scopes.includes("module");
}

// IDs encode the complete structured identity and source URI, without slash
// joining display names or confusing equal module names in different projects.
// Rules: rules/tooling/testing.md §§6,39.4.
export function compilerTestID(test: CompilerTest): string {
  return JSON.stringify([test.location.uri, test.module, test.identity]);
}

// Validate the transport fields this UI consumes, without reimplementing Sec
// discovery, source selection, test semantics, or execution policy.
// Rules: rules/tooling/testing.md §§31.5,39.1–39.7.
export function decodeTestDiscovery(value: unknown): TestDiscovery {
  if (!record(value) || value.compilationMode !== "test" || value.scope !== "module" || typeof value.compilationValid !== "boolean" || !Array.isArray(value.tests) || !Array.isArray(value.actions)) {
    throw new Error("Invalid compiler test discovery response");
  }
  if (!value.compilationValid && (value.tests.length || value.actions.length)) {
    throw new Error("Invalid compilation exposed test metadata");
  }
  const ids = new Set<string>();
  const tests: CompilerTest[] = [];
  for (const test of value.tests) {
    if (!record(test) || !text(test.module) || !text(test.name) || !Array.isArray(test.identity) || !test.identity.length || !test.identity.every(text) || (test.category !== "white-box" && test.category !== "integration") || !record(test.location) || !text(test.location.uri) || !record(test.location.range) || !point(test.location.range.start) || !point(test.location.range.end) || !precedes(test.location.range.start, test.location.range.end) || !Array.isArray(test.actions)) {
      throw new Error("Invalid compiler test metadata");
    }
    const uri = new URL(test.location.uri);
    if (uri.protocol !== "file:" || !uri.pathname) { throw new Error("Test location is not a file URI"); }
    const kinds = new Set<string>();
    const actions: CompilerTest["actions"] = [];
    for (const action of test.actions) {
      if (!record(action) || (action.kind !== "run" && action.kind !== "debug") || typeof action.available !== "boolean" || typeof action.reason !== "string" || (!action.available && !action.reason) || kinds.has(action.kind)) {
        throw new Error("Invalid compiler test action metadata");
      }
      const selection = action.selection;
      if (!record(selection) || selection.scope !== "test" || selection.module !== test.module || !Array.isArray(selection.identity) || JSON.stringify(selection.identity) !== JSON.stringify(test.identity) || !Array.isArray(selection.files) || !selection.files.length || !selection.files.every(text) || typeof selection.run !== "string" || typeof selection.targetOS !== "string" || typeof selection.targetArch !== "string" || (selection.logicalTarget !== undefined && typeof selection.logicalTarget !== "string") || (selection.variant !== undefined && typeof selection.variant !== "string")) {
        throw new Error("Invalid compiler test selection context");
      }
      kinds.add(action.kind);
      // An available Run carries exactly the canonical sec test invocation of
      // its selection; anything else is not executed (no second runner).
      let command: string[] | undefined;
      if (action.kind === "run" && action.available) {
        const expected = secTestArguments(selection.targetOS, selection.targetArch, selection.run, selection.files as string[]);
        if (!Array.isArray(action.command) || JSON.stringify(action.command) !== JSON.stringify(expected) || selection.logicalTarget !== undefined || selection.variant !== undefined) {
          throw new Error("Invalid sec test command for an available Run action");
        }
        command = expected;
      } else if (action.command !== undefined) {
        throw new Error("Unavailable action carries a command");
      }
      actions.push({ kind: action.kind, available: action.available, reason: action.reason, selection: {
        scope: "test", module: test.module, identity: [...test.identity], files: [...selection.files], run: selection.run,
        targetOS: selection.targetOS, targetArch: selection.targetArch, logicalTarget: selection.logicalTarget, variant: selection.variant
      }, command });
    }
    if (!kinds.has("run") || !kinds.has("debug")) { throw new Error("Compiler omitted Run/Debug availability"); }
    // Detach response storage: late client/provider changes cannot edit a tree
    // whose metadata was validated at a different source snapshot.
    const copy: CompilerTest = {
      module: test.module, identity: [...test.identity], name: test.name, category: test.category,
      location: { uri: test.location.uri, range: { start: { ...test.location.range.start }, end: { ...test.location.range.end } } }, actions
    };
    const id = compilerTestID(copy);
    if (ids.has(id)) { throw new Error("Duplicate compiler test identity"); }
    ids.add(id);
    tests.push(copy);
  }
  return { compilationValid: value.compilationValid, tests };
}

// The server can run tests through sec test --json (LT-J).
// Rules: rules/tooling/testing.md §§35.3,39.5–39.7.
export function supportsTestExecution(capabilities: unknown): boolean {
  if (!supportsTestDiscovery(capabilities) || !record(capabilities) || !record(capabilities.experimental)) { return false; }
  const value = capabilities.experimental.testDiscovery;
  return record(value) && value.executionAvailable === true;
}

// secTestArguments is the canonical sec test invocation of one selection,
// the same argument list the language server publishes.
// Rules: rules/tooling/testing.md §§28.1,28.6,31.5,39.5–39.6.
export function secTestArguments(targetOS: string, targetArch: string, run: string, files: string[]): string[] {
  const args = ["test", "--json", "--target", `${targetOS}-${targetArch}`];
  if (run) { args.push("--run", run); }
  return [...args, ...files];
}

export interface PlannedRun { args: string[]; tests: CompilerTest[] }

// planTestRuns merges the Run selections of tests that share a target and a
// source directory (one sec test compilation) into one invocation whose
// name filter is the union of their exact filters; tests whose Run action is
// unavailable keep their reason.
// Rules: rules/tooling/testing.md §§28.6–28.7,39.5–39.6.
export function planTestRuns(tests: CompilerTest[]): { runs: PlannedRun[]; unavailable: { test: CompilerTest; reason: string }[] } {
  const groups = new Map<string, { target: [string, string]; runs: string[]; files: Set<string>; tests: CompilerTest[] }>();
  const unavailable: { test: CompilerTest; reason: string }[] = [];
  for (const test of tests) {
    const action = test.actions.find(item => item.kind === "run");
    if (!action || !action.available || !action.command) {
      unavailable.push({ test, reason: action?.reason || "Run is unavailable" });
      continue;
    }
    const { targetOS, targetArch, files, run } = action.selection;
    const key = JSON.stringify([targetOS, targetArch, path.dirname(files[0])]);
    let group = groups.get(key);
    if (!group) { group = { target: [targetOS, targetArch], runs: [], files: new Set(), tests: [] }; groups.set(key, group); }
    if (!group.runs.includes(run)) { group.runs.push(run); }
    for (const file of files) { group.files.add(file); }
    group.tests.push(test);
  }
  const runs = [...groups.values()].map(group => ({
    args: secTestArguments(group.target[0], group.target[1], group.runs.map(run => `(?:${run})`).join("|"), [...group.files].sort()),
    tests: group.tests
  }));
  return { runs, unavailable };
}

export interface SecTestFailure { kind: string; file?: string; line?: number; column?: number; message?: string; unexpectedError?: string; notEqual?: boolean; type?: string; expected?: string; actual?: string }
export interface SecTestRecord { module: string; name: string; identity: string[]; file: string; line: number; column: number; status: string; message?: string; failures?: SecTestFailure[]; logs?: string[]; subtests?: SecTestRecord[] }
export interface SecTestReport { modules: { module: string; files: string[]; compiled: boolean; diagnostics: number; tests: SecTestRecord[] }[] }

const statuses = new Set(["passed", "failed", "skipped", "compilation-failed", "execution-unavailable", "execution-failed", "not-run", "listed"]);

// decodeSecTestReport validates the sec test --json fields the editor maps.
// Rules: rules/tooling/testing.md §§29–31.
export function decodeSecTestReport(value: unknown): SecTestReport {
  const decodeTest = (test: unknown): SecTestRecord => {
    if (!record(test) || typeof test.module !== "string" || typeof test.name !== "string" || !Array.isArray(test.identity) || !test.identity.every(text) || typeof test.file !== "string" || typeof test.status !== "string" || !statuses.has(test.status)) {
      throw new Error("Invalid sec test result record");
    }
    const failures = Array.isArray(test.failures) ? test.failures.map(failure => {
      if (!record(failure) || typeof failure.kind !== "string") { throw new Error("Invalid sec test failure record"); }
      return failure as unknown as SecTestFailure;
    }) : [];
    const logs = Array.isArray(test.logs) ? test.logs.filter((log): log is string => typeof log === "string") : [];
    return { module: test.module, name: test.name, identity: [...test.identity as string[]], file: test.file, line: Number(test.line) || 0, column: Number(test.column) || 0,
      status: test.status, message: typeof test.message === "string" ? test.message : undefined, failures, logs,
      subtests: Array.isArray(test.subtests) ? test.subtests.map(decodeTest) : [] };
  };
  if (!record(value) || !Array.isArray(value.modules)) { throw new Error("Invalid sec test report"); }
  return { modules: value.modules.map(module => {
    if (!record(module) || !Array.isArray(module.tests) || typeof module.compiled !== "boolean") { throw new Error("Invalid sec test module record"); }
    return { module: String(module.module ?? ""), files: Array.isArray(module.files) ? module.files.filter(text) : [], compiled: module.compiled, diagnostics: Number(module.diagnostics) || 0, tests: module.tests.map(decodeTest) };
  }) };
}

// resultKey identifies a test across the discovery URI and the sec test
// report path by its file, module and structured identity.
export function resultKey(file: string, module: string, identity: string[]): string {
  return JSON.stringify([path.resolve(file), module, identity]);
}

export function discoveredResultKey(test: CompilerTest): string {
  return resultKey(fileURLToPath(test.location.uri), test.module, test.identity);
}

// failureText renders one failure record like the sec test text report.
// Rules: rules/tooling/testing.md §§10.3,19,31.3.
export function failureText(failure: SecTestFailure): string {
  if (failure.unexpectedError) { return `unexpected error: ${failure.unexpectedError}`; }
  let text = failure.kind;
  if (failure.notEqual) {
    text = failure.expected !== undefined && failure.actual !== undefined ? `expected ${failure.expected}, actual ${failure.actual}` : "values are not equal";
    if (failure.type) { text += ` (type ${failure.type})`; }
  }
  return failure.message ? `${text}: ${failure.message}` : text;
}
