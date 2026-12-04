package formatter

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// A block or switch/match body whose brace shares its line with content gets
// its canonical brace lines in the first run, so a second run is a fixed
// point; one-line case tables, `} else {`, a line comment after `{` and
// comma-separated arms keep their form.
// Rules: rules/tooling/formatter.md — §8(3–8), §18(3)–(10a), §29(1–3).
func TestExecutableBlockBraceLines(t *testing.T) {
	input := "module m\n" +
		"fn Final(items: int[], flag: bool) int { if items.Len > 0u { return items[0] }\n" +
		"    return 0\n" +
		"}\n" +
		"fn Deferred() void { let files := 1\n" +
		"    defer { Use(files)\n" +
		"    }\n" +
		"    Use(files) }\n" +
		"fn Match(value: Option[int]) int {\n" +
		"    unsafe { match value { Some(number) => { return number } None => {} } }\n" +
		"    return match value { Some(_) => 1\n" +
		"        None => 0 }\n" +
		"}\n" +
		"fn Switch(flag: bool, code: int) int { // body\n" +
		"    switch code { case 1: if flag { return 1 } else { return 2 }\n" +
		"        case 2: return 3\n" +
		"        default: unsafe { return 4 } }\n" +
		"}\n" +
		"fn Use(value: int) void {}\n"
	want := "module m\n" +
		"fn Final(items: int[], flag: bool) int {\n" +
		"    if items.Len > 0u {\n" +
		"        return items[0]\n" +
		"    }\n" +
		"    return 0\n" +
		"}\n" +
		"fn Deferred() void {\n" +
		"    let files := 1\n" +
		"    defer {\n" +
		"        Use(files)\n" +
		"    }\n" +
		"    Use(files)\n" +
		"}\n" +
		"fn Match(value: Option[int]) int {\n" +
		"    unsafe {\n" +
		"        match value {\n" +
		"            Some(number) => {\n" +
		"                return number\n" +
		"            }\n" +
		"            None => {\n" +
		"            }\n" +
		"        }\n" +
		"    }\n" +
		"    return match value {\n" +
		"        Some(_) => 1\n" +
		"        None    => 0\n" +
		"    }\n" +
		"}\n" +
		"fn Switch(flag: bool, code: int) int { // body\n" +
		"    switch code {\n" +
		"        case 1:\n" +
		"            if flag {\n" +
		"                return 1\n" +
		"            } else {\n" +
		"                return 2\n" +
		"            }\n" +
		"        case 2: return 3\n" +
		"        default:\n" +
		"            unsafe {\n" +
		"                return 4\n" +
		"            }\n" +
		"    }\n" +
		"}\n" +
		"fn Use(value: int) void {\n" +
		"}\n"
	for _, width := range []int{2, 4, 6} {
		for _, style := range []VerticalStyle{VerticalStructured, VerticalCompact} {
			options := Options{IndentationWidth: width, VerticalStyle: style}
			lines := strings.Split(want, "\n")
			for i, line := range lines {
				indent := leadingSpaces(line)
				lines[i] = strings.Repeat(" ", indent/4*width) + line[indent:]
			}
			expected := strings.Join(lines, "\n")
			got := Format(Source{Text: input}, options)
			if got.Malformed || got.Text != expected {
				t.Fatalf("width %d style %s (malformed=%v):\n%s\nwant:\n%s", width, style, got.Malformed, got.Text, expected)
			}
			if again := Format(Source{Text: got.Text}, options).Text; again != got.Text {
				t.Fatalf("width %d style %s: not a fixed point:\n%s", width, style, again)
			}
		}
	}
}

// Every .sec file under testdata formats to a fixed point: a second run with
// the same options changes nothing.
// Rules: rules/tooling/formatter.md — §29(1–3).
func TestFormatterCorpusFixedPoint(t *testing.T) {
	if testing.Short() {
		t.Skip("corpus fixed point")
	}
	var paths []string
	err := filepath.WalkDir("../../testdata", func(path string, entry os.DirEntry, err error) error {
		if err == nil && !entry.IsDir() && strings.HasSuffix(path, ".sec") {
			paths = append(paths, path)
		}
		return err
	})
	if err != nil || len(paths) < 1000 {
		t.Fatalf("corpus: %v (%d files)", err, len(paths))
	}
	jobs := make(chan string)
	failures := make(chan string, len(paths)*2)
	var wait sync.WaitGroup
	for worker := 0; worker < 4; worker++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			for path := range jobs {
				data, err := os.ReadFile(path)
				if err != nil {
					failures <- path + ": " + err.Error()
					continue
				}
				for _, options := range []Options{{}, {VerticalStyle: VerticalCompact, IndentationWidth: 2, LineWidth: 80}} {
					first := Format(Source{Text: string(data)}, options)
					if again := Format(Source{Text: first.Text}, options).Text; again != first.Text {
						failures <- fmt.Sprintf("%s %+v: second formatting run changes the output", path, options)
					}
				}
			}
		}()
	}
	for _, path := range paths {
		jobs <- path
	}
	close(jobs)
	wait.Wait()
	close(failures)
	for failure := range failures {
		t.Error(failure)
	}
}
