package main

import (
	"sync"
	"unsafe"
)

// lineIndex records where each physical line of one document text starts.
// Line terminators are LF, CRLF and bare CR, exactly as the lexer counts
// lines.
type lineIndex struct {
	data   *byte
	length int
	starts []int
}

// lineIndexCache keeps the line index of the most recently converted texts,
// so converting many token positions of one snapshot (hover providers,
// diagnostics, highlights) scans the text once instead of once per token.
var lineIndexCache struct {
	sync.Mutex
	entries [4]*lineIndex
	next    int
}

// physicalLine returns the content of the zero-based physical line of text
// without its terminator.
// Rules: rules/tooling/lsp.md — "Position encoding"; rules/foundations/lexical.md — line terminators.
func physicalLine(text string, line int) (string, bool) {
	index := linesOf(text)
	if line < 0 || line >= len(index.starts) {
		return "", false
	}
	start := index.starts[line]
	end := len(text)
	if line+1 < len(index.starts) {
		end = index.starts[line+1]
	}
	for end > start && (text[end-1] == '\n' || text[end-1] == '\r') {
		end--
	}
	return text[start:end], true
}

// linesOf returns the cached line index of text, building it once per text.
// Strings are immutable, so the data pointer and length identify the text.
// Rules: rules/tooling/lsp.md — "Responsiveness model".
func linesOf(text string) *lineIndex {
	data, length := unsafe.StringData(text), len(text)
	lineIndexCache.Lock()
	for _, entry := range lineIndexCache.entries {
		if entry != nil && entry.data == data && entry.length == length {
			lineIndexCache.Unlock()
			return entry
		}
	}
	lineIndexCache.Unlock()
	index := &lineIndex{data: data, length: length, starts: []int{0}}
	for offset := 0; offset < length; offset++ {
		switch text[offset] {
		case '\n':
			index.starts = append(index.starts, offset+1)
		case '\r':
			if offset+1 < length && text[offset+1] == '\n' {
				offset++
			}
			index.starts = append(index.starts, offset+1)
		}
	}
	lineIndexCache.Lock()
	lineIndexCache.entries[lineIndexCache.next] = index
	lineIndexCache.next = (lineIndexCache.next + 1) % len(lineIndexCache.entries)
	lineIndexCache.Unlock()
	return index
}
