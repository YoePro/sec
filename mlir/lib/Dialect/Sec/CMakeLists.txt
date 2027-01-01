add_mlir_dialect_library(SecMLIRDialect
  SecAttributes.cpp
  SecDialect.cpp
  SecTypes.cpp
  SecOps.cpp
  StaticDecimalInitializers.cpp
  StaticPlaceIdentities.cpp
  ReferenceBoundaries.cpp
  SliceOps.cpp
  OwnershipOps.cpp
  DynamicArrayOps.cpp
  ArenaOps.cpp
  AsmRegisters.cpp
  StructOps.cpp
  ContractOps.cpp
  LayoutTable.cpp
  LayoutOps.cpp
  CallABITable.cpp
  CallABIOps.cpp
  ConversionProof.cpp
  RegisterContracts.cpp
  RegisterWriteEvidence.cpp
  RegisterConversions.cpp
  HardwareBindings.cpp
  RawPointerOps.cpp
  AtomicOps.cpp
  InterfaceOps.cpp
  CallableOps.cpp

  ADDITIONAL_HEADER_DIRS
  ${PROJECT_SOURCE_DIR}/include/sec/Dialect/Sec

  DEPENDS
  SecDialectIncGen
  SecTypesIncGen
  SecAttributesIncGen
  SecOpsIncGen

  LINK_LIBS PUBLIC
  MLIRArithDialect
  MLIRControlFlowDialect
  MLIRIR
  MLIRLLVMDialect
  MLIRFuncDialect
  MLIRDataLayoutInterfaces
)
