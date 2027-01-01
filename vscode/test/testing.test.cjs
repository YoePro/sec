// Native Test Explorer lifecycle and real compiler-protocol acceptance.
// Rules: rules/tooling/testing.md §§6,35.3,39,43.6; cmd/lsp/TEST_DISCOVERY.md.
const assert = require("node:assert/strict");
const { test, before, after } = require("node:test");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const Module = require("node:module");
const { execFileSync, spawn } = require("node:child_process");
const { once } = require("node:events");
const root = path.resolve(__dirname, "..");
let output;
before(() => {
  output = fs.mkdtempSync(path.join(os.tmpdir(), "sec-testing-ui-"));
  execFileSync(path.join(root, "node_modules/.bin/tsc"), ["-p", root, "--outDir", output]);
});
after(() => fs.rmSync(output, { recursive: true, force: true }));
const settle = () => new Promise(resolve => setImmediate(resolve));
const disposable = fn => ({ dispose: fn ?? (() => {}) });
function event() {
  const listeners = new Set();
  return { listen(fn) { listeners.add(fn); return disposable(() => listeners.delete(fn)); }, fire(value) { for (const fn of [...listeners]) { fn(value); } } };
}
class Cancellation {
  event = event();
  token = { isCancellationRequested: false, onCancellationRequested: fn => this.event.listen(fn) };
  cancel() { this.token.isCancellationRequested = true; this.event.fire(); }
  dispose() {}
}
function uri(value) {
  const parsed = new URL(value);
  return { scheme: parsed.protocol.slice(0, -1), path: parsed.pathname, toString: () => value };
}
function document(value = "file:///workspace/case_test.sec") {
  return { uri: uri(value), languageId: "sec", version: 1, isClosed: false, getText() { throw new Error("editor must not parse Sec source"); } };
}
const capabilities = { experimental: { testDiscovery: { method: "sec/tests", scopes: ["file", "module"], actionMetadata: ["run", "debug"], executionAvailable: false, debugAvailable: false } } };
function metadata(name = "one / 𐐀", file = "file:///workspace/case_test.sec", module = "sample") {
  return { module, identity: [name], name, category: "white-box", location: { uri: file, range: { start: { line: 1, character: 5 }, end: { line: 1, character: 17 } } }, actions: ["run", "debug"].map(kind => ({ kind, available: false, reason: "canonical test execution is unavailable", selection: { scope: "test", module, identity: [name], files: [file], run: "^literal$", targetOS: "linux", targetArch: "amd64", logicalTarget: "app", variant: "native" } })) };
}
function response(tests = [metadata()]) { return { compilationMode: "test", scope: "module", compilationValid: true, tests, actions: [] }; }
function harness(t, docs = [document()], initialCapabilities = capabilities, childProcess = undefined) {
  const events = Object.fromEntries(["open", "change", "close", "folders", "configuration", "state"].map(name => [name, event()]));
  const watchers = [];
  const pending = [];
  const commands = new Map();
  const log = [];
  const collection = () => {
    const entries = new Map();
    return { entries, replace(items) { entries.clear(); for (const item of items) { entries.set(item.id, item); } }, add(item) { assert.ok(!entries.has(item.id), "duplicate native test ID"); entries.set(item.id, item); }, forEach(fn) { [...entries.values()].forEach(fn); } };
  };
  const runs = [];
  const controller = {
    items: collection(),
    createTestItem(id, label, source) { return { id, label, uri: source, children: collection(), description: undefined, range: undefined }; },
    profiles: [],
    createRunProfile(label, kind, handler, isDefault) {
      assert.equal(client.initializeResult.capabilities.experimental?.testDiscovery?.executionAvailable, true, "unavailable execution must not expose an enabled profile");
      const profile = { label, kind, handler, isDefault, dispose() {} };
      this.profiles.push(profile);
      return profile;
    },
    createTestRun(request) {
      assert.ok(this.profiles.length, "discovery must never fabricate a test run or outcome");
      const run = { request, events: [], output: [], ended: false };
      for (const name of ["started", "passed", "failed", "skipped", "errored"]) { run[name] = (item, message) => run.events.push([name, item.id, message]); }
      run.appendOutput = (text, _location, item) => run.output.push([text, item?.id]);
      run.end = () => { run.ended = true; };
      runs.push(run);
      return run;
    },
    dispose() {}
  };
  const vscode = {
    tests: { createTestController(id, label) { assert.equal(id, "sec.tests"); assert.equal(label, "SEC Tests"); return controller; } },
    CancellationTokenSource: Cancellation,
    Uri: { parse: uri, file: file => uri(require("node:url").pathToFileURL(file).toString()) },
    Range: class { constructor(...values) { this.values = values; } },
    Position: class { constructor(line, character) { this.line = line; this.character = character; } },
    Location: class { constructor(source, position) { this.uri = source; this.position = position; } },
    TestRunProfileKind: { Run: 1, Debug: 2 },
    TestMessage: class { constructor(message) { this.message = message; } static diff(message, expected, actual) { return Object.assign(new this(message), { expectedOutput: expected, actualOutput: actual }); } },
    window: { createOutputChannel() { return { appendLine: line => log.push(line), dispose() {} }; } },
    commands: { registerCommand(name, fn) { commands.set(name, fn); return disposable(() => commands.delete(name)); } },
    workspace: {
      textDocuments: docs,
      asRelativePath: source => source.path,
      onDidOpenTextDocument: fn => events.open.listen(fn),
      onDidChangeTextDocument: fn => events.change.listen(fn),
      onDidCloseTextDocument: fn => events.close.listen(fn),
      onDidChangeWorkspaceFolders: fn => events.folders.listen(fn),
      onDidChangeConfiguration: fn => events.configuration.listen(fn),
      createFileSystemWatcher(pattern) {
        const changed = event(), created = event(), deleted = event();
        watchers.push({ pattern, changed, created, deleted });
        return { onDidChange: fn => changed.listen(fn), onDidCreate: fn => created.listen(fn), onDidDelete: fn => deleted.listen(fn), dispose() {} };
      }
    }
  };
  const client = {
    running: true, isRunning() { return this.running; }, initializeResult: { capabilities: initialCapabilities },
    onDidChangeState: fn => events.state.listen(fn),
    sendRequest(method, params, token) {
      assert.equal(method, "sec/tests");
      assert.equal(params.scope, "module");
      return new Promise((resolve, reject) => pending.push({ params, token, resolve, reject }));
    }
  };
  const original = Module._load;
  let register;
  try {
    Module._load = function(name, ...args) { return name === "vscode" ? vscode : name === "child_process" && childProcess ? childProcess : original.call(this, name, ...args); };
    delete require.cache[require.resolve(path.join(output, "testing.js"))];
    register = require(path.join(output, "testing.js")).registerTesting;
  } finally { Module._load = original; }
  const context = { subscriptions: [] };
  register(context, () => client, () => childProcess?.compiler ?? "sec");
  const dispose = () => { for (const item of context.subscriptions.splice(0)) { item.dispose(); } };
  t.after(dispose);
  return { controller, pending, commands, events, watchers, client, docs, log, dispose, vscode, runs,
    roots: () => [...controller.items.entries.values()],
    leaves: () => [...controller.items.entries.values()].flatMap(file => [...file.children.entries.values()]) };
}

test("native Test Explorer consumes structured identity, category and UTF-16 locations without a Sec parser", async t => {
  const h = harness(t);
  const first = metadata();
  const second = metadata("one.*", "file:///workspace/other_test.sec", "integration.sample");
  second.category = "integration";
  h.pending.shift().resolve(response([first, second]));
  await settle();
  assert.equal(h.roots().length, 2);
  const leaves = h.leaves();
  assert.deepEqual(leaves.map(item => item.label), [first.name, second.name]);
  assert.equal(leaves[0].id, JSON.stringify([first.location.uri, first.module, first.identity]));
  assert.deepEqual(leaves[0].range.values, [1, 5, 1, 17]);
  assert.match(leaves[1].description, /integration/);
  assert.ok(leaves.every(item => /Run\/Debug unavailable/.test(item.description)));
  assert.ok(h.log.some(line => line.includes("canonical test execution is unavailable")));
  const protocol = require(path.join(output, "testingProtocol.js"));
  assert.notEqual(protocol.compilerTestID({ ...first, identity: ["a/b"] }), protocol.compilerTestID({ ...first, identity: ["a", "b"] }));
  assert.notEqual(protocol.compilerTestID(first), protocol.compilerTestID({ ...first, location: { ...first.location, uri: "file:///another-project/case_test.sec" } }));
  first.name = "mutated";
  first.identity[0] = "mutated";
  assert.notEqual(leaves[0].label, "mutated");
});

test("edits, target switches, source deletion, closure and shutdown cannot publish stale discoveries", async t => {
  const h = harness(t);
  h.pending.shift().resolve(response()); await settle();
  h.docs[0].version = 2;
  h.events.change.fire({ document: h.docs[0] });
  assert.equal(h.roots().length, 0, "clear before the debounce or server response");
  const olderRefresh = h.commands.get("sec.refreshTests")();
  const older = h.pending.shift();
  const newerRefresh = h.commands.get("sec.refreshTests")();
  const newer = h.pending.shift();
  assert.equal(older.token.isCancellationRequested, true);
  newer.resolve(response([metadata("newer")])); await newerRefresh;
  older.resolve(response([metadata("obsolete")])); await olderRefresh;
  assert.equal(h.leaves()[0].label, "newer");
  h.watchers.find(item => item.pattern.includes("sec.toml")).changed.fire();
  assert.equal(h.roots().length, 0, "manifest/target changes clear old plan results");
  const refresh = h.commands.get("sec.refreshTests")();
  h.pending.shift().resolve(response([metadata("new target")])); await refresh;
  h.watchers.find(item => item.pattern.includes("sec,se")).deleted.fire();
  assert.equal(h.roots().length, 0);
  const cancellation = new Cancellation();
  const cancelled = h.controller.refreshHandler(cancellation.token);
  const inFlight = h.pending.shift();
  cancellation.cancel();
  assert.equal(inFlight.token.isCancellationRequested, true);
  inFlight.resolve(response()); await cancelled;
  assert.equal(h.roots().length, 0);
  const closing = h.commands.get("sec.refreshTests")();
  const closeReply = h.pending.shift();
  h.docs[0].isClosed = true;
  h.events.close.fire(h.docs[0]);
  closeReply.resolve(response()); await closing;
  assert.equal(h.roots().length, 0);
  h.docs[0].isClosed = false;
  const stopping = h.commands.get("sec.refreshTests")();
  const stopReply = h.pending.shift();
  h.client.running = false; h.events.state.fire();
  stopReply.resolve(response()); await stopping;
  assert.equal(h.roots().length, 0);
});

test("invalid compilation, malformed protocol, server failure and unsupported capabilities fail closed", async t => {
  const h = harness(t);
  h.pending.shift().resolve({ ...response([]), compilationValid: false }); await settle();
  assert.equal(h.roots().length, 0);
  assert.ok(h.log.some(line => line.includes("Problems")));
  const malformed = [
    { ...response(), compilationMode: "production" },
    { ...response(), compilationValid: false },
    response([metadata(), metadata()]),
    response([{ ...metadata(), category: "guessed" }]),
    response([{ ...metadata(), identity: [] }]),
    response([{ ...metadata(), actions: [] }]),
    response([{ ...metadata(), location: { ...metadata().location, uri: "https://example.test/test" } }]),
    response([{ ...metadata(), location: { ...metadata().location, range: { start: { line: 2, character: 0 }, end: { line: 1, character: 0 } } } }])
  ];
  for (const reply of malformed) {
    const refresh = h.commands.get("sec.refreshTests")();
    h.pending.shift().resolve(reply); await refresh;
    assert.equal(h.roots().length, 0);
    assert.match(h.log.at(-1), /unavailable/);
  }
  const failed = h.commands.get("sec.refreshTests")();
  h.pending.shift().reject(new Error("server disconnected")); await failed;
  assert.match(h.log.at(-1), /server disconnected/);
  h.client.initializeResult.capabilities = {};
  await h.commands.get("sec.refreshTests")();
  assert.equal(h.pending.length, 0, "older servers must not receive unsupported requests");
  assert.equal(h.roots().length, 0);
});

test("overlapping open anchors deduplicate compiler identities and disposal cancels pending requests", async t => {
  const h = harness(t, [document(), document("file:///workspace/production.sec")]);
  h.pending.shift().resolve(response()); await settle();
  h.pending.shift().resolve(response()); await settle();
  assert.equal(h.leaves().length, 1);
  const conflictRefresh = h.commands.get("sec.refreshTests")();
  h.pending.shift().resolve(response()); await settle();
  const foreign = metadata();
  for (const action of foreign.actions) { action.selection.targetArch = "armv7"; action.selection.variant = "board"; }
  h.pending.shift().resolve(response([foreign])); await conflictRefresh;
  assert.equal(h.roots().length, 0, "different target facts must not be pooled as one test view");
  assert.match(h.log.at(-1), /disagree/);
  const refresh = h.commands.get("sec.refreshTests")();
  const reply = h.pending.shift();
  h.dispose();
  assert.equal(reply.token.isCancellationRequested, true);
  reply.resolve(response()); await refresh;
  // No second anchor request may escape disposal.
  assert.equal(h.pending.length, 0);
});

test("canonical target selection refreshes native tests before old plan facts can remain visible", async t => {
  const h = harness(t);
  h.pending.shift().resolve(response()); await settle();
  const noop = () => {};
  h.vscode.StatusBarAlignment = { Left: 0 };
  h.vscode.window.activeTextEditor = { document: h.docs[0] };
  h.vscode.window.createStatusBarItem = () => ({ hide: noop, show: noop, dispose: noop });
  h.vscode.window.onDidChangeActiveTextEditor = () => disposable();
  h.vscode.window.showQuickPick = async choices => choices[1];
  h.vscode.window.showErrorMessage = message => assert.fail(message);
  h.vscode.workspace.onDidSaveTextDocument = () => disposable();
  h.vscode.commands.executeCommand = async name => h.commands.get(name)?.();
  h.commands.set("sec.refreshTargetStatus", noop);
  let selected = false;
  let selectedProfile;
  const send = h.client.sendRequest.bind(h.client);
  h.client.sendRequest = (method, params, token) => {
    if (method === "sec/targets") { return Promise.resolve([{ logicalTarget: "app", variant: "board", os: "linux", arch: "armv7", pointerWidthBits: 32, active: false, profiles: ["checked", "other"] }]); }
    if (method === "sec/selectTarget") { selected = true; selectedProfile = params.profile; return Promise.resolve(null); }
    return send(method, params, token);
  };
  const original = Module._load;
  let register;
  try {
    Module._load = function(name, ...args) { return name === "vscode" ? h.vscode : original.call(this, name, ...args); };
    delete require.cache[require.resolve(path.join(output, "targets.js"))];
    register = require(path.join(output, "targets.js")).registerTargetSelection;
  } finally { Module._load = original; }
  const context = { subscriptions: [] };
  t.after(() => context.subscriptions.forEach(item => item.dispose()));
  register(context, () => h.client); await settle();
  const switching = h.commands.get("sec.selectTarget")(); await settle();
  assert.equal(selected, true);
  assert.equal(selectedProfile, "checked", "profile selection reaches the canonical compiler request");
  assert.equal(h.roots().length, 0, "accepted target switch must invalidate old test target facts");
  const next = metadata();
  for (const action of next.actions) { action.selection.targetArch = "armv7"; action.selection.variant = "board"; }
  h.pending.shift().resolve(response([next])); await switching;
  assert.match(h.leaves()[0].description, /app\/board \(linux\/armv7\)/);
});

// startLSP builds and starts the real stdio language server.
async function startLSP(directory) {
  const binary = path.join(directory, process.platform === "win32" ? "lsp.exe" : "lsp");
  execFileSync("go", ["build", "-trimpath", "-o", binary, "./cmd/lsp"], { cwd: path.join(root, ".."), timeout: 60000 });
  const child = spawn(binary, [], { cwd: path.join(root, ".."), stdio: ["pipe", "pipe", "pipe"] });
  const exited = once(child, "exit");
  let buffer = Buffer.alloc(0), serial = 0;
  const requests = new Map();
  child.once("exit", (code, signal) => {
    for (const pending of requests.values()) { clearTimeout(pending.timeout); pending.reject(new Error(`LSP exited (${code ?? signal})`)); }
    requests.clear();
  });
  child.stderr.resume();
  const send = message => { const body = Buffer.from(JSON.stringify(message)); child.stdin.write(`Content-Length: ${body.length}\r\n\r\n`); child.stdin.write(body); };
  const request = (method, params) => new Promise((resolve, reject) => {
    const id = ++serial;
    const timeout = setTimeout(() => { requests.delete(id); reject(new Error(`LSP ${method} timed out`)); }, 20000);
    requests.set(id, { resolve, reject, timeout });
    send({ jsonrpc: "2.0", id, method, params });
  });
  child.stdout.on("data", chunk => {
    buffer = Buffer.concat([buffer, chunk]);
    for (;;) {
      const end = buffer.indexOf("\r\n\r\n"); if (end < 0) { return; }
      const match = /Content-Length: (\d+)/i.exec(buffer.subarray(0, end).toString());
      if (!match) { throw new Error("invalid LSP frame"); }
      const size = Number(match[1]); if (buffer.length < end + 4 + size) { return; }
      const message = JSON.parse(buffer.subarray(end + 4, end + 4 + size));
      buffer = buffer.subarray(end + 4 + size);
      const pending = requests.get(message.id);
      if (pending) { clearTimeout(pending.timeout); requests.delete(message.id); message.error ? pending.reject(new Error(message.error.message)) : pending.resolve(message.result); }
    }
  });
  const stop = async () => {
    for (const pending of requests.values()) { clearTimeout(pending.timeout); pending.reject(new Error("test ended")); }
    if (child.exitCode === null) { child.kill(); }
    await exited;
  };
  return { request, send, stop };
}

// A real stdio server supplies the schema/identity/range data used by the UI;
// the editor API is headless, while source discovery is the actual Go compiler.
test("native test items accept actual sec/tests responses from the stdio LSP", { timeout: 90000 }, async t => {
  const directory = fs.mkdtempSync(path.join(os.tmpdir(), "sec-testing-lsp-"));
  let cleanupProcess = async () => {};
  t.after(async () => { await cleanupProcess(); fs.rmSync(directory, { recursive: true, force: true }); });
  const lsp = await startLSP(directory);
  cleanupProcess = lsp.stop;
  const { request, send } = lsp;
  const initialized = await request("initialize", { capabilities: {} });
  send({ jsonrpc: "2.0", method: "initialized", params: {} });
  const source = path.join(directory, "case_test.sec");
  const sourceURI = require("node:url").pathToFileURL(source).toString();
  const text = 'module sample\ntest "literal / 𐐀.*" {}\n';
  fs.writeFileSync(source, text);
  send({ jsonrpc: "2.0", method: "textDocument/didOpen", params: { textDocument: { uri: sourceURI, languageId: "sec", version: 1, text } } });
  const h = harness(t, [document(sourceURI)], initialized.capabilities);
  const waiting = h.pending.shift();
  const result = await request("sec/tests", waiting.params);
  waiting.resolve(result); await settle();
  assert.equal(h.leaves().length, 1, JSON.stringify(result));
  assert.equal(h.leaves()[0].label, "literal / 𐐀.*");
  const actual = result.tests[0];
  assert.equal(h.leaves()[0].id, JSON.stringify([actual.location.uri, actual.module, actual.identity]));
  assert.deepEqual(h.leaves()[0].range.values, [actual.location.range.start.line, actual.location.range.start.character, actual.location.range.end.line, actual.location.range.end.character]);
  const [run, debug] = actual.actions;
  assert.equal(run.kind, "run");
  assert.equal(run.available, true);
  assert.deepEqual(run.command, ["test", "--json", "--target", `${run.selection.targetOS}-${run.selection.targetArch}`, "--run", run.selection.run, source]);
  assert.equal(debug.available, false);
  assert.equal(h.controller.profiles.length, 1, "the advertised execution path exposes one Run profile");
});

// Runs the advertised sec test command for the selected tests: one merged
// invocation per test compilation, edited sources saved first, and every
// sec test status mapped onto the native run (no second runner).
test("Run executes the published sec test command and maps the structured report", async t => {
  const { EventEmitter } = require("node:events");
  const calls = [];
  const report = { modules: [
    { module: "sample", files: ["/workspace/case_test.sec"], compiled: true, diagnostics: 0, tests: [
      { module: "sample", name: "passes", identity: ["passes"], file: "/workspace/case_test.sec", line: 2, column: 6, status: "passed", logs: ["note"] },
      { module: "sample", name: "fails", identity: ["fails"], file: "/workspace/case_test.sec", line: 3, column: 6, status: "failed",
        failures: [{ kind: "expect-failed", file: "/workspace/case_test.sec", line: 4, column: 5, notEqual: true, type: "int", expected: "3", actual: "2", message: "sum" }],
        subtests: [{ module: "sample", name: "child", identity: ["fails", "child"], file: "/workspace/case_test.sec", line: 5, column: 9, status: "failed", failures: [{ kind: "unexpected-error", unexpectedError: "ParseError.InvalidHeader(7)" }] }] },
      { module: "sample", name: "skips", identity: ["skips"], file: "/workspace/case_test.sec", line: 6, column: 6, status: "skipped", message: "later" },
      { module: "sample", name: "unavailable", identity: ["unavailable"], file: "/workspace/case_test.sec", line: 7, column: 6, status: "execution-unavailable", message: "no execution provider" }
    ] }
  ] };
  const childProcess = {
    compiler: "/tools/sec",
    spawn(command, args, options) {
      calls.push({ command, args, options });
      const child = new EventEmitter();
      child.stdout = new EventEmitter(); child.stderr = new EventEmitter();
      child.kill = () => {};
      setImmediate(() => { child.stderr.emit("data", Buffer.from("diagnostic\n")); child.stdout.emit("data", Buffer.from(JSON.stringify(report))); child.emit("close", 1); });
      return child;
    }
  };
  const executable = { experimental: { testDiscovery: { ...capabilities.experimental.testDiscovery, executionAvailable: true } } };
  const docs = [document("file:///workspace/case_test.sec")];
  let saved = 0;
  docs[0].isDirty = true; docs[0].save = async () => { saved++; return true; };
  const h = harness(t, docs, executable, childProcess);
  const runnable = (name, file = "file:///workspace/case_test.sec") => {
    const value = metadata(name, file);
    value.actions[0].available = true; value.actions[0].reason = "";
    value.actions[0].selection.run = `^(?:${name})$`;
    delete value.actions[0].selection.logicalTarget; delete value.actions[0].selection.variant;
    delete value.actions[1].selection.logicalTarget; delete value.actions[1].selection.variant;
    for (const action of value.actions) { action.selection.files = ["/workspace/case_test.sec"]; }
    value.actions[0].command = ["test", "--json", "--target", "linux-amd64", "--run", `^(?:${name})$`, "/workspace/case_test.sec"];
    return value;
  };
  const tests = ["passes", "fails", "skips", "unavailable", "dropped"].map(name => runnable(name));
  const blocked = metadata("blocked");
  tests.push(blocked);
  h.pending.shift().resolve(response(tests)); await settle();
  assert.equal(h.controller.profiles.length, 1);
  assert.match(h.leaves().find(item => item.label === "passes").description, /Run via sec test/);
  assert.match(h.leaves().find(item => item.label === "blocked").description, /Run\/Debug unavailable/);
  await h.controller.profiles[0].handler({ include: undefined, exclude: [] }, new Cancellation().token);
  assert.equal(calls.length, 1, "one test compilation is one sec test invocation");
  assert.equal(calls[0].command, "/tools/sec");
  assert.deepEqual(calls[0].args, ["test", "--json", "--target", "linux-amd64", "--run", "(?:^(?:dropped)$)|(?:^(?:fails)$)|(?:^(?:passes)$)|(?:^(?:skips)$)|(?:^(?:unavailable)$)", "/workspace/case_test.sec"]);
  assert.equal(calls[0].options.shell, false);
  assert.equal(saved, 1, "edited sources are saved before sec test reads them");
  const run = h.runs[0];
  assert.ok(run.ended);
  const byName = name => run.events.find(([kind, id]) => kind !== "started" && id === JSON.stringify(["file:///workspace/case_test.sec", "sample", [name]]));
  assert.equal(byName("passes")[0], "passed");
  const failed = byName("fails");
  assert.equal(failed[0], "failed");
  assert.equal(failed[2][0].message, "expected 3, actual 2 (type int): sum");
  assert.equal(failed[2][0].expectedOutput, "3");
  assert.deepEqual([failed[2][0].location.position.line, failed[2][0].location.position.character], [3, 4]);
  assert.equal(byName("skips")[0], "skipped");
  assert.match(byName("unavailable")[2].message, /execution-unavailable: no execution provider/);
  assert.match(byName("dropped")[2].message, /did not compile/);
  assert.match(byName("blocked")[2].message, /canonical test execution is unavailable/);
  const child = run.events.find(([kind, id]) => kind === "failed" && id.includes("child"));
  assert.equal(child[2][0].message, "unexpected error: ParseError.InvalidHeader(7)");
  assert.ok(run.output.some(([text]) => text.includes("diagnostic")));
  assert.ok(run.output.some(([text]) => text === "log: note\r\n"));
});

// End to end: the real LSP publishes the Run command, the Run profile
// executes it with the real sec compiler on the native track, and the
// outcomes reach the native run. Needs the Sec MLIR tools (SEC_MLIR_BIN)
// and clang on a linux/amd64 host.
test("Run executes real tests through sec test --json from real LSP metadata", { timeout: 300000 }, async t => {
  if (!process.env.SEC_MLIR_BIN || process.platform !== "linux" || process.arch !== "x64") { t.skip("needs SEC_MLIR_BIN on linux/amd64"); return; }
  const directory = fs.mkdtempSync(path.join(os.tmpdir(), "sec-testing-run-"));
  let stopLSP = async () => {};
  t.after(async () => { await stopLSP(); fs.rmSync(directory, { recursive: true, force: true }); });
  const compiler = path.join(directory, "sec");
  execFileSync("go", ["build", "-trimpath", "-o", compiler, "./cmd/compiler"], { cwd: path.join(root, ".."), timeout: 120000 });
  const lsp = await startLSP(directory);
  stopLSP = lsp.stop;
  const initialized = await lsp.request("initialize", { capabilities: {} });
  lsp.send({ jsonrpc: "2.0", method: "initialized", params: {} });
  fs.mkdirSync(path.join(directory, "calc"));
  fs.writeFileSync(path.join(directory, "calc", "calc.sec"), "module calc\n\nfn Add(a: int, b: int) int {\n    return a + b\n}\n");
  const source = path.join(directory, "calc", "calc_test.sec");
  const text = 'module calc\n\ntest "adds" {\n    testing.Expect(Add(1, 2) == 3)\n}\n\ntest "fails" {\n    testing.ExpectEqual(3, Add(1, 1), "sum")\n}\n\ntest "skips" {\n    testing.Skip("later")\n}\n';
  fs.writeFileSync(source, text);
  const sourceURI = require("node:url").pathToFileURL(source).toString();
  lsp.send({ jsonrpc: "2.0", method: "textDocument/didOpen", params: { textDocument: { uri: sourceURI, languageId: "sec", version: 1, text } } });
  const h = harness(t, [document(sourceURI)], initialized.capabilities, { ...require("node:child_process"), compiler });
  const waiting = h.pending.shift();
  waiting.resolve(await lsp.request("sec/tests", waiting.params)); await settle();
  assert.equal(h.leaves().length, 3);
  await h.controller.profiles[0].handler({ include: undefined, exclude: [] }, new Cancellation().token);
  const outcomes = Object.fromEntries(h.runs[0].events.filter(([kind]) => kind !== "started").map(([kind, id, messages]) => [JSON.parse(id)[2][0], { kind, messages }]));
  assert.equal(outcomes.adds?.kind, "passed", JSON.stringify(h.runs[0]));
  assert.equal(outcomes.fails?.kind, "failed");
  assert.equal(outcomes.fails.messages[0].message, "expected 3, actual 2 (type int): sum");
  assert.equal(outcomes.fails.messages[0].location.position.line, 7);
  assert.equal(outcomes.skips?.kind, "skipped");
});

function namedMetadata(name, project = "/workspace/project", variant = "first", profile = "checked") {
  const protocol = require(path.join(output, "testingProtocol.js"));
  const file = path.join(project, "calc", "context_test.sec");
  const value = metadata(name, require("node:url").pathToFileURL(file).toString(), "calc");
  for (const action of value.actions) {
    Object.assign(action.selection, { logicalTarget: "app", variant, profile, files: [file], projectRoot: project, projectFiles: ["calc/context_test.sec"], run: `^(?:${name})$` });
  }
  value.actions[0].available = true; value.actions[0].reason = "";
  value.actions[0].command = protocol.secTestArguments("linux", "amd64", value.actions[0].selection.run, [file], value.actions[0].selection);
  return value;
}

test("named Run keeps compiler plan, canonical files and project working directory", async () => {
  const protocol = require(path.join(output, "testingProtocol.js"));
  const first = namedMetadata("context");
  const decoded = protocol.decodeTestDiscovery(response([first])).tests[0];
  const single = protocol.planTestRuns([decoded]).runs[0];
  assert.deepEqual(single.args, first.actions[0].command, "one Run uses the exact compiler command");
  assert.equal(single.cwd, "/workspace/project");
  for (const other of [namedMetadata("other", "/workspace/another"), namedMetadata("other", "/workspace/project", "second"), namedMetadata("other", "/workspace/project", "first", "other")]) {
    assert.equal(protocol.planTestRuns([first, other]).runs.length, 2, "distinct project/Variant/Profile contexts cannot merge");
  }
  const corrupt = structuredClone(first); corrupt.actions[0].command = ["test", "--json", "/workspace/fallback_test.sec"];
  assert.throws(() => protocol.decodeTestDiscovery(response([corrupt])), /Invalid sec test command/);
});

test("named Run revalidates snapshots and rejects host-plan result substitution", async t => {
  const executable = { experimental: { testDiscovery: { ...capabilities.experimental.testDiscovery, executionAvailable: true } } };
  for (const changed of [true, false]) {
    const test = namedMetadata("context");
    let executions = 0;
    const { EventEmitter } = require("node:events");
    const childProcess = { compiler: "/tools/sec", spawn() {
      executions++;
      const child = new EventEmitter(); child.stdout = new EventEmitter(); child.stderr = new EventEmitter(); child.kill = () => {};
      setImmediate(() => {
        child.stdout.emit("data", Buffer.from(JSON.stringify({ modules: [{ module: "calc", compiled: true, files: test.actions[0].selection.files, diagnostics: 0,
          plan: { target: "app", variant: "host-fallback", profile: "checked", platform: "linux-amd64" },
          tests: [{ module: "calc", name: "context", identity: ["context"], file: test.actions[0].selection.files[0], line: 1, column: 1, status: "passed" }] }] })));
        child.emit("close", 0);
      });
      return child;
    } };
    const h = harness(t, [document(test.location.uri)], executable, childProcess);
    h.pending.shift().resolve(response([test])); await settle();
    h.client.sendRequest = async () => response([changed ? namedMetadata("context", "/workspace/project", "second") : test]);
    await h.controller.profiles[0].handler({ include: undefined, exclude: [] }, new Cancellation().token);
    assert.equal(executions, changed ? 0 : 1);
    assert.ok(!h.runs[0].events.some(([kind]) => kind === "passed"), "wrong/stale context cannot report success");
    const error = h.runs[0].events.find(([kind]) => kind === "errored");
    assert.match(error?.[2].message ?? "", changed ? /plan changed/ : /different Target\/Variant\/Profile/);
  }
});

test("named editor Run executes an explicit profile through real LSP and native CLI", { timeout: 300000 }, async t => {
  if (!process.env.SEC_MLIR_BIN || process.platform !== "linux" || process.arch !== "x64") { t.skip("needs SEC_MLIR_BIN on linux/amd64"); return; }
  const directory = fs.mkdtempSync(path.join(os.tmpdir(), "sec-named-editor-run-"));
  let stop = async () => {};
  t.after(async () => { await stop(); fs.rmSync(directory, { recursive: true, force: true }); });
  const project = path.join(directory, "project");
  fs.cpSync(path.join(root, "../testdata/projects/test_named_scope"), project, { recursive: true });
  fs.mkdirSync(path.join(project, ".sec"));
  fs.renameSync(path.join(project, "manifest.toml"), path.join(project, ".sec/sec.toml"));
  const compiler = path.join(directory, "sec");
  execFileSync("go", ["build", "-trimpath", "-o", compiler, "./cmd/compiler"], { cwd: path.join(root, ".."), timeout: 120000 });
  const lsp = await startLSP(directory); stop = lsp.stop;
  const initialized = await lsp.request("initialize", { capabilities: {} });
  lsp.send({ jsonrpc: "2.0", method: "initialized", params: {} });
  const file = path.join(project, "calc/context_test.sec");
  const sourceURI = require("node:url").pathToFileURL(file).toString();
  const text = fs.readFileSync(file, "utf8");
  lsp.send({ jsonrpc: "2.0", method: "textDocument/didOpen", params: { textDocument: { uri: sourceURI, languageId: "sec", version: 1, text } } });
  await lsp.request("sec/selectTarget", { uri: sourceURI, logicalTarget: "app", variant: "first", profile: "other" });
  const calls = [];
  const actual = require("node:child_process");
  const h = harness(t, [document(sourceURI)], initialized.capabilities, { compiler, spawn(command, args, options) {
    calls.push({ command, args, cwd: options.cwd }); return actual.spawn(command, args, options);
  } });
  const waiting = h.pending.shift(); waiting.resolve(await lsp.request("sec/tests", waiting.params)); await settle();
  h.client.sendRequest = (method, params) => lsp.request(method, params);
  const chosen = h.leaves().find(item => item.label === "override");
  assert.ok(chosen, JSON.stringify(h.log));
  await h.controller.profiles[0].handler({ include: [chosen], exclude: [] }, new Cancellation().token);
  assert.equal(calls.length, 1, JSON.stringify(h.runs[0]));
  assert.equal(calls[0].cwd, project);
  assert.deepEqual(calls[0].args, ["test", "--json", "app", "--variant", "first", "--profile", "other", "--target", "linux-amd64", "--run", "^(?:override)$", "--file", "calc/context_test.sec"]);
  assert.deepEqual(h.runs[0].events.filter(([kind]) => kind !== "started").map(([kind]) => kind), ["passed"], JSON.stringify(h.runs[0]));
  await lsp.request("sec/selectTarget", { uri: sourceURI, logicalTarget: "app", variant: "foreign", profile: "checked" });
  const foreign = await lsp.request("sec/tests", { textDocument: { uri: sourceURI }, scope: "module" });
  const action = foreign.tests[0].actions.find(action => action.kind === "run");
  assert.equal(action.available, false); assert.equal(action.command, undefined); assert.match(action.reason, /execution provider.*linux-arm64/);
});
