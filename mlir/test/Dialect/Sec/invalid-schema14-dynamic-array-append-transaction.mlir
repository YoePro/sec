// RUN: not sec-mlir-opt %s --sec-verify-ownership -o /dev/null 2>&1 | FileCheck %s

// MD-135: on the Ok continuation of a transactional Append the moved source
// stays unavailable; using it there is rejected even across the Result join.

// CHECK: uses a value that is moved, destroyed or uninitialized on some path
// Sec compiler MLIR boundary: Sec dialect MLIR
// Selected target: linux-amd64
module attributes {sec.dialect_version = 14 : i32, sec.destruction_plans = [{id = "destroy::int:int", type = !sec.int, kind = "trivial"}, {id = "destroy:array:dynamic::int:int", type = !sec.dynamic_array<!sec.int>, kind = "dynamic-array", element = "destroy::int:int", backing = ["end-domain", "reclaim-per-allocation-plan"]}, {id = "destroy:array:dynamic:array:dynamic::int:int", type = !sec.dynamic_array<!sec.dynamic_array<!sec.int>>, kind = "dynamic-array", element = "destroy:array:dynamic::int:int", backing = ["destroy-elements-reverse", "end-domain", "reclaim-per-allocation-plan"]}], sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.source_files = ["h.sec"]} {
  func.func @sec_fn_0() -> (!sec.uint {sec.scalar_kind = "uint"}) attributes {sec.function_id = "main::Handler()", sec.source_name = "Handler", sec.extern = false, sec.unsafe = false} {
    %v0 = "sec.dynamic_array.empty"() : () -> !sec.dynamic_array<!sec.dynamic_array<!sec.int>> loc("h.sec":4:5)
    %s1 = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "outer", sec.storage_class = "local-automatic", sec.storage_id = 1 : i32, sec.address_taken = true} : () -> !sec.storage<!sec.dynamic_array<!sec.dynamic_array<!sec.int>>> loc("h.sec":4:5)
    %v1 = "sec.place.storage"(%s1) <{place_root_id = 336 : i32, storage_identity = 328 : i32, address_space = "ordinary"}> : (!sec.storage<!sec.dynamic_array<!sec.dynamic_array<!sec.int>>>) -> !sec.place<!sec.dynamic_array<!sec.dynamic_array<!sec.int>>, "rw"> loc("h.sec":4:5)
    "sec.own.initialize_place"(%v1, %v0) : (!sec.place<!sec.dynamic_array<!sec.dynamic_array<!sec.int>>, "rw">, !sec.dynamic_array<!sec.dynamic_array<!sec.int>>) -> () loc("h.sec":4:5)
    "sec.cleanup.track_owned"(%v1) <{cleanup_action_id = 2 : i32, cleanup_scope_id = 320 : i32, cleanup_registration_ordinal = 1 : i32, destruction_plan = "destroy:array:dynamic:array:dynamic::int:int"}> : (!sec.place<!sec.dynamic_array<!sec.dynamic_array<!sec.int>>, "rw">) -> () loc("h.sec":4:5)
    %v2 = "sec.dynamic_array.empty"() : () -> !sec.dynamic_array<!sec.int> loc("h.sec":5:5)
    %s2 = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "inner", sec.storage_class = "local-automatic", sec.storage_id = 2 : i32, sec.address_taken = true} : () -> !sec.storage<!sec.dynamic_array<!sec.int>> loc("h.sec":5:5)
    %v3 = "sec.place.storage"(%s2) <{place_root_id = 337 : i32, storage_identity = 329 : i32, address_space = "ordinary"}> : (!sec.storage<!sec.dynamic_array<!sec.int>>) -> !sec.place<!sec.dynamic_array<!sec.int>, "rw"> loc("h.sec":5:5)
    "sec.own.initialize_place"(%v3, %v2) : (!sec.place<!sec.dynamic_array<!sec.int>, "rw">, !sec.dynamic_array<!sec.int>) -> () loc("h.sec":5:5)
    "sec.cleanup.track_owned"(%v3) <{cleanup_action_id = 3 : i32, cleanup_scope_id = 320 : i32, cleanup_registration_ordinal = 2 : i32, destruction_plan = "destroy:array:dynamic::int:int"}> : (!sec.place<!sec.dynamic_array<!sec.int>, "rw">) -> () loc("h.sec":5:5)
    %v4 = "sec.place.storage"(%s1) <{place_root_id = 336 : i32, storage_identity = 328 : i32, address_space = "ordinary"}> : (!sec.storage<!sec.dynamic_array<!sec.dynamic_array<!sec.int>>>) -> !sec.place<!sec.dynamic_array<!sec.dynamic_array<!sec.int>>, "rw"> loc("h.sec":6:9)
    %v5 = "sec.place.storage"(%s2) <{place_root_id = 337 : i32, storage_identity = 329 : i32, address_space = "ordinary"}> : (!sec.storage<!sec.dynamic_array<!sec.int>>) -> !sec.place<!sec.dynamic_array<!sec.int>, "rw"> loc("h.sec":6:24)
    %v9 = "sec.dynamic_array.has_backing"(%v4) : (!sec.place<!sec.dynamic_array<!sec.dynamic_array<!sec.int>>, "rw">) -> i1 loc("h.sec":6:15)
    cf.cond_br %v9, ^bb4, ^bb3  loc("h.sec":6:15)
  ^bb1(%v7: !sec.enum<identity = "core::AllocationError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "OutOfMemory", value = "0">, #sec.enum_case<ordinal = 1, name = "Unsupported", value = "1">, #sec.enum_case<ordinal = 2, name = "InvalidSize", value = "2">, #sec.enum_case<ordinal = 3, name = "InvalidAlignment", value = "3">]>):
    %v16 = "sec.enum.constant"() <{caseOrdinal = 0 : i32}> : () -> !sec.enum<identity = "core::CollectionError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "AllocationFailed", value = "0">, #sec.enum_case<ordinal = 1, name = "CapacityExceeded", value = "1">, #sec.enum_case<ordinal = 2, name = "SizeOverflow", value = "2">]> loc("h.sec":6:15)
    %v17 = "sec.result.err"(%v16) : (!sec.enum<identity = "core::CollectionError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "AllocationFailed", value = "0">, #sec.enum_case<ordinal = 1, name = "CapacityExceeded", value = "1">, #sec.enum_case<ordinal = 2, name = "SizeOverflow", value = "2">]>) -> !sec.result<none, !sec.enum<identity = "core::CollectionError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "AllocationFailed", value = "0">, #sec.enum_case<ordinal = 1, name = "CapacityExceeded", value = "1">, #sec.enum_case<ordinal = 2, name = "SizeOverflow", value = "2">]>> loc("h.sec":6:15)
    cf.br ^bb2(%v17 : !sec.result<none, !sec.enum<identity = "core::CollectionError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "AllocationFailed", value = "0">, #sec.enum_case<ordinal = 1, name = "CapacityExceeded", value = "1">, #sec.enum_case<ordinal = 2, name = "SizeOverflow", value = "2">]>>)  loc("h.sec":6:15)
  ^bb2(%v8: !sec.result<none, !sec.enum<identity = "core::CollectionError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "AllocationFailed", value = "0">, #sec.enum_case<ordinal = 1, name = "CapacityExceeded", value = "1">, #sec.enum_case<ordinal = 2, name = "SizeOverflow", value = "2">]>>):
    %v18 = "sec.result.is_err"(%v8) : (!sec.result<none, !sec.enum<identity = "core::CollectionError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "AllocationFailed", value = "0">, #sec.enum_case<ordinal = 1, name = "CapacityExceeded", value = "1">, #sec.enum_case<ordinal = 2, name = "SizeOverflow", value = "2">]>>) -> i1 loc("h.sec":6:5)
    cf.cond_br %v18, ^bb9, ^bb10  loc("h.sec":6:5)
  ^bb3:
    %v10, %v11 = "sec.dynamic_array.grow_backing"(%v4) <{count = "1", domain = 1 : i32, transition = "establish-domain", allocation = 1 : i32, allocation_context = 1 : i32, origin = "Arena", relation = "Owned", authority = "Arena", stability = "Movable", space = "ordinary"}> : (!sec.place<!sec.dynamic_array<!sec.dynamic_array<!sec.int>>, "rw">) -> (i1, !sec.enum<identity = "core::AllocationError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "OutOfMemory", value = "0">, #sec.enum_case<ordinal = 1, name = "Unsupported", value = "1">, #sec.enum_case<ordinal = 2, name = "InvalidSize", value = "2">, #sec.enum_case<ordinal = 3, name = "InvalidAlignment", value = "3">]>) loc("h.sec":6:15)
    cf.cond_br %v10, ^bb1(%v11 : !sec.enum<identity = "core::AllocationError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "OutOfMemory", value = "0">, #sec.enum_case<ordinal = 1, name = "Unsupported", value = "1">, #sec.enum_case<ordinal = 2, name = "InvalidSize", value = "2">, #sec.enum_case<ordinal = 3, name = "InvalidAlignment", value = "3">]>), ^bb6  loc("h.sec":6:15)
  ^bb4:
    %v12 = "sec.dynamic_array.has_capacity"(%v4) <{count = "1"}> : (!sec.place<!sec.dynamic_array<!sec.dynamic_array<!sec.int>>, "rw">) -> i1 loc("h.sec":6:15)
    cf.cond_br %v12, ^bb5, ^bb7  loc("h.sec":6:15)
  ^bb5:
    %v6 = "sec.own.move_from_place"(%v5) : (!sec.place<!sec.dynamic_array<!sec.int>, "rw">) -> !sec.dynamic_array<!sec.int> loc("h.sec":6:24)
    "sec.cleanup.cancel"() <{cleanup_action_id = 3 : i32, reason = "transferred"}> : () -> () loc("h.sec":6:24)
    "sec.dynamic_array.append_prepared"(%v4, %v6) : (!sec.place<!sec.dynamic_array<!sec.dynamic_array<!sec.int>>, "rw">, !sec.dynamic_array<!sec.int>) -> () loc("h.sec":6:15)
    %v15 = "sec.result.ok"() : () -> !sec.result<none, !sec.enum<identity = "core::CollectionError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "AllocationFailed", value = "0">, #sec.enum_case<ordinal = 1, name = "CapacityExceeded", value = "1">, #sec.enum_case<ordinal = 2, name = "SizeOverflow", value = "2">]>> loc("h.sec":6:15)
    cf.br ^bb2(%v15 : !sec.result<none, !sec.enum<identity = "core::CollectionError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "AllocationFailed", value = "0">, #sec.enum_case<ordinal = 1, name = "CapacityExceeded", value = "1">, #sec.enum_case<ordinal = 2, name = "SizeOverflow", value = "2">]>>)  loc("h.sec":6:15)
  ^bb6:
    "sec.storage.establish_domain"(%v4) <{domain = 1 : i32, transition = "establish-domain", allocation = 1 : i32, allocation_context = 1 : i32, origin = "Arena", relation = "Owned", authority = "Arena", stability = "Movable", space = "ordinary"}> : (!sec.place<!sec.dynamic_array<!sec.dynamic_array<!sec.int>>, "rw">) -> () loc("h.sec":6:15)
    cf.br ^bb5  loc("h.sec":6:15)
  ^bb7:
    %v13, %v14 = "sec.dynamic_array.grow_backing"(%v4) <{count = "1", domain = 1 : i32, transition = "advance-epoch", allocation = 1 : i32, allocation_context = 1 : i32, origin = "Arena", relation = "Owned", authority = "Arena", stability = "Movable", space = "ordinary"}> : (!sec.place<!sec.dynamic_array<!sec.dynamic_array<!sec.int>>, "rw">) -> (i1, !sec.enum<identity = "core::AllocationError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "OutOfMemory", value = "0">, #sec.enum_case<ordinal = 1, name = "Unsupported", value = "1">, #sec.enum_case<ordinal = 2, name = "InvalidSize", value = "2">, #sec.enum_case<ordinal = 3, name = "InvalidAlignment", value = "3">]>) loc("h.sec":6:15)
    cf.cond_br %v13, ^bb1(%v14 : !sec.enum<identity = "core::AllocationError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "OutOfMemory", value = "0">, #sec.enum_case<ordinal = 1, name = "Unsupported", value = "1">, #sec.enum_case<ordinal = 2, name = "InvalidSize", value = "2">, #sec.enum_case<ordinal = 3, name = "InvalidAlignment", value = "3">]>), ^bb8  loc("h.sec":6:15)
  ^bb8:
    "sec.storage.advance_epoch"(%v4) <{domain = 1 : i32, transition = "advance-epoch", allocation = 1 : i32, allocation_context = 1 : i32, origin = "Arena", relation = "Owned", authority = "Arena", stability = "Movable", space = "ordinary"}> : (!sec.place<!sec.dynamic_array<!sec.dynamic_array<!sec.int>>, "rw">) -> () loc("h.sec":6:15)
    cf.br ^bb5  loc("h.sec":6:15)
  ^bb9:
    %v19 = "sec.result.unwrap_err"(%v8) : (!sec.result<none, !sec.enum<identity = "core::CollectionError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "AllocationFailed", value = "0">, #sec.enum_case<ordinal = 1, name = "CapacityExceeded", value = "1">, #sec.enum_case<ordinal = 2, name = "SizeOverflow", value = "2">]>>) -> !sec.enum<identity = "core::CollectionError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "AllocationFailed", value = "0">, #sec.enum_case<ordinal = 1, name = "CapacityExceeded", value = "1">, #sec.enum_case<ordinal = 2, name = "SizeOverflow", value = "2">]> loc("h.sec":6:5)
        %v20 = "sec.place.storage"(%s2) <{place_root_id = 337 : i32, storage_identity = 329 : i32, address_space = "ordinary"}> : (!sec.storage<!sec.dynamic_array<!sec.int>>) -> !sec.place<!sec.dynamic_array<!sec.int>, "rw"> loc("h.sec":9:20)
    %v21 = "sec.dynamic_array.len"(%v20) : (!sec.place<!sec.dynamic_array<!sec.int>, "rw">) -> !sec.uint loc("h.sec":9:26)
    "sec.cleanup.run_function"() <{exit_kind = "return"}> : () -> () loc("h.sec":9:13)
    return %v21 : !sec.uint loc("h.sec":9:13)
  ^bb10:
    cf.br ^bb11 {sec.try_handler_kind = "ok", sec.try_handler_index = -1 : i32}  loc("h.sec":6:5)
  ^bb11:
    %vbad = "sec.place.storage"(%s2) <{place_root_id = 337 : i32, storage_identity = 329 : i32, address_space = "ordinary"}> : (!sec.storage<!sec.dynamic_array<!sec.int>>) -> !sec.place<!sec.dynamic_array<!sec.int>, "rw"> loc("h.sec":9:20)
    %vbadlen = "sec.dynamic_array.len"(%vbad) : (!sec.place<!sec.dynamic_array<!sec.int>, "rw">) -> !sec.uint loc("h.sec":9:26)
    %v22 = "sec.place.storage"(%s1) <{place_root_id = 336 : i32, storage_identity = 328 : i32, address_space = "ordinary"}> : (!sec.storage<!sec.dynamic_array<!sec.dynamic_array<!sec.int>>>) -> !sec.place<!sec.dynamic_array<!sec.dynamic_array<!sec.int>>, "rw"> loc("h.sec":12:12)
    %v23 = "sec.dynamic_array.len"(%v22) : (!sec.place<!sec.dynamic_array<!sec.dynamic_array<!sec.int>>, "rw">) -> !sec.uint loc("h.sec":12:18)
    "sec.cleanup.run_function"() <{exit_kind = "return"}> : () -> () loc("h.sec":12:5)
    return %v23 : !sec.uint loc("h.sec":12:5)
  } loc("h.sec":3:1)
  func.func @sec_fn_1() -> (!sec.int {sec.scalar_kind = "int"}) attributes {sec.function_id = "main::main()", sec.source_name = "main", sec.extern = false, sec.unsafe = false} {
    %v0 = "sec.const.int"() <{value = "0"}> : () -> !sec.int loc("h.sec":16:12)
    return %v0 : !sec.int loc("h.sec":16:5)
  } loc("h.sec":15:1)
}
