add_mlir_conversion_library(SecMLIRSecToLLVM
  SecToLLVM.cpp
  IntegerEnums.cpp
  Floats.cpp
  Decimals.cpp
  DecimalStatics.cpp
  FloatRemainder.cpp
  TaggedValues.cpp
  Strings.cpp
  UnitDimensions.cpp
  StructProjections.cpp
  NamedContracts.cpp
  ProvenBranches.cpp
  Cleanups.cpp
  TestHarness.cpp

  ADDITIONAL_HEADER_DIRS
  ${SEC_MLIR_SOURCE_DIR}/include/sec/Conversion/SecToLLVM

  DEPENDS
  SecMLIRSecToLLVMPassIncGen

  LINK_LIBS PUBLIC
  MLIRArithDialect
  MLIRArithToLLVM
  MLIRControlFlowToLLVM
  MLIRControlFlowDialect
  MLIRFuncDialect
  MLIRFuncToLLVM
  MLIRFuncTransforms
  MLIRIR
  MLIRLLVMDialect
  MLIRDataLayoutInterfaces
  MLIRMemRefToLLVM
  MLIRParser
  MLIRPass
  MLIRReconcileUnrealizedCasts
  MLIRTargetLLVMIRExport
  MLIRTransforms
  SecMLIRAnalysis
  SecMLIRDialect
  SecMLIRSecIntegerToArith
  SecMLIRSecToCore
)
