# Native `io.Println` — compiler TODO

Goal: a Sec program on linux-amd64 can call the stdlib's `io.Println`
(sec/stdlib/io/write.linux.amd64.sec) through the single native track
(Sema → Semantic IR → Sec MLIR → LLVM), without FFI. Only compiler work is
listed. The stdlib, the platform sources and the time/clock work belong to the
owner.

## Baseline (probed 2026-12-18 on linux-amd64)

Already native:
- module imports (a project module with enum, module-level `let` and
  functions);
- module-level `let STDOUT := 1i`, enum → `uint`, `bit[64](int)` and
  `uint(bit[64])`;
- `unsafe fn` calls inside `unsafe { }`;
- implicit discard of a call result;
- string literals and `string.Len`.

Stops today:
- `asm { }` → "semantic IR feature not implemented: *ast.AsmStatement";
- `uint(ptr)` with `ptr: RawPtr[byte]` → "unresolved function call";
- RawPtr values (`ptr == ptr`) → "unresolved or unsupported operator";
- `string.Ptr` has a Sema member (CKM-PTR-VALUE, `RawPtr[byte]`) but no
  lowering.

Stdlib errors seen when importing `io` (owner's, not compiler work):
- `io/transfer.sec:81:21` S1091 (try failures IndexError and CollectionError);
- `io/write.linux.amd64.sec:24/30/33` undefined variable `STDOUT`.

## Tasks

- [x] N1 — RawPtr values on the native track: Semantic IR keeps
  `TypeRawPointer`. Sec MLIR gets the type `!sec.raw_ptr<T>` (schema 20),
  printed by the emitter and lowered to `!llvm.ptr`, as parameter, argument,
  result and local. No ownership, non-null, bounds or lifetime facts
  (raw_pointers.md §§ 2, 32-33).
- [x] N2 — `string.Ptr` (CKM-PTR-VALUE on string, unsafe): one Semantic IR
  operation and `sec.string.data_ptr`, lowered to the descriptor's `data`
  field (layout.md § 20(6)). Never read when `byte_len` is 0.
- [x] N3 — `uint(ptr)` (raw_pointers.md § 9(2), (4), (7), (9)): a Semantic IR
  conversion and `sec.raw_ptr.to_uint`, lowered to `llvm.ptrtoint` at the
  target pointer width (uint = target pointer width).
- [x] N4 — Inline asm in Semantic IR: one resolved operation that carries
  template, fixed-register inputs, typed outputs, explicit clobbers (memory
  included), unsafe provenance and observable execution
  (inline_assembly.md; governance platform.inline-assembly-v1).
- [x] N5 — Sec MLIR `sec.asm` (schema 20) with a verifier: registers known
  for the target architecture, operand types fixed-width integer or RawPtr,
  no hidden default clobbers.
- [x] N6 — Lower `sec.asm` to `llvm.inline_asm` (side effects; constraints
  `={rax},{rax},{rdi},…,~{rcx},~{r11},~{memory}`); the native support gate
  admits it on linux-amd64.
- [x] N7 — Native schema and package selection: a module that uses raw
  pointers or asm is emitted at schema 20, as unit dimensions select 13.
  The Semantic IR package gate of the native track admits these operations.
- [x] N8 — End to end: a testdata copy of the `io.Println` shape (own
  modules: overloaded `RawSyscall` with `asm`, `SysCall` enum, `STDOUT`,
  `_sysWrite`, `Println`) builds natively and prints `Hej\n`. The test
  compares stdout.

## Result (2026-12-18)

N1–N8 are done: `testdata/build/native/println` prints through syscall asm on
the native track (TestPrintlnShapeRunsNatively compares stdout), and
`testdata/build/native/asm_rawptr.sec` passes a RawPtr directly as an asm
operand. Since then a `let mut` RawPtr and RawPtr `==`/`!=` also run
(`raw_pointer_equality.sec`).

For the owner's stdlib/platform sources (not compiler work):
- Done 2026-12-18 with the owner's permission: the three raw_syscall.sec
  files now keep fixed-width asm cores (`rawSyscallN`, uint64/int64, on
  armv7 uint32/int32) behind the unchanged public `RawSyscall` uint/int
  signatures; the real amd64 module runs natively
  (TestPlatformRawSyscallRunsNatively).
- `io.Println`/`WriteString` pass `value.Len` (scalar count) as the byte
  count, which cuts non-ASCII text short; `value.SizeOf` is the UTF-8 byte
  count (MD-058).
- The earlier errors remain: `STDOUT` undefined in io/write.linux.amd64.sec,
  S1091 in io/transfer.sec:81.
- Sema enforces § 25 since 2026-12-18 (owner decision): S1207 on int/uint
  asm operands and, on amd64, on a width that does not match the register.
  The three raw_syscall.sec files are migrated and analyse cleanly.

## Later (string building for benchmark output; needs decisions)

- [ ] N9 — integer/float → string natively (needs a hosted allocation
  context, P27).
- [ ] N10 — concat/interpolation (P23-31, moved to P27).
