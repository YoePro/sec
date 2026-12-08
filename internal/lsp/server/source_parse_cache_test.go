package server

import (
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
)

func parseCacheSource(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("../../../testdata/lsp/source_parse_cache/syntax.sec")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// Cached syntax must be exactly fresh syntax across the real editor corpus,
// including malformed/recovered declarations, comments, numeric literals,
// generic packs, unit metadata and target directives.
// Rules: rules/tooling/lsp.md — §§5.3(1–4),8.1;
// rules/compiler/parser_recovery.md — "Recovery goals".
func TestSourceParseCacheFreshEquivalence(t *testing.T) {
	var cache sourceParseCache
	count := 0
	err := filepath.WalkDir("../../../testdata/lsp", func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || filepath.Ext(path) != ".sec" {
			return nil
		}
		text, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		fresh := parser.New(lexer.NewWithFile(string(text), path)).Parse()
		for attempt := 0; attempt < 2; attempt++ {
			cached, ok := cache.parse(path, string(text))
			if ok != !fresh.Fatal || (!fresh.Fatal && !reflect.DeepEqual(cached, fresh.Program)) {
				t.Fatalf("cached parse differs from fresh parse: %s attempt %d", path, attempt)
			}
		}
		count++
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if count < 30 {
		t.Fatalf("editor corpus unexpectedly small: %d", count)
	}
	if cache.parses != uint64(count) {
		t.Fatalf("%d parses for %d files: cache did not reuse syntax", cache.parses, count)
	}
}

// Each return owns all AST storage, including comments and big.Int limbs.
// Mutation on the cold return, on a warm return and on concurrent returns must
// leave the next caller byte-for-byte equivalent to a fresh parse.
// Rules: rules/tooling/lsp.md — §§5.3(1–4),7.
func TestSourceParseCacheDetachedSyntax(t *testing.T) {
	text := parseCacheSource(t)
	var cache sourceParseCache
	fresh := parser.New(lexer.NewWithFile(text, "syntax.sec")).Parse().Program
	var readers sync.WaitGroup
	for i := 0; i < 12; i++ {
		readers.Add(1)
		go func() {
			defer readers.Done()
			program, ok := cache.parse("syntax.sec", text)
			if !ok || !reflect.DeepEqual(program, fresh) {
				t.Error("detached parse differs before mutation")
				return
			}
			program.SourceProvenance = map[string]ast.SourceProvenance{"syntax.sec": ast.SourceCore}
			ast.Visit(program, func(node any) bool {
				switch value := node.(type) {
				case *ast.Identifier:
					value.Value = "mutated"
				case *ast.IntegerLiteral:
					if value.BigValue != nil {
						value.BigValue.SetInt64(17)
					}
				}
				return true
			})
			if len(program.Documentation) == 0 {
				t.Error("fixture lost its documentation attachment")
				return
			}
			target := program.Documentation[0].Declaration
			attached := false
			for _, statement := range program.Statements {
				ast.Visit(statement, func(node any) bool { attached = attached || node == target; return true })
			}
			if !attached || target == fresh.Documentation[0].Declaration {
				t.Error("documentation no longer points within its detached syntax tree")
				return
			}
			program.Documentation[0].Comments[0].Lexeme = "changed documentation"
			program.Comments[0].Comments[0].Lexeme = "changed comment"
			program.Documentation = nil
			program.Comments = nil
			program.Statements[0] = nil
		}()
	}
	readers.Wait()
	again, ok := cache.parse("syntax.sec", text)
	if !ok || !reflect.DeepEqual(again, fresh) || cache.parses != 1 {
		t.Fatal("cached syntax leaked a consumer's mutation")
	}
	// Explicitly check pointer aliases and large limbs, independent of how a
	// particular parser revision chooses to store literal values.
	literal := &ast.IntegerLiteral{BigValue: new(big.Int).Lsh(big.NewInt(1), 200)}
	aliased := &ast.Program{Statements: []ast.Statement{&ast.ExpressionStatement{Expression: literal}, &ast.ExpressionStatement{Expression: literal}}}
	aliased.SourceProvenance = map[string]ast.SourceProvenance{"source": ast.SourceCore}
	copy, ok := cloneSourceProgram(aliased)
	if !ok {
		t.Fatal("cannot clone syntax")
	}
	left := copy.Statements[0].(*ast.ExpressionStatement).Expression.(*ast.IntegerLiteral)
	right := copy.Statements[1].(*ast.ExpressionStatement).Expression.(*ast.IntegerLiteral)
	if left == literal || left != right || left.BigValue == literal.BigValue {
		t.Fatal("pointer alias topology was not detached")
	}
	copy.SourceProvenance["source"] = ast.SourceUser
	if aliased.SourceProvenance["source"] != ast.SourceCore {
		t.Fatal("provenance map was shared")
	}
	left.BigValue.SetBit(left.BigValue, 199, 1)
	if literal.BigValue.Bit(199) != 0 {
		t.Fatal("large integer backing was shared")
	}
}

// File contents, not mtime or document version, identify source syntax. The
// loader must still read disk and prefer open overlays on every request.
// Rules: rules/tooling/lsp.md — §§5.3(1–4); rules/projects/modules.md.
func TestParseSourceContentIdentity(t *testing.T) {
	sharedSourceParses.mu.Lock()
	before := sharedSourceParses.parses
	sharedSourceParses.mu.Unlock()
	path := filepath.Join(t.TempDir(), "source.sec")
	text := parseCacheSource(t)
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	check := func(text string, overlay SourceOverlay) {
		t.Helper()
		got, ok := ParseSource(path, overlay)
		want := parser.New(lexer.NewWithFile(text, path)).Parse()
		if ok != !want.Fatal || !reflect.DeepEqual(got, want.Program) {
			t.Fatal("loader reused different content")
		}
	}
	write(text)
	check(text, nil)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(text, "Identity", "RenamedX", 1)
	write(changed)
	if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	check(changed, nil)
	check(text, SourceOverlay{NormalizeSourcePath(path): text})
	check(changed, nil)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, ok := ParseSource(path, nil); ok {
		t.Fatal("cached AST hid a removed file")
	}
	check(text, SourceOverlay{NormalizeSourcePath(path): text})
	sharedSourceParses.mu.Lock()
	parses := sharedSourceParses.parses - before
	sharedSourceParses.mu.Unlock()
	if parses != 2 {
		t.Fatalf("public loader parsed %d times for two content versions", parses)
	}
	var cache sourceParseCache
	one, _ := cache.parse("one.sec", text)
	two, _ := cache.parse("two.sec", text)
	if reflect.DeepEqual(one, two) || cache.parses != 2 {
		t.Fatal("source identity lost token paths")
	}
}

// The cache is bounded across edits and paths; eviction and oversized inputs
// affect reuse only, never parse results. Unknown AST storage fails closed.
func TestSourceParseCacheBoundsAndFallback(t *testing.T) {
	var cache sourceParseCache
	for i := 0; i <= sourceParseEntries; i++ {
		cache.parse(fmt.Sprint(i), "")
	}
	if cache.lru.Len() != sourceParseEntries || len(cache.entries) != sourceParseEntries {
		t.Fatal("entry budget exceeded")
	}
	before := cache.parses
	cache.parse("0", "")
	if cache.parses != before+1 {
		t.Fatal("oldest entry was not evicted")
	}
	for i := 0; i < 3; i++ {
		cache.parse(fmt.Sprint(i), strings.Repeat(" ", 6<<20))
	}
	if cache.bytes > sourceParseBytes || cache.lru.Len() != 2 {
		t.Fatal("source-byte budget exceeded", cache.bytes, cache.lru.Len())
	}
	before = cache.parses
	oversized := strings.Repeat(" ", sourceParseBytes+1)
	cache.parse("large", oversized)
	cache.parse("large", oversized)
	if cache.parses != before+2 || cache.bytes > sourceParseBytes {
		t.Fatal("oversized input retained")
	}
	copier := syntaxCopier{pointers: map[syntaxPointer]reflect.Value{}}
	copier.copy(reflect.ValueOf(struct{ Hidden chan int }{make(chan int)}))
	if !copier.failed {
		t.Fatal("opaque mutable syntax was silently shared")
	}
}

var benchmarkParsedSource *ast.Program

func BenchmarkSourceParseCache(b *testing.B) {
	data, err := os.ReadFile("../../../testdata/lsp/type_components/catalog.sec")
	if err != nil {
		b.Fatal(err)
	}
	text := string(data)
	b.Run("fresh", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			benchmarkParsedSource = parser.New(lexer.NewWithFile(text, "catalog.sec")).Parse().Program
		}
	})
	b.Run("cached-detached", func(b *testing.B) {
		var cache sourceParseCache
		cache.parse("catalog.sec", text)
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			benchmarkParsedSource, _ = cache.parse("catalog.sec", text)
		}
	})
}

// Tokens are copied as values for speed. Guard that leaf assumption when their
// schema changes, so a future mutable field cannot bypass AST detachment.
func TestSourceSyntaxTokenLeaf(t *testing.T) {
	for i := 0; i < sourceTokenType.NumField(); i++ {
		switch sourceTokenType.Field(i).Type.Kind() {
		case reflect.String, reflect.Int, reflect.Bool:
		default:
			t.Fatalf("token field %s requires explicit detachment", sourceTokenType.Field(i).Name)
		}
	}
}
