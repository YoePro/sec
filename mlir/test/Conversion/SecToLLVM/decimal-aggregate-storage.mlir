// RUN: sec-mlir-opt %s --sec-lower-decimals | FileCheck %s
// Rules: rules/memory/layout.md §§ 18-19; BUG-000082: storage of an aggregate
// that carries a (named) decimal field keeps its storage identity and takes
// the converted {i64, i32} field type at declare, init, store and load, so
// the return needs no live materialization cast.

// CHECK-LABEL: func.func @keep(
// CHECK: sec.storage.declare
// CHECK-SAME: !sec.storage<!sec.struct<{{.*}}type = !llvm.struct<(i64, i32)>
// CHECK: "sec.storage.init"
// CHECK: "sec.storage.store"
// CHECK: %[[L:.*]] = "sec.storage.load"
// CHECK-NOT: unrealized_conversion_cast
// CHECK-NOT: !sec.named
// CHECK: return %[[L]]
module attributes {sec.target_profile = "hosted", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @keep(%d: !sec.named<"main::Money", !sec.decimal>) -> !sec.struct<identity = "main::Invoice", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "value", type = !sec.named<"main::Money", !sec.decimal>, tags = []>]> {
    %v = "sec.struct.construct"(%d) <{field_actions = ["construct-direct"], field_origins = ["explicit"]}> : (!sec.named<"main::Money", !sec.decimal>) -> !sec.struct<identity = "main::Invoice", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "value", type = !sec.named<"main::Money", !sec.decimal>, tags = []>]>
    %s = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "invoice", sec.storage_class = "local-automatic", sec.storage_id = 1 : i32} : () -> !sec.storage<!sec.struct<identity = "main::Invoice", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "value", type = !sec.named<"main::Money", !sec.decimal>, tags = []>]>>
    "sec.storage.init"(%s, %v) : (!sec.storage<!sec.struct<identity = "main::Invoice", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "value", type = !sec.named<"main::Money", !sec.decimal>, tags = []>]>>, !sec.struct<identity = "main::Invoice", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "value", type = !sec.named<"main::Money", !sec.decimal>, tags = []>]>) -> ()
    "sec.storage.store"(%s, %v) : (!sec.storage<!sec.struct<identity = "main::Invoice", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "value", type = !sec.named<"main::Money", !sec.decimal>, tags = []>]>>, !sec.struct<identity = "main::Invoice", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "value", type = !sec.named<"main::Money", !sec.decimal>, tags = []>]>) -> ()
    %l = "sec.storage.load"(%s) : (!sec.storage<!sec.struct<identity = "main::Invoice", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "value", type = !sec.named<"main::Money", !sec.decimal>, tags = []>]>>) -> !sec.struct<identity = "main::Invoice", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "value", type = !sec.named<"main::Money", !sec.decimal>, tags = []>]>
    return %l : !sec.struct<identity = "main::Invoice", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "value", type = !sec.named<"main::Money", !sec.decimal>, tags = []>]>
  }
}
