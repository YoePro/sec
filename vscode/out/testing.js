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
const testingProtocol_1 = require("./testingProtocol");
// Display compiler-owned discoveries in the native Test Explorer. Discovery is
// deliberately separate from execution: no run/debug profile or TestRun exists
// until the canonical sec test path exposes an execution adapter.
// Rules: rules/tooling/testing.md §§35.3,39.1–39.8,46.3.
function registerTesting(context, getClient) {
    const controller = vscode.tests.createTestController("sec.tests", "SEC Tests");
    const output = vscode.window.createOutputChannel("SEC Tests");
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
                    file.description = "Run/Debug unavailable";
                    files.set(test.location.uri, file);
                }
                const item = controller.createTestItem(id, test.name, uri);
                const { start, end } = test.location.range;
                item.range = new vscode.Range(start.line, start.character, end.line, end.character);
                const plan = test.actions[0].selection;
                const target = plan.logicalTarget ? `${plan.logicalTarget}/${plan.variant ?? "?"} (${plan.targetOS}/${plan.targetArch})` : `${plan.targetOS || "?"}/${plan.targetArch || "?"}`;
                item.description = `${test.category} · ${test.module} · ${target} · Run/Debug unavailable`;
                item.sortText = `${start.line.toString().padStart(12, "0")}:${start.character.toString().padStart(12, "0")}`;
                file.children.add(item);
            }
            controller.items.replace([...files.values()]);
            for (const reason of reasons) {
                output.appendLine(reason);
            }
            if (discovered.size) {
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
//# sourceMappingURL=testing.js.map