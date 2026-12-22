// Package yang compiles YANG modules into an immutable schema that is safe for
// concurrent reads. Problems are returned as diagnostics; nothing is logged.
package yang

import (
	"errors"
	"fmt"
	"io/fs"

	"github.com/sdcio/yang-go/internal/grammar"
	"github.com/sdcio/yang-go/internal/syntax"
)

// Compile compiles set into a schema. The schema is nil if any diagnostic has
// SeverityError; other diagnostics accompany a usable schema. Every code
// reported so far is an error in both policy modes.
func Compile(set SchemaSet, _ CompileOptions) (*Schema, []Diagnostic) {
	c := compiler{schema: &Schema{roots: children{}}}
	for _, input := range set.Modules {
		c.compileModule(set.FS, input)
	}
	for _, d := range c.diags {
		if d.Severity == SeverityError {
			return nil, c.diags
		}
	}
	return c.schema, c.diags
}

type compiler struct {
	schema *Schema
	diags  []Diagnostic
}

func (c *compiler) report(d Diagnostic) {
	c.diags = append(c.diags, d)
}

func (c *compiler) compileModule(fsys fs.FS, input ModuleInput) {
	src, err := readFile(fsys, input.Path)
	if err != nil {
		loc := Location{File: input.Path, ByteStart: -1, ByteEnd: -1}
		c.report(errorAt(CodeUnreadableFile, loc, "", err.Error()))
		return
	}
	root, syntaxErr := syntax.Parse(input.Path, src)
	if syntaxErr != nil {
		c.report(syntaxDiagnostic(*syntaxErr))
		return
	}
	if root.Keyword != "module" {
		c.report(errorAt(CodeSyntaxError, Location(root.Pos), root.Keyword,
			fmt.Sprintf("expected a module statement, found %q", root.Keyword)))
		return
	}
	if errs := grammar.Check(root); len(errs) > 0 {
		for _, err := range errs {
			c.report(syntaxDiagnostic(err))
		}
		return
	}

	module := &Module{name: root.Arg}
	for _, st := range root.Subs {
		switch st.Keyword {
		case "namespace":
			module.namespace = st.Arg
		case "prefix":
			module.prefix = st.Arg
		}
	}
	c.schema.modules = append(c.schema.modules, module)

	nodes := c.schema.roots
	if input.Conformance == ConformanceImportOnly {
		nodes = children{} // still checked, but not part of the schema
	}
	c.compileNodes(root, module, nil, nodes)
}

func readFile(fsys fs.FS, path string) ([]byte, error) {
	if fsys == nil {
		return nil, errors.New("schema set has no file system")
	}
	return fs.ReadFile(fsys, path)
}

// compileNodes adds the node statements directly below st to siblings.
func (c *compiler) compileNodes(st *syntax.Statement, module *Module, parent Node, siblings children) {
	for _, sub := range st.Subs {
		base := node{name: sub.Arg, module: module, parent: parent, location: Location(sub.Pos)}
		var compiled Node
		switch sub.Keyword {
		case "container":
			container := &Container{node: base, children: children{}}
			c.compileNodes(sub, module, container, container.children)
			compiled = container
		case "leaf":
			compiled = &Leaf{node: base, typ: c.compileType(sub)}
		default:
			continue
		}

		key := childKey{module.namespace, sub.Arg}
		if existing, ok := siblings[key]; ok {
			d := errorAt(CodeDuplicateChildName, Location(sub.Pos), sub.Keyword,
				fmt.Sprintf("node %q is already defined here", sub.Arg))
			d.Related = []Location{existing.Location()}
			c.report(d)
			continue
		}
		siblings[key] = compiled
	}
}

func (c *compiler) compileType(leaf *syntax.Statement) *Type {
	for _, st := range leaf.Subs {
		if st.Keyword != "type" {
			continue
		}
		kind, ok := builtinTypes[st.Arg]
		if !ok {
			c.report(errorAt(CodeUnknownType, Location(st.ArgPos), st.Keyword,
				fmt.Sprintf("%q is not a supported builtin type", st.Arg)))
		}
		return &Type{kind: kind}
	}
	return nil
}
