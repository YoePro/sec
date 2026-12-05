// Read-only compiler discovery protocol. No Sec source text is parsed here.
// Rules: rules/tooling/testing.md §§6,39.1–39.4; cmd/lsp/TEST_DISCOVERY.md.
export interface CompilerTest {
  module: string;
  identity: string[];
  name: string;
  category: "white-box" | "integration";
  location: { uri: string; range: { start: Point; end: Point } };
  actions: { kind: "run" | "debug"; available: boolean; reason: string; selection: {
    scope: "test"; module: string; identity: string[]; files: string[]; run: string;
    targetOS: string; targetArch: string; logicalTarget?: string; variant?: string;
  } }[];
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
      actions.push({ kind: action.kind, available: action.available, reason: action.reason, selection: {
        scope: "test", module: test.module, identity: [...test.identity], files: [...selection.files], run: selection.run,
        targetOS: selection.targetOS, targetArch: selection.targetArch, logicalTarget: selection.logicalTarget, variant: selection.variant
      } });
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
