package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"sec/internal/governance"

	"gopkg.in/yaml.v3"
)

// Document is one governance fragment parsed as a yaml.Node tree. Editing works
// on the tree so untouched values keep their exact content.
type Document struct {
	Path   string
	Source []byte
	Root   *yaml.Node // the document's top-level value node
}

// loadDocument parses one fragment and rejects the YAML features governance
// does not use (aliases, multiple documents) and duplicate mapping keys, which
// ordinary decoding silently resolves by dropping one value.
func loadDocument(path string) (*Document, error) {
	source, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return parseDocument(path, source)
}

func parseDocument(path string, source []byte) (*Document, error) {
	syntax, err := governance.ParseYAML(path, source)
	if err != nil {
		return nil, err
	}
	return &Document{Path: syntax.Path, Source: syntax.Source, Root: syntax.Root}, nil
}

// nonLedgerDirs are governance subdirectories that hold registers outside
// the implementation ledger, such as legal/compliance records
// (governance/licensing/README.md): they are not fragments, are not listed in
// index.yaml and never count as implementation progress.
var nonLedgerDirs = map[string]bool{"licensing": true, ".yamlstatus": true, "yamlstatus.lock": true}

// nonLedgerPath reports whether path (relative to the governance root) lies in
// a non-ledger register directory.
func nonLedgerPath(relative string) bool {
	first := strings.SplitN(filepath.ToSlash(relative), "/", 2)[0]
	return nonLedgerDirs[first]
}

// skipNonLedger returns filepath.SkipDir for a non-ledger directory below dir.
func skipNonLedger(dir, path string, d fs.DirEntry) error {
	if d.IsDir() && path != dir {
		if relative, err := filepath.Rel(dir, path); err == nil && nonLedgerPath(relative) {
			return filepath.SkipDir
		}
	}
	return nil
}

// governanceFiles lists the YAML fragments below dir in a stable order.
func governanceFiles(dir string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if skip := skipNonLedger(dir, path, d); skip != nil {
			return skip
		}
		ext := strings.ToLower(filepath.Ext(path))
		if !d.IsDir() && (ext == ".yaml" || ext == ".yml") {
			files = append(files, path)
		}
		return nil
	})
	sort.Strings(files)
	return files, err
}

// mappingValue returns the value node for key, or nil.
func mappingValue(mapping *yaml.Node, key string) *yaml.Node {
	if mapping == nil || mapping.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			return mapping.Content[i+1]
		}
	}
	return nil
}

// integrations returns the integration mappings of a document: the entries of
// an `integrations` list, a top-level list, or a single top-level integration.
func (d *Document) integrations() []*yaml.Node {
	switch d.Root.Kind {
	case yaml.SequenceNode:
		return d.Root.Content
	case yaml.MappingNode:
		if list := mappingValue(d.Root, "integrations"); list != nil && list.Kind == yaml.SequenceNode {
			return list.Content
		}
		if mappingValue(d.Root, "id") != nil {
			return []*yaml.Node{d.Root}
		}
	}
	return nil
}

func integrationID(node *yaml.Node) string {
	if id := mappingValue(node, "id"); id != nil && id.Kind == yaml.ScalarNode {
		return id.Value
	}
	return ""
}

// Workspace is the set of governance fragments an edit command operates on.
type Workspace struct {
	Documents []*Document
}

func loadWorkspace(dir string) (*Workspace, error) {
	files, err := governanceFiles(dir)
	if err != nil {
		return nil, err
	}
	workspace := &Workspace{}
	for _, file := range files {
		document, err := loadDocument(file)
		if err != nil {
			return nil, err
		}
		workspace.Documents = append(workspace.Documents, document)
	}
	return workspace, nil
}

// find locates exactly one integration by ID across the workspace.
func (w *Workspace) find(id string) (*Document, *yaml.Node, error) {
	var foundDocument *Document
	var found *yaml.Node
	for _, document := range w.Documents {
		for _, integration := range document.integrations() {
			if integrationID(integration) != id {
				continue
			}
			if found != nil {
				return nil, nil, fmt.Errorf("integration ID %q is defined in %s and %s", id, foundDocument.Path, document.Path)
			}
			foundDocument, found = document, integration
		}
	}
	if found == nil {
		return nil, nil, fmt.Errorf("integration ID %q not found", id)
	}
	return foundDocument, found, nil
}
