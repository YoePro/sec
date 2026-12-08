package server

import (
	"math/big"
	"reflect"

	"sec/internal/ast"
	"sec/internal/lexer"
)

type syntaxPointer struct {
	typeID  reflect.Type
	address uintptr
}

type syntaxCopier struct {
	pointers map[syntaxPointer]reflect.Value
	failed   bool
}

var sourceTokenType = reflect.TypeOf(lexer.Token{})
var sourceBigIntType = reflect.TypeOf(big.Int{})

// cloneSourceProgram preserves complete parser syntax, positions, documentation,
// recovery nodes and pointer aliases, while detaching all mutable storage,
// including large integer literal limbs. It never clones an analyzed program.
// Rules: rules/tooling/lsp.md — §§5.3(1–4),8.1;
// rules/compiler/parser_recovery.md — "Recovery goals".
func cloneSourceProgram(program *ast.Program) (*ast.Program, bool) {
	copier := syntaxCopier{pointers: map[syntaxPointer]reflect.Value{}}
	cloned := copier.copy(reflect.ValueOf(program)).Interface().(*ast.Program)
	return cloned, !copier.failed
}

// copy handles every current syntax shape structurally, so new exported AST
// fields are copied automatically. Unknown opaque state disables cache use
// instead of silently sharing references. Pointer identity is preserved within
// a copy but never between consumers or with the cached parse.
// Rules: rules/tooling/lsp.md — §§5.3(1–4),8.1.
func (c *syntaxCopier) copy(value reflect.Value) reflect.Value {
	if !value.IsValid() {
		return value
	}
	if value.Type() == sourceTokenType {
		return value
	}
	if value.Type() == sourceBigIntType {
		integer := value.Interface().(big.Int)
		return reflect.ValueOf(*new(big.Int).Set(&integer))
	}
	switch value.Kind() {
	case reflect.Interface:
		out := reflect.New(value.Type()).Elem()
		if !value.IsNil() {
			out.Set(c.copy(value.Elem()))
		}
		return out
	case reflect.Pointer:
		if value.IsNil() {
			return reflect.Zero(value.Type())
		}
		key := syntaxPointer{value.Type(), value.Pointer()}
		if out, exists := c.pointers[key]; exists {
			return out
		}
		out := reflect.New(value.Type().Elem())
		c.pointers[key] = out
		out.Elem().Set(c.copy(value.Elem()))
		return out
	case reflect.Struct:
		out := reflect.New(value.Type()).Elem()
		for i := 0; i < value.NumField(); i++ {
			if !value.Type().Field(i).IsExported() {
				c.failed = true
				continue
			}
			out.Field(i).Set(c.copy(value.Field(i)))
		}
		return out
	case reflect.Slice:
		if value.IsNil() {
			return reflect.Zero(value.Type())
		}
		out := reflect.MakeSlice(value.Type(), value.Len(), value.Len())
		for i := 0; i < value.Len(); i++ {
			out.Index(i).Set(c.copy(value.Index(i)))
		}
		return out
	case reflect.Array:
		out := reflect.New(value.Type()).Elem()
		for i := 0; i < value.Len(); i++ {
			out.Index(i).Set(c.copy(value.Index(i)))
		}
		return out
	case reflect.Map:
		if value.IsNil() {
			return reflect.Zero(value.Type())
		}
		out := reflect.MakeMapWithSize(value.Type(), value.Len())
		iter := value.MapRange()
		for iter.Next() {
			out.SetMapIndex(c.copy(iter.Key()), c.copy(iter.Value()))
		}
		return out
	case reflect.Bool, reflect.String, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr,
		reflect.Float32, reflect.Float64, reflect.Complex64, reflect.Complex128:
		return value
	default:
		c.failed = true
		return reflect.Zero(value.Type())
	}
}
