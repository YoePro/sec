"use strict";
var __createBinding = (this && this.__createBinding) || (Object.create ? (function(o, m, k, k2) {
    if (k2 === undefined) k2 = k;
    var desc = Object.getOwnPropertyDescriptor(m, k);
    if (!desc || ("get" in desc ? !m.__esModule : desc.writable || desc.configurable)) {
      desc = { enumerable: true, get: function() { return m[k]; } };
    }
    Object.defineProperty(o, k2, desc);
}) : (function(o, m, k, k2) {
    if (k2 === undefined) k2 = k;
    o[k2] = m[k];
}));
var __setModuleDefault = (this && this.__setModuleDefault) || (Object.create ? (function(o, v) {
    Object.defineProperty(o, "default", { enumerable: true, value: v });
}) : function(o, v) {
    o["default"] = v;
});
var __importStar = (this && this.__importStar) || (function () {
    var ownKeys = function(o) {
        ownKeys = Object.getOwnPropertyNames || function (o) {
            var ar = [];
            for (var k in o) if (Object.prototype.hasOwnProperty.call(o, k)) ar[ar.length] = k;
            return ar;
        };
        return ownKeys(o);
    };
    return function (mod) {
        if (mod && mod.__esModule) return mod;
        var result = {};
        if (mod != null) for (var k = ownKeys(mod), i = 0; i < k.length; i++) if (k[i] !== "default") __createBinding(result, mod, k[i]);
        __setModuleDefault(result, mod);
        return result;
    };
})();
Object.defineProperty(exports, "__esModule", { value: true });
exports.registerTesting = registerTesting;
const vscode = __importStar(require("vscode"));
const child_process_1 = require("child_process");
const path = __importStar(require("path"));
const url_1 = require("url");
const testingProtocol_1 = require("./testingProtocol");
// Display compiler-owned discoveries in the native Test Explorer and run them
// through the canonical sec test --json path when the server advertises it:
// the Run profile executes the Run commands the compiler published, never a
// second runner, and maps the structured report onto the editor test run.
// Debug stays unavailable (LT-K).
// Rules: rules/tooling/testing.md §§29–31,35.3,39.1–39.8,46.3.
function registerTesting(context, getClient, compilerPath = () => "sec") {
    const controller = vscode.tests.createTestController("sec.tests", "SEC Tests");
    const output = vscode.window.createOutputChannel("SEC Tests");
    const known = new Map();
    let profile;
    let generation = 0;
    let disposed = false;
    let timer;
    let pending;
    const sources = () => vscode.workspace.textDocuments.filter(document => document.languageId === "sec" && document.uri.scheme === "file" && !document.isClosed);
    const clearTimer = () => { if (timer !== undefined) {
        clearTimeout(timer);
        timer = undefined;
    } };
    const invalidate = () => {
        ++generation;
        pending?.cancel();
        known.clear();
        if (!disposed) {
            controller.items.replace([]);
        }
    };
    const refresh = async (token) => {
        clearTimer();
        invalidate();
        if (disposed || token?.isCancellationRequested) {
            return;
        }
        const current = generation;
        const client = getClient();
        const documents = sources().map(document => ({ document, version: document.version }));
        if (!client?.isRunning() || !documents.length) {
            return;
        }
        if (!(0, testingProtocol_1.supportsTestDiscovery)(client.initializeResult?.capabilities)) {
            output.appendLine("Compiler test discovery is unavailable. Use an LSP server advertising sec/tests module discovery.");
            return;
        }
        const executable = (0, testingProtocol_1.supportsTestExecution)(client.initializeResult?.capabilities);
        if (executable && !profile) {
            profile = controller.createRunProfile("Run", vscode.TestRunProfileKind.Run, (request, token) => runTests(request, token), true);
        }
        const request = new vscode.CancellationTokenSource();
        pending = request;
        const cancellation = token?.onCancellationRequested(() => { if (generation === current) {
            invalidate();
        } });
        const obsolete = () => disposed || generation !== current || request.token.isCancellationRequested || getClient() !== client || !client.isRunning() || documents.some(({ document, version }) => document.isClosed || document.version !== version);
        try {
            const discovered = new Map();
            const reasons = new Set();
            // Query open module anchors; only the compiler decides which sibling files
            // and declarations participate. Never recursively scan a project or parse
            // a test declaration in the editor.
            for (const { document } of documents) {
                const raw = await client.sendRequest("sec/tests", { textDocument: { uri: document.uri.toString() }, scope: "module" }, request.token);
                if (obsolete()) {
                    return;
                }
                const result = (0, testingProtocol_1.decodeTestDiscovery)(raw);
                if (!result.compilationValid) {
                    output.appendLine(`${document.uri.toString()}: test compilation is invalid; see compiler diagnostics in Problems.`);
                    continue;
                }
                for (const test of result.tests) {
                    const id = (0, testingProtocol_1.compilerTestID)(test);
                    const previous = discovered.get(id);
                    if (previous && JSON.stringify(previous) !== JSON.stringify(test)) {
                        throw new Error("Open module views disagree on test metadata or target; select a consistent target and refresh");
                    }
                    discovered.set(id, test);
                    for (const action of test.actions) {
                        if (!action.available) {
                            reasons.add(`${action.kind}: ${action.reason}`);
                        }
                    }
                }
            }
            if (obsolete()) {
                return;
            }
            const files = new Map();
            for (const [id, test] of [...discovered].sort(([a], [b]) => a < b ? -1 : a > b ? 1 : 0)) {
                const uri = vscode.Uri.parse(test.location.uri);
                let file = files.get(test.location.uri);
                if (!file) {
                    file = controller.createTestItem(JSON.stringify(["file", test.location.uri]), vscode.workspace.asRelativePath(uri, true), uri);
                    file.description = availability(test);
                    files.set(test.location.uri, file);
                }
                const item = controller.createTestItem(id, test.name, uri);
                const { start, end } = test.location.range;
                item.range = new vscode.Range(start.line, start.character, end.line, end.character);
                const plan = test.actions[0].selection;
                const target = plan.logicalTarget ? `${plan.logicalTarget}/${plan.variant ?? "?"}${plan.profile ? ` [${plan.profile}]` : ""} (${plan.targetOS}/${plan.targetArch})` : `${plan.targetOS || "?"}/${plan.targetArch || "?"}`;
                item.description = `${test.category} · ${test.module} · ${target} · ${availability(test)}`;
                item.sortText = `${start.line.toString().padStart(12, "0")}:${start.character.toString().padStart(12, "0")}`;
                file.children.add(item);
                known.set(id, test);
            }
            controller.items.replace([...files.values()]);
            for (const reason of reasons) {
                output.appendLine(reason);
            }
            if (discovered.size && !executable) {
                output.appendLine("Execution/debugging are not connected in this extension. No tests were run or assigned an outcome.");
            }
        }
        catch (error) {
            if (!obsolete()) {
                controller.items.replace([]);
                output.appendLine(`Test discovery unavailable: ${error instanceof Error ? error.message : String(error)}`);
            }
        }
        finally {
            cancellation?.dispose();
            request.dispose();
            if (pending === request) {
                pending = undefined;
            }
        }
    };
    // runTests executes the requested tests through sec test --json, one
    // invocation per test compilation (directory and target), after saving
    // their edited sources: sec test compiles the files on disk.
    // Rules: rules/tooling/testing.md §§28.6–28.7,29–31,39.5–39.7.
    const runTests = async (request, token) => {
        const excluded = new Set((request.exclude ?? []).map(item => item.id));
        const selected = [];
        const visit = (item) => {
            if (excluded.has(item.id)) {
                return;
            }
            const test = known.get(item.id);
            if (test) {
                selected.push({ item, test });
                return;
            }
            item.children.forEach(visit);
        };
        if (request.include) {
            request.include.forEach(visit);
        }
        else {
            controller.items.forEach(visit);
        }
        const run = controller.createTestRun(request);
        const items = new Map(selected.map(({ item, test }) => [(0, testingProtocol_1.discoveredResultKey)(test), item]));
        try {
            const plan = (0, testingProtocol_1.planTestRuns)(selected.map(({ test }) => test));
            for (const { test, reason } of plan.unavailable) {
                const item = items.get((0, testingProtocol_1.discoveredResultKey)(test));
                if (item) {
                    run.errored(item, new vscode.TestMessage(reason));
                    items.delete((0, testingProtocol_1.discoveredResultKey)(test));
                }
            }
            for (const planned of plan.runs) {
                if (token.isCancellationRequested) {
                    break;
                }
                const files = new Set(planned.tests.flatMap(test => test.actions.find(action => action.kind === "run").selection.files.map(file => path.resolve(file))));
                for (const document of vscode.workspace.textDocuments) {
                    const file = document.uri.scheme === "file" ? path.resolve(document.uri.fsPath ?? (0, url_1.fileURLToPath)(document.uri.toString())) : "";
                    const relative = planned.context.projectRoot && file ? path.relative(planned.context.projectRoot, file) : undefined;
                    const inProject = relative !== undefined && relative !== ".." && !relative.startsWith(`..${path.sep}`) && !path.isAbsolute(relative);
                    if (document.isDirty && (files.has(file) || inProject)) {
                        if (!await document.save()) {
                            throw new Error("Test sources could not be saved; no command was executed");
                        }
                    }
                }
                if (planned.context.projectRoot) {
                    const client = getClient();
                    if (!client?.isRunning()) {
                        throw new Error("Compiler discovery is unavailable; no command was executed");
                    }
                    const fresh = (0, testingProtocol_1.decodeTestDiscovery)(await client.sendRequest("sec/tests", { textDocument: { uri: planned.tests[0].location.uri }, scope: "module" }, token));
                    for (const test of planned.tests) {
                        const current = fresh.tests.find(candidate => (0, testingProtocol_1.compilerTestID)(candidate) === (0, testingProtocol_1.compilerTestID)(test));
                        const before = test.actions.find(action => action.kind === "run");
                        const after = current?.actions.find(action => action.kind === "run");
                        if (!fresh.compilationValid || !after?.available || JSON.stringify(after.selection) !== JSON.stringify(before?.selection)) {
                            throw new Error(after?.reason || "The selected test plan changed; rediscover tests before running");
                        }
                    }
                }
                if (token.isCancellationRequested) {
                    break;
                }
                for (const test of planned.tests) {
                    const item = items.get((0, testingProtocol_1.discoveredResultKey)(test));
                    if (item) {
                        run.started(item);
                    }
                }
                const outcome = await execute(compilerPath(), planned.args, planned.cwd, token, text => run.appendOutput(text.replace(/\r?\n/g, "\r\n")));
                const reported = new Set();
                if (outcome.stdout) {
                    try {
                        const report = (0, testingProtocol_1.decodeSecTestReport)(JSON.parse(outcome.stdout));
                        (0, testingProtocol_1.validateTestReportContext)(report, planned);
                        for (const module of report.modules) {
                            for (const record of module.tests) {
                                const key = (0, testingProtocol_1.resultKey)(record.file, record.module, record.identity);
                                const item = items.get(key);
                                if (!item) {
                                    continue;
                                }
                                reported.add(key);
                                apply(run, item, record);
                                items.delete(key);
                            }
                        }
                    }
                    catch (error) {
                        outcome.error = `sec test returned no readable result: ${error instanceof Error ? error.message : String(error)}`;
                    }
                }
                for (const test of planned.tests) {
                    const key = (0, testingProtocol_1.discoveredResultKey)(test);
                    const item = items.get(key);
                    if (!item || reported.has(key)) {
                        continue;
                    }
                    run.errored(item, new vscode.TestMessage(token.isCancellationRequested ? "the test run was cancelled" :
                        outcome.error ?? "sec test reported no result for this test; its test module did not compile (see the test output and Problems)"));
                }
            }
        }
        catch (error) {
            for (const { item, test } of selected) {
                if (items.has((0, testingProtocol_1.discoveredResultKey)(test))) {
                    run.errored(item, new vscode.TestMessage(error instanceof Error ? error.message : String(error)));
                }
            }
        }
        finally {
            run.end();
        }
    };
    // apply maps one sec test result record (and its subtests) onto the run.
    const apply = (run, item, record) => {
        for (const log of record.logs ?? []) {
            run.appendOutput(`log: ${log}\r\n`, undefined, item);
        }
        const location = (file, line, column) => file && line ? new vscode.Location(vscode.Uri.file(file), new vscode.Position(line - 1, Math.max(0, (column ?? 1) - 1))) : undefined;
        switch (record.status) {
            case "passed":
                run.passed(item);
                break;
            case "skipped":
                run.skipped(item);
                if (record.message) {
                    run.appendOutput(`skipped: ${record.message}\r\n`, undefined, item);
                }
                break;
            case "not-run":
                run.skipped(item);
                run.appendOutput(`${record.message ?? "not run"}\r\n`, undefined, item);
                break;
            case "failed":
                run.failed(item, (record.failures ?? []).map(failure => {
                    const message = failure.notEqual && failure.expected !== undefined && failure.actual !== undefined
                        ? vscode.TestMessage.diff((0, testingProtocol_1.failureText)(failure), failure.expected, failure.actual) : new vscode.TestMessage((0, testingProtocol_1.failureText)(failure));
                    message.location = location(failure.file, failure.line, failure.column);
                    return message;
                }));
                break;
            default: run.errored(item, new vscode.TestMessage(`${record.status}${record.message ? `: ${record.message}` : ""}`));
        }
        // Subtests are discovered during execution (testing.md § 27.5).
        for (const subtest of record.subtests ?? []) {
            const id = JSON.stringify([item.id, ...subtest.identity]);
            const child = controller.createTestItem(id, subtest.name, item.uri);
            item.children.add(child);
            apply(run, child, subtest);
        }
    };
    const schedule = () => {
        if (disposed) {
            return;
        }
        invalidate();
        clearTimer();
        timer = setTimeout(() => { timer = undefined; void refresh(); }, 200);
    };
    controller.resolveHandler = async () => { await refresh(); };
    controller.refreshHandler = refresh;
    const watchers = [vscode.workspace.createFileSystemWatcher("**/*.{sec,se}"), vscode.workspace.createFileSystemWatcher("**/.sec/sec.toml")];
    context.subscriptions.push(controller, output, vscode.commands.registerCommand("sec.refreshTests", () => refresh()), vscode.workspace.onDidOpenTextDocument(document => { if (document.languageId === "sec") {
        schedule();
    } }), vscode.workspace.onDidChangeTextDocument(event => { if (event.document.languageId === "sec" || event.document.uri.path.endsWith("/.sec/sec.toml")) {
        schedule();
    } }), vscode.workspace.onDidCloseTextDocument(document => { if (document.languageId === "sec") {
        schedule();
    } }), vscode.workspace.onDidChangeWorkspaceFolders(schedule), vscode.workspace.onDidChangeConfiguration(event => { if (event.affectsConfiguration("sec")) {
        schedule();
    } }), ...watchers, ...watchers.flatMap(watcher => [watcher.onDidCreate(schedule), watcher.onDidChange(schedule), watcher.onDidDelete(schedule)]), { dispose() { disposed = true; clearTimer(); invalidate(); } });
    const client = getClient();
    if (client) {
        context.subscriptions.push(client.onDidChangeState(schedule));
    }
    void refresh();
}
function availability(test) {
    return test.actions.some(action => action.kind === "run" && action.available) ? "Run via sec test · Debug unavailable" : "Run/Debug unavailable";
}
// execute runs sec directly (no shell) and collects its JSON report; the test
// output receives its diagnostics. Cancellation terminates the process.
function execute(command, args, cwd, token, log) {
    return new Promise(resolve => {
        let stdout = "";
        const child = (0, child_process_1.spawn)(command, args, { cwd, shell: false });
        const cancel = token.onCancellationRequested(() => child.kill());
        child.stdout?.on("data", chunk => { stdout += chunk.toString(); });
        child.stderr?.on("data", chunk => log(chunk.toString()));
        child.on("error", error => { cancel.dispose(); resolve({ stdout: "", error: `cannot start ${command}: ${error.message}` }); });
        child.on("close", () => { cancel.dispose(); resolve({ stdout: stdout.trim() }); });
    });
}
//# sourceMappingURL=testing.js.map