package sdkgo

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"strings"
)

// Reflection identifies the source type but does not retain its Go documentation.
type typeComments map[string]map[string]string

func (c typeComments) lookup(name string, source reflect.Type) (string, error) {
	const module = "github.com/compozy/compozy/"
	pkg, local := strings.CutPrefix(source.PkgPath(), module)
	if !local || source.Name() == "" {
		return "", nil
	}
	if _, cached := c[pkg]; !cached {
		docs, err := readTypeComments(pkg)
		if err != nil {
			return "", err
		}
		c[pkg] = docs
	}
	comment := c[pkg][source.Name()]
	if comment != "" && source.Name() != name {
		comment = strings.ReplaceAll(comment, source.Name(), name)
	}
	return comment, nil
}

func readTypeComments(pkg string) (map[string]string, error) {
	root, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	for {
		if _, err := os.Stat(filepath.Join(root, "go.mod")); err == nil {
			break
		}
		parent := filepath.Dir(root)
		if parent == root {
			return nil, fmt.Errorf("find source module for %q", pkg)
		}
		root = parent
	}
	paths, err := filepath.Glob(filepath.Join(root, filepath.FromSlash(pkg), "*.go"))
	if err != nil {
		return nil, err
	}
	comments := make(map[string]string)
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			return nil, fmt.Errorf("parse contract documentation in %s: %w", path, err)
		}
		for _, decl := range file.Decls {
			group, ok := decl.(*ast.GenDecl)
			if !ok || group.Tok != token.TYPE {
				continue
			}
			for _, spec := range group.Specs {
				typ, isType := spec.(*ast.TypeSpec)
				if !isType {
					continue
				}
				doc := typ.Doc
				if doc == nil && len(group.Specs) == 1 {
					doc = group.Doc
				}
				if doc != nil {
					comments[typ.Name.Name] = strings.TrimSpace(doc.Text())
				}
			}
		}
	}
	return comments, nil
}
