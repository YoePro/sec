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
function harness(t, docs = [document()], initialCapabilities = capabilities) {
  const events = Object.fromEntries(["open", "change", "close", "folders", "configuration", "state"].map(name => [name, event()]));
  const watchers = [];
  const pending = [];
  const commands = new Map();
  const log = [];
  const collection = () => {
    const entries = new Map();
    return { entries, replace(items) { entries.clear(); for (const item of items) { entries.set(item.id, item); } }, add(item) { assert.ok(!entries.has(item.id), "duplicate native test ID"); entries.set(item.id, item); } };
  };
  const controller = {
    items: collection(),
    createTestItem(id, label, source) { return { id, label, uri: source, children: collection(), description: undefined, range: undefined }; },
    createRunProfile() { assert.fail("unavailable execution must not expose an enabled profile"); },
    createTestRun() { assert.fail("discovery must never fabricate a test run or outcome"); },
    dispose() {}
  };
  const vscode = {
    tests: { createTestController(id, label) { assert.equal(id, "sec.tests"); assert.equal(label, "SEC Tests"); return controller; } },
    CancellationTokenSource: Cancellation,
    Uri: { parse: uri },
    Range: class { constructor(...values) { this.values = values; } },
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
    Module._load = function(name, ...args) { return name === "vscode" ? vscode : original.call(this, name, ...args); };
    delete require.cache[require.resolve(path.join(output, "testing.js"))];
    register = require(path.join(output, "testing.js")).registerTesting;
  } finally { Module._load = original; }
  const context = { subscriptions: [] };
  register(context, () => client);
  const dispose = () => { for (const item of context.subscriptions.splice(0)) { item.dispose(); } };
  t.after(dispose);
  return { controller, pending, commands, events, watchers, client, docs, log, dispose, vscode,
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
  const send = h.client.sendRequest.bind(h.client);
  h.client.sendRequest = (method, params, token) => {
    if (method === "sec/targets") { return Promise.resolve([{ logicalTarget: "app", variant: "board", os: "linux", arch: "armv7", pointerWidthBits: 32, active: false }]); }
    if (method === "sec/selectTarget") { selected = true; return Promise.resolve(null); }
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
  assert.equal(h.roots().length, 0, "accepted target switch must invalidate old test target facts");
  const next = metadata();
  for (const action of next.actions) { action.selection.targetArch = "armv7"; action.selection.variant = "board"; }
  h.pending.shift().resolve(response([next])); await switching;
  assert.match(h.leaves()[0].description, /app\/board \(linux\/armv7\)/);
});

// A real stdio server supplies the schema/identity/range data used by the UI;
// the editor API is headless, while source discovery is the actual Go compiler.
test("native test items accept actual sec/tests responses from the stdio LSP", { timeout: 90000 }, async t => {
  const directory = fs.mkdtempSync(path.join(os.tmpdir(), "sec-testing-lsp-"));
  let cleanupProcess = async () => {};
  t.after(async () => { await cleanupProcess(); fs.rmSync(directory, { recursive: true, force: true }); });
  const binary = path.join(directory, process.platform === "win32" ? "lsp.exe" : "lsp");
  execFileSync("go", ["build", "-trimpath", "-o", binary, "./cmd/lsp"], { cwd: path.join(root, ".."), timeout: 60000 });
  const child = spawn(binary, [], { cwd: path.join(root, ".."), stdio: ["pipe", "pipe", "pipe"] });
  const exited = once(child, "exit");
  let buffer = Buffer.alloc(0), serial = 0;
  const requests = new Map();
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
  cleanupProcess = async () => {
    for (const pending of requests.values()) { clearTimeout(pending.timeout); pending.reject(new Error("test ended")); }
    if (child.exitCode === null) { child.kill(); }
    await exited;
  };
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
  assert.ok(actual.actions.every(action => !action.available));
});
