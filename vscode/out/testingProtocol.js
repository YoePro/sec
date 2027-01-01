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
exports.supportsTestDiscovery = supportsTestDiscovery;
exports.compilerTestID = compilerTestID;
exports.decodeTestDiscovery = decodeTestDiscovery;
exports.supportsTestExecution = supportsTestExecution;
exports.secTestArguments = secTestArguments;
exports.planTestRuns = planTestRuns;
exports.decodeSecTestReport = decodeSecTestReport;
exports.validateTestReportContext = validateTestReportContext;
exports.resultKey = resultKey;
exports.discoveredResultKey = discoveredResultKey;
exports.failureText = failureText;
// Read-only compiler discovery protocol and the sec test --json result
// schema. No Sec source text is parsed here.
// Rules: rules/tooling/testing.md §§6,31.5,39.1–39.7; cmd/lsp/TEST_DISCOVERY.md.
const path = __importStar(require("path"));
const url_1 = require("url");
const record = (value) => typeof value === "object" && value !== null && !Array.isArray(value);
const text = (value) => typeof value === "string" && value.length > 0;
const point = (value) => record(value) && Number.isSafeInteger(value.line) && Number(value.line) >= 0 && Number.isSafeInteger(value.character) && Number(value.character) >= 0;
const precedes = (a, b) => a.line < b.line || (a.line === b.line && a.character <= b.character);
// Check the server capability before querying an optional extension method.
// Rules: rules/tooling/testing.md §§35.3,39.1–39.7.
function supportsTestDiscovery(capabilities) {
    if (!record(capabilities) || !record(capabilities.experimental)) {
        return false;
    }
    const value = capabilities.experimental.testDiscovery;
    return record(value) && value.method === "sec/tests" && Array.isArray(value.scopes) && value.scopes.includes("module");
}
// IDs encode the complete structured identity and source URI, without slash
// joining display names or confusing equal module names in different projects.
// Rules: rules/tooling/testing.md §§6,39.4.
function compilerTestID(test) {
    return JSON.stringify([test.location.uri, test.module, test.identity]);
}
// Validate the transport fields this UI consumes, without reimplementing Sec
// discovery, source selection, test semantics, or execution policy.
// Rules: rules/tooling/testing.md §§31.5,39.1–39.7.
function decodeTestDiscovery(value) {
    if (!record(value) || value.compilationMode !== "test" || value.scope !== "module" || typeof value.compilationValid !== "boolean" || !Array.isArray(value.tests) || !Array.isArray(value.actions)) {
        throw new Error("Invalid compiler test discovery response");
    }
    if (!value.compilationValid && (value.tests.length || value.actions.length)) {
        throw new Error("Invalid compilation exposed test metadata");
    }
    const ids = new Set();
    const tests = [];
    for (const test of value.tests) {
        if (!record(test) || !text(test.module) || !text(test.name) || !Array.isArray(test.identity) || !test.identity.length || !test.identity.every(text) || (test.category !== "white-box" && test.category !== "integration") || !record(test.location) || !text(test.location.uri) || !record(test.location.range) || !point(test.location.range.start) || !point(test.location.range.end) || !precedes(test.location.range.start, test.location.range.end) || !Array.isArray(test.actions)) {
            throw new Error("Invalid compiler test metadata");
        }
        const uri = new URL(test.location.uri);
        if (uri.protocol !== "file:" || !uri.pathname) {
            throw new Error("Test location is not a file URI");
        }
        const kinds = new Set();
        const actions = [];
        for (const action of test.actions) {
            if (!record(action) || (action.kind !== "run" && action.kind !== "debug") || typeof action.available !== "boolean" || typeof action.reason !== "string" || (!action.available && !action.reason) || kinds.has(action.kind)) {
                throw new Error("Invalid compiler test action metadata");
            }
            const selection = action.selection;
            if (!record(selection) || selection.scope !== "test" || selection.module !== test.module || !Array.isArray(selection.identity) || JSON.stringify(selection.identity) !== JSON.stringify(test.identity) || !Array.isArray(selection.files) || !selection.files.length || !selection.files.every(text) || typeof selection.run !== "string" || typeof selection.targetOS !== "string" || typeof selection.targetArch !== "string" || (selection.logicalTarget !== undefined && typeof selection.logicalTarget !== "string") || (selection.variant !== undefined && typeof selection.variant !== "string") || (selection.profile !== undefined && typeof selection.profile !== "string") || (selection.projectRoot !== undefined && !text(selection.projectRoot)) || (selection.projectFiles !== undefined && (!Array.isArray(selection.projectFiles) || selection.projectFiles.length !== selection.files.length || !selection.projectFiles.every(text)))) {
                throw new Error("Invalid compiler test selection context");
            }
            kinds.add(action.kind);
            // An available Run carries exactly the canonical sec test invocation of
            // its selection; anything else is not executed (no second runner).
            let command;
            if (action.kind === "run" && action.available) {
                const expected = secTestArguments(selection.targetOS, selection.targetArch, selection.run, selection.files, selection);
                if (!Array.isArray(action.command) || JSON.stringify(action.command) !== JSON.stringify(expected)) {
                    throw new Error("Invalid sec test command for an available Run action");
                }
                command = expected;
            }
            else if (action.command !== undefined) {
                throw new Error("Unavailable action carries a command");
            }
            actions.push({ kind: action.kind, available: action.available, reason: action.reason, selection: {
                    scope: "test", module: test.module, identity: [...test.identity], files: [...selection.files], run: selection.run,
                    targetOS: selection.targetOS, targetArch: selection.targetArch, logicalTarget: selection.logicalTarget, variant: selection.variant, profile: selection.profile,
                    projectRoot: selection.projectRoot, projectFiles: selection.projectFiles ? [...selection.projectFiles] : undefined
                }, command });
        }
        if (!kinds.has("run") || !kinds.has("debug")) {
            throw new Error("Compiler omitted Run/Debug availability");
        }
        // Detach response storage: late client/provider changes cannot edit a tree
        // whose metadata was validated at a different source snapshot.
        const copy = {
            module: test.module, identity: [...test.identity], name: test.name, category: test.category,
            location: { uri: test.location.uri, range: { start: { ...test.location.range.start }, end: { ...test.location.range.end } } }, actions
        };
        const id = compilerTestID(copy);
        if (ids.has(id)) {
            throw new Error("Duplicate compiler test identity");
        }
        ids.add(id);
        tests.push(copy);
    }
    return { compilationValid: value.compilationValid, tests };
}
// The server can run tests through sec test --json (LT-J).
// Rules: rules/tooling/testing.md §§35.3,39.5–39.7.
function supportsTestExecution(capabilities) {
    if (!supportsTestDiscovery(capabilities) || !record(capabilities) || !record(capabilities.experimental)) {
        return false;
    }
    const value = capabilities.experimental.testDiscovery;
    return record(value) && value.executionAvailable === true;
}
function secTestArguments(targetOS, targetArch, run, files, context = {}) {
    const args = ["test", "--json"];
    if (context.logicalTarget) {
        if (!context.variant || !context.projectRoot || context.projectFiles?.length !== files.length) {
            throw new Error("Incomplete named test plan");
        }
        args.push(context.logicalTarget, "--variant", context.variant);
        if (context.profile) {
            args.push("--profile", context.profile);
        }
    }
    else if (context.variant || context.profile) {
        throw new Error("Profile/Variant without a logical Target");
    }
    args.push("--target", `${targetOS}-${targetArch}`);
    if (run) {
        args.push("--run", run);
    }
    if (context.projectRoot) {
        if (context.projectFiles?.length !== files.length) {
            throw new Error("Incomplete project file selection");
        }
        for (const file of context.projectFiles) {
            args.push("--file", file);
        }
        return args;
    }
    return [...args, ...files];
}
// Batch only equal compiler plan contexts and module directories. The union of
// exact name filters and compiler-resolved file selectors uses the same CLI.
// Rules: rules/tooling/cli.md §§12.4-12.7; rules/tooling/testing.md §39.7.
function planTestRuns(tests) {
    const groups = new Map();
    const unavailable = [];
    for (const test of tests) {
        const action = test.actions.find(item => item.kind === "run");
        if (!action || !action.available || !action.command) {
            unavailable.push({ test, reason: action?.reason || "Run is unavailable" });
            continue;
        }
        const selection = action.selection;
        const key = JSON.stringify([selection.projectRoot, selection.logicalTarget, selection.variant, selection.profile, selection.targetOS, selection.targetArch, path.dirname(selection.files[0])]);
        let group = groups.get(key);
        if (!group) {
            group = { selection, runs: [], files: new Map(), tests: [] };
            groups.set(key, group);
        }
        if (!group.runs.includes(selection.run)) {
            group.runs.push(selection.run);
        }
        selection.files.forEach((file, index) => group.files.set(file, selection.projectFiles?.[index] ?? file));
        group.tests.push(test);
    }
    const runs = [...groups.values()].map(group => {
        const files = [...group.files.keys()].sort();
        const context = { ...group.selection, projectFiles: group.selection.projectRoot ? files.map(file => group.files.get(file)) : undefined };
        return { args: secTestArguments(group.selection.targetOS, group.selection.targetArch, (group.runs.length === 1 ? group.runs[0] : group.runs.map(run => `(?:${run})`).join("|")), files, context),
            tests: group.tests, cwd: context.projectRoot ?? path.dirname(files[0]), context };
    });
    return { runs, unavailable };
}
const statuses = new Set(["passed", "failed", "skipped", "compilation-failed", "execution-unavailable", "execution-failed", "not-run", "listed"]);
// decodeSecTestReport validates the sec test --json fields the editor maps.
// Rules: rules/tooling/testing.md §§29–31.
function decodeSecTestReport(value) {
    const decodeTest = (test) => {
        if (!record(test) || typeof test.module !== "string" || typeof test.name !== "string" || !Array.isArray(test.identity) || !test.identity.every(text) || typeof test.file !== "string" || typeof test.status !== "string" || !statuses.has(test.status)) {
            throw new Error("Invalid sec test result record");
        }
        const failures = Array.isArray(test.failures) ? test.failures.map(failure => {
            if (!record(failure) || typeof failure.kind !== "string") {
                throw new Error("Invalid sec test failure record");
            }
            return failure;
        }) : [];
        const logs = Array.isArray(test.logs) ? test.logs.filter((log) => typeof log === "string") : [];
        return { module: test.module, name: test.name, identity: [...test.identity], file: test.file, line: Number(test.line) || 0, column: Number(test.column) || 0,
            status: test.status, message: typeof test.message === "string" ? test.message : undefined, failures, logs,
            subtests: Array.isArray(test.subtests) ? test.subtests.map(decodeTest) : [] };
    };
    if (!record(value) || !Array.isArray(value.modules)) {
        throw new Error("Invalid sec test report");
    }
    return { modules: value.modules.map(module => {
            if (!record(module) || !Array.isArray(module.tests) || typeof module.compiled !== "boolean") {
                throw new Error("Invalid sec test module record");
            }
            let plan;
            if (module.plan !== undefined) {
                if (!record(module.plan) || !text(module.plan.target) || !text(module.plan.variant) || typeof module.plan.profile !== "string" || !text(module.plan.platform)) {
                    throw new Error("Invalid test plan result context");
                }
                plan = { target: module.plan.target, variant: module.plan.variant, profile: module.plan.profile, platform: module.plan.platform };
            }
            return { plan, module: String(module.module ?? ""), files: Array.isArray(module.files) ? module.files.filter(text) : [], compiled: module.compiled, diagnostics: Number(module.diagnostics) || 0, tests: module.tests.map(decodeTest) };
        }) };
}
// Validate the full result context before publishing any success from it.
// Rules: rules/tooling/cli.md §12.5; rules/tooling/testing.md §§31.5,39.7.
function validateTestReportContext(report, planned) {
    if (!planned.context.logicalTarget) {
        return;
    }
    const selection = planned.tests[0].actions.find(action => action.kind === "run").selection;
    for (const module of report.modules) {
        const plan = module.plan;
        if (!plan || plan.target !== planned.context.logicalTarget || plan.variant !== planned.context.variant || plan.profile !== (planned.context.profile ?? "") || plan.platform !== `${selection.targetOS}-${selection.targetArch}`) {
            throw new Error("sec test returned results from a different Target/Variant/Profile");
        }
    }
}
// resultKey identifies a test across the discovery URI and the sec test
// report path by its file, module and structured identity.
function resultKey(file, module, identity) {
    return JSON.stringify([path.resolve(file), module, identity]);
}
function discoveredResultKey(test) {
    return resultKey((0, url_1.fileURLToPath)(test.location.uri), test.module, test.identity);
}
// failureText renders one failure record like the sec test text report.
// Rules: rules/tooling/testing.md §§10.3,19,31.3.
function failureText(failure) {
    if (failure.unexpectedError) {
        return `unexpected error: ${failure.unexpectedError}`;
    }
    let text = failure.kind;
    if (failure.notEqual) {
        text = failure.expected !== undefined && failure.actual !== undefined ? `expected ${failure.expected}, actual ${failure.actual}` : "values are not equal";
        if (failure.type) {
            text += ` (type ${failure.type})`;
        }
    }
    return failure.message ? `${text}: ${failure.message}` : text;
}
//# sourceMappingURL=testingProtocol.js.map