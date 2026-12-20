# Stdlib fixes needed for `io.Println` on the native track (2026-12-19)

Owner code; Claude has not edited `sec/`. With exactly the patch below applied
to a scratch copy, this program builds with `sec build` and prints `Hej`:

```sec
module main

import "io"

fn main() int {
    io.Println("Hej")
    return 0
}
```

With the same patch, runtime concatenation also prints (2026-12-20):
`io.Println("Hej " + name + "!")`, `line += " tick"` in a loop and
`io.Println(a + " " + b)` build and run.

The compiler side needed two changes (done 2026-12-19): reading another
module's public module-level value as `linux.STDOUT`, and building an imported
module only for the functions the program reaches (so `io.ReadAll`'s dynamic
array growth no longer blocks `io.Println`).

## Errors in the current sources

| File | Diagnostic | Fix |
|---|---|---|
| `stdlib/io/write.linux.amd64.sec` 24, 30, 33 | `undefined variable STDOUT` | `STDOUT` is declared in module `linux` (`platform/linux/file.sec` 394): write `linux.STDOUT` |
| `stdlib/io/write.linux.amd64.sec` 24, 30 | (wrong output, no diagnostic) | `value.Len` counts runes; the syscall needs bytes: `value.SizeOf` (otherwise `"åäö"` is cut short) |
| `stdlib/io/transfer.sec` 81 | S1091: `Err(error)` cannot bind ConversionError, IndexError and CollectionError together | `Err(_) => { return Err(IOError.NativeFailure) }` |
| `platform/linux/file.sec` 74 | S1139: `uint(index)` needs `try` | for example `Ok(try uint(index) { Err(_) => 0u })`, or make `index` a `uint` |
| `stdlib/io/file.linux.amd64.sec` 455, 490, 603, 781 | S1139: `int(read)` / `int(written)` / `int(count)` need `try` | index with the `uint` directly: `buffer[read..]`, `data[written..]`, `entries[count]` |
| `stdlib/io/file.linux.amd64.sec` 376 | S3103: parameter `path` of `ReadFile` is never used | for example `discard path` until the body exists |

## Patch used for the check

Generated with `diff -u` on 2026-12-20; `git apply --check` accepts it on the
current tree (apply with `git apply` from the repository root). The earlier
hand-written version of this block had wrong hunk headers and did not apply.

```diff
--- a/sec/stdlib/io/write.linux.amd64.sec
+++ b/sec/stdlib/io/write.linux.amd64.sec
@@ -21,16 +21,16 @@
 
 fn WriteString(value: string) void {
     unsafe {
-        _sysWrite(STDOUT, value.Ptr, value.Len)
+        _sysWrite(linux.STDOUT, value.Ptr, value.SizeOf)
     }
 }
 
 fn Println(value: string) void {
     unsafe {
-        _sysWrite(STDOUT, value.Ptr, value.Len)
+        _sysWrite(linux.STDOUT, value.Ptr, value.SizeOf)
 
         let nl := "\n"
-        _sysWrite(STDOUT, nl.Ptr, 1)
+        _sysWrite(linux.STDOUT, nl.Ptr, 1)
     }
 }
 
--- a/sec/stdlib/io/transfer.sec
+++ b/sec/stdlib/io/transfer.sec
@@ -78,8 +78,7 @@
             // std-io.md § 8.5 leaves the IOError identity of allocation
             // failure open (MD-026); it is reported as NativeFailure.
             try result.Append(chunk[int(index)]) {
-                Err(error) => {
-                    discard error
+                Err(_) => {
                     return Err(IOError.NativeFailure)
                 }
             }
--- a/sec/platform/linux/file.sec
+++ b/sec/platform/linux/file.sec
@@ -71,7 +71,7 @@
         index += 1
     }
     destination[index] = 0
-    return Ok(uint(index))
+    return Ok(try uint(index) { Err(_) => 0u })
 }
 
 /*
--- a/sec/stdlib/io/file.linux.amd64.sec
+++ b/sec/stdlib/io/file.linux.amd64.sec
@@ -377,6 +377,7 @@
     // Full-file reads require owned dynamic byte storage and a reviewed
     // byte-array-to-string materialization path. The API is present now so
     // bootstrap code can type-check against the intended shape.
+    discard path
     return Err(IOErrorLegacy.Unsupported)
 }
 
@@ -452,7 +453,7 @@
 
         let mut read := 0u
         while read < buffer.Len {
-            match _readFd(self.fd, ref mut buffer[int(read)..]) {
+            match _readFd(self.fd, ref mut buffer[read..]) {
                 Err(error) => {
                     if error != IOErrorLegacy.Interrupted {
                         return Err(error)
@@ -487,7 +488,7 @@
 
         let mut written := 0u
         while written < data.Len {
-            match _writeFd(self.fd, ref data[int(written)..]) {
+            match _writeFd(self.fd, ref data[written..]) {
                 Err(error) => {
                     if error != IOErrorLegacy.Interrupted {
                         return Err(error)
@@ -600,7 +601,7 @@
 
         let mut read := 0u
         while read < buffer.Len {
-            match _readFd(self.fd, ref mut buffer[int(read)..]) {
+            match _readFd(self.fd, ref mut buffer[read..]) {
                 Err(error) => {
                     if error != IOErrorLegacy.Interrupted {
                         return Err(error)
@@ -778,7 +779,7 @@
                     discard entry
                     return Err(IOErrorLegacy.TooLarge)
                 }
-                entries[int(count)] = entry
+                entries[count] = entry
                 count += 1
             }
             None => return Ok(count)
```

## `fmt` is further away

`fmt.Println` is `fn Println[...Types](values: ...ref Types) Result[uint,
WriteFormatError]` and calls `ToString()` on every value. Natively that needs
physical references (P26) and runtime string materialization (P27 / P23-31).
Its sources also stop on owner-code errors: S1157 `string.Slice has been
removed` at 22 sites in `stdlib/str` (`escape`, `replace`, `split`,
`whitespace`), S1129 on `self._destination` in `stdlib/fmt/buffer.sec` 38 and
159, and `RawPtr[byte] is not indexable` in `stdlib/fmt/string_builder.sec` 28.
