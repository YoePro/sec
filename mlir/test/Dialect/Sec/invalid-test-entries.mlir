// RUN: sec-mlir-opt %s -split-input-file -verify-diagnostics -o /dev/null
// Rules: rules/tooling/testing.md §§ 10.3, 33.2, 36.1.
module {
  func.func @plain() {
    // expected-error@+1 {{must be inside a function with sec.test_entry}}
    "sec.test.event"() <{assertion = 1 : i32, kind = "fail"}> : () -> ()
    return
  }
}

// -----

module {
  func.func @t() -> ui8 attributes {sec.test_entry = {id = 1 : i32, module = "m", name = "t"}} {
    // expected-error@+1 {{has unknown test event kind "explode"}}
    "sec.test.event"() <{assertion = 1 : i32, kind = "explode"}> : () -> ()
    %o = "sec.const.int"() <{value = "0"}> : () -> ui8
    return %o : ui8
  }
}

// -----

module {
  func.func @t() -> ui8 attributes {sec.test_entry = {id = 1 : i32, module = "m", name = "t"}} {
    // expected-error@+1 {{requires a compact AssertionId >= 1}}
    "sec.test.event"() <{assertion = 0 : i32, kind = "fail"}> : () -> ()
    %o = "sec.const.int"() <{value = "0"}> : () -> ui8
    return %o : ui8
  }
}

// -----

module {
  func.func @t(%e: si64) -> ui8 attributes {sec.test_entry = {id = 1 : i32, module = "m", name = "t"}} {
    // expected-error@+1 {{kind "fail" takes 0 operand(s)}}
    "sec.test.event"(%e) <{assertion = 1 : i32, kind = "fail"}> : (si64) -> ()
    %o = "sec.const.int"() <{value = "0"}> : () -> ui8
    return %o : ui8
  }
}

// -----

module {
  // expected-error@+1 {{a sec.test_entry function returns its 8-bit outcome}}
  func.func @t() -> si64 attributes {sec.test_entry = {id = 1 : i32, module = "m", name = "t"}} {
    %o = "sec.const.int"() <{value = "0"}> : () -> si64
    return %o : si64
  }
}

// -----

// testing.md §§ 22.4, 36: subtest events carry the compact site and the
// child's outcome; subtest bodies are internal functions of their test.
module {
  func.func @t() -> ui8 attributes {sec.test_entry = {id = 1 : i32, module = "m", name = "t"}} {
    // expected-error@+1 {{requires a compact subtest site >= 1}}
    "sec.test.event"() <{assertion = 0 : i32, kind = "subtest-started"}> : () -> ()
    %o = "sec.const.int"() <{value = "0"}> : () -> ui8
    return %o : ui8
  }
}

// -----

module {
  func.func @t() -> ui8 attributes {sec.test_entry = {id = 1 : i32, module = "m", name = "t"}} {
    %o = "sec.const.int"() <{value = "0"}> : () -> ui8
    // expected-error@+1 {{kind "subtest-finished" takes 1 operand(s)}}
    "sec.test.event"() <{assertion = 1 : i32, kind = "subtest-finished"}> : () -> ()
    return %o : ui8
  }
}

// -----

module {
  func.func @t() -> ui8 attributes {sec.test_entry = {id = 1 : i32, module = "m", name = "t"}} {
    %o = "sec.const.int"() <{value = "0"}> : () -> ui8
    %w = "sec.const.int"() <{value = "0"}> : () -> si64
    // expected-error@+1 {{subtest-finished carries the child's 8-bit outcome}}
    "sec.test.event"(%w) <{assertion = 1 : i32, kind = "subtest-finished"}> : (si64) -> ()
    return %o : ui8
  }
}

// -----

module {
  // expected-error@+1 {{sec.subtest is a dictionary {site, test} on func.func}}
  func.func @s() -> ui8 attributes {sec.subtest = {site = -1 : i32, test = 1 : i32}} {
    %o = "sec.const.int"() <{value = "0"}> : () -> ui8
    return %o : ui8
  }
}

// -----

module {
  // expected-error@+1 {{a sec.subtest function returns its 8-bit outcome}}
  func.func @s() attributes {sec.subtest = {site = 1 : i32, test = 1 : i32}} {
    return
  }
}

// -----

module {
  // expected-error@+1 {{a sec.subtest function is not a test entry}}
  func.func @s() -> ui8 attributes {sec.test_entry = {id = 1 : i32, module = "m", name = "t"}, sec.subtest = {site = 1 : i32, test = 1 : i32}} {
    %o = "sec.const.int"() <{value = "0"}> : () -> ui8
    return %o : ui8
  }
}

// -----

module {
  func.func @t(%a: si64, %b: ui8) -> ui8 attributes {sec.test_entry = {id = 1 : i32, module = "m", name = "t"}} {
    // expected-error@+1 {{equality values must be two scalars or strings of one type}}
    "sec.test.event"(%a, %b) <{assertion = 1 : i32, kind = "expect-failed"}> : (si64, ui8) -> ()
    %o = "sec.const.int"() <{value = "0"}> : () -> ui8
    return %o : ui8
  }
}

// -----

module {
  func.func @t(%a: !sec.decimal, %b: !sec.decimal) -> ui8 attributes {sec.test_entry = {id = 1 : i32, module = "m", name = "t"}} {
    // expected-error@+1 {{equality values must be two scalars or strings of one type}}
    "sec.test.event"(%a, %b) <{assertion = 1 : i32, kind = "require-failed"}> : (!sec.decimal, !sec.decimal) -> ()
    %o = "sec.const.int"() <{value = "0"}> : () -> ui8
    return %o : ui8
  }
}

// -----

module {
  func.func @t(%a: si64, %b: si64) -> ui8 attributes {sec.test_entry = {id = 1 : i32, module = "m", name = "t"}} {
    // expected-error@+1 {{kind "log" takes 0 operand(s)}}
    "sec.test.event"(%a, %b) <{assertion = 1 : i32, kind = "log"}> : (si64, si64) -> ()
    %o = "sec.const.int"() <{value = "0"}> : () -> ui8
    return %o : ui8
  }
}

// -----

module {
  func.func @t(%id: ui32, %s: !sec.string) -> ui8 attributes {sec.test_entry = {id = 1 : i32, module = "m", name = "t"}} {
    // expected-error@+1 {{an unexpected-error payload follows an integer identity and is a scalar}}
    "sec.test.event"(%id, %s) <{assertion = 1 : i32, kind = "unexpected-error"}> : (ui32, !sec.string) -> ()
    %o = "sec.const.int"() <{value = "0"}> : () -> ui8
    return %o : ui8
  }
}
