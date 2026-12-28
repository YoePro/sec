#ifndef SEC_DIALECT_SEC_INTERFACEOPS_TD
#define SEC_DIALECT_SEC_INTERFACEOPS_TD

// SEC-MLIR-P29 schema-24 borrowed interface views (sec_mlir_dialect_v24.md;
// rules/declarations/interfaces.md § 7.2). A view is a !sec.ref or
// !sec.ref_mut of !sec.interface. A call through it is a sec.call.direct of
// the slot's declaration, so its arguments, borrows and ABI follow the
// ordinary rules; lowering reaches the implementation through the table.

// § 3: the dispatch shape of one complete interface instance.
def Sec_InterfaceDefinitionOp : Sec_Op<"interface.definition"> {
  let summary = "Ordered slots and direct parents of one interface";
  let arguments = (ins TypeAttr:$interface, ArrayAttr:$slots, ArrayAttr:$slot_names, ArrayAttr:$parents);
  let hasVerifier = 1;
}

// § 4: the immutable dispatch table of one conformance.
def Sec_InterfaceTableOp : Sec_Op<"interface.table", [Symbol]> {
  let summary = "Implementing function of every slot for one concrete type";
  let arguments = (ins SymbolNameAttr:$sym_name, TypeAttr:$concrete, TypeAttr:$interface, ArrayAttr:$slots, ArrayAttr:$parents);
  let hasVerifier = 1;
}

// § 5: a proven reference to a concrete object with its table.
def Sec_InterfaceViewOp : Sec_Op<"interface.view"> {
  let summary = "Borrow a concrete object as one of its interfaces";
  let arguments = !con(Sec_ReferenceMetadata, (ins FlatSymbolRefAttr:$table, AnyType:$source));
  let results = (outs AnyType:$reference);
  let hasVerifier = 1;
}

// § 6: the same object through the table of an inherited interface.
def Sec_InterfaceUpcastOp : Sec_Op<"interface.upcast"> {
  let summary = "Reborrow a view as an inherited interface";
  let arguments = !con(Sec_ReferenceMetadata, (ins DenseI32ArrayAttr:$path, AnyType:$source));
  let results = (outs AnyType:$reference);
  let hasVerifier = 1;
}

// Lowering v25 § 4: a table without semantic types, one code address per slot
// and then the address of each parent's table.
def Sec_LoweredInterfaceTableOp : Sec_Op<"lowered.interface_table", [Symbol]> {
  let summary = "Constant function and table addresses of one conformance";
  let arguments = (ins SymbolNameAttr:$sym_name, ArrayAttr:$entries);
}

#endif
