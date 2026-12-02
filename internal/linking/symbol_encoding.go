package linking

import (
	"encoding/hex"
	"fmt"
	"strings"
)

// NativeSymbolSpelling is a Sec-native mangling layer, distinct from canonical
// binary identity and target object spelling. Its private constructor accepts
// only an issued BinarySymbolIdentity, never source aliases or encoded names.
// Rules: rules/compiler/linking.md — §§8-10.
type NativeSymbolSpelling struct {
	identity BinarySymbolIdentity
}

// MangleNativeSymbol selects the compiler's versioned internal native spelling.
// The rulebook leaves textual mangling implementation-defined. This mapping
// consumes only canonical identity, with no host, order or presentation inputs.
// Rules: rules/compiler/linking.md — §§9-10.
func MangleNativeSymbol(identity BinarySymbolIdentity) (NativeSymbolSpelling, error) {
	if !identity.Valid() {
		return NativeSymbolSpelling{}, fmt.Errorf("native mangling requires a resolved binary symbol identity")
	}
	return NativeSymbolSpelling{identity: identity}, nil
}

// Identity preserves the canonical identity behind the native spelling; target
// decoration cannot change this key or restart source declaration resolution.
// Rules: rules/compiler/linking.md — §§8-10.
func (symbol NativeSymbolSpelling) Identity() BinarySymbolIdentity {
	return symbol.identity
}

// String returns the versioned native spelling, not an object-format symbol.
// An unresolved zero value never becomes a materializable symbol name.
// Rules: rules/compiler/linking.md — §§9-10.
func (symbol NativeSymbolSpelling) String() string {
	if !symbol.identity.Valid() {
		return ""
	}
	return "sec_bsi1_" + hex.EncodeToString(symbol.identity.digest[:])
}

// SymbolDecoration contains already-resolved target model facts. An explicitly
// supplied empty decoration means this model needs none; it is not inferred
// from an unspecified target, executable name, host OS or source visibility.
// These prefix/suffix facts do not represent every possible future encoding.
// Rules: rules/compiler/linking.md — §§4,10,52-53.
type SymbolDecoration struct {
	Prefix string
	Suffix string
}

// ObjectSymbolEncoding freezes a selected environment/model's native decoration
// facts. Its constructor validates completeness, not target qualification or ABI
// compatibility. Those owners must supply verified facts before executable use.
// Rules: rules/compiler/linking.md — §§4,8-10,52-53.
type ObjectSymbolEncoding struct {
	environment string
	model       string
	decoration  SymbolDecoration
}

// NewObjectSymbolEncoding snapshots an explicit environment, model identity and
// resolved decoration without guessing object-format or ABI defaults. NUL is
// rejected because it cannot be part of a symbol's null-terminated spelling.
// Other encoding legality remains with the owning target/toolchain model.
// Rules: rules/compiler/linking.md — §§4,8-10,52-53.
func NewObjectSymbolEncoding(environment, model string, decoration SymbolDecoration) (ObjectSymbolEncoding, error) {
	if environment == "" || model == "" {
		return ObjectSymbolEncoding{}, fmt.Errorf("object symbol encoding requires a resolved environment and symbol model")
	}
	if strings.IndexByte(decoration.Prefix, 0) >= 0 || strings.IndexByte(decoration.Suffix, 0) >= 0 {
		return ObjectSymbolEncoding{}, fmt.Errorf("object symbol decoration contains NUL")
	}
	return ObjectSymbolEncoding{environment: environment, model: model, decoration: decoration}, nil
}

// EncodedLinkSymbol retains the native layer and selected target context beside
// the physical name. The decorated name is never a replacement identity key.
// Rules: rules/compiler/linking.md — §§8-10.
type EncodedLinkSymbol struct {
	Native      NativeSymbolSpelling
	Environment string
	Model       string
	Name        string
}

// EncodeNativeSymbol applies only the selected object model's resolved native
// decoration, preserving the original native spelling and canonical identity.
// Foreign names have a separate contract and are not accepted as native input.
// Rules: rules/compiler/linking.md — §§8-11.
func (encoding ObjectSymbolEncoding) EncodeNativeSymbol(native NativeSymbolSpelling) (EncodedLinkSymbol, error) {
	if encoding.environment == "" || encoding.model == "" || !native.Identity().Valid() {
		return EncodedLinkSymbol{}, fmt.Errorf("native object encoding requires resolved symbol and environment/model facts")
	}
	return EncodedLinkSymbol{
		Native: native, Environment: encoding.environment, Model: encoding.model,
		Name: encoding.decoration.Prefix + native.String() + encoding.decoration.Suffix,
	}, nil
}
