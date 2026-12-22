// Package yang compiles YANG modules into an immutable schema that is safe for
// concurrent reads. Problems are returned as diagnostics; nothing is logged.
package yang

import (
	"errors"
	"fmt"
	"io/fs"
)

// Conformance states whether a module contributes nodes to the schema.
type Conformance uint8

const (
	ConformanceImplemented Conformance = iota
	ConformanceImportOnly              // supplies definitions but no nodes
)

// ModuleInput selects one module file of a SchemaSet.
type ModuleInput struct {
	Path        string // path within SchemaSet.FS
	Conformance Conformance
}

// SchemaSet is the complete input of one compilation. Only the listed modules
// are compiled; other files in FS are ignored.
type SchemaSet struct {
	FS      fs.FS
	Modules []ModuleInput
}

// PolicyMode selects how deviations from the YANG RFCs are treated.
type PolicyMode uint8

const (
	PolicyStrict   PolicyMode = iota // follow the RFCs
	PolicyTolerant                   // accept known vendor quirks with a warning
)

// CompilePolicy governs which findings prevent a schema.
type CompilePolicy struct {
	Mode PolicyMode
}

// CompileOptions configures Compile. The zero value is strict.
type CompileOptions struct {
	Policy CompilePolicy
}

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
	root, syntaxErr := parseFile(input.Path, src)
	if syntaxErr != nil {
		c.report(*syntaxErr)
		return
	}
	if root.keyword != "module" {
		c.report(errorAt(CodeSyntaxError, root.loc, root.keyword,
			fmt.Sprintf("expected a module statement, found %q", root.keyword)))
		return
	}
	if diags := checkGrammar(root); len(diags) > 0 {
		c.diags = append(c.diags, diags...)
		return
	}

	module := &Module{name: root.arg}
	for _, st := range root.subs {
		switch st.keyword {
		case "namespace":
			module.namespace = st.arg
		case "prefix":
			module.prefix = st.arg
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
func (c *compiler) compileNodes(st *statement, module *Module, parent Node, siblings children) {
	for _, sub := range st.subs {
		base := node{name: sub.arg, module: module, parent: parent, location: sub.loc}
		var compiled Node
		switch sub.keyword {
		case "container":
			container := &Container{node: base, children: children{}}
			c.compileNodes(sub, module, container, container.children)
			compiled = container
		case "leaf":
			compiled = &Leaf{node: base, typ: c.compileType(sub)}
		default:
			continue
		}

		key := childKey{module.namespace, sub.arg}
		if existing, ok := siblings[key]; ok {
			d := errorAt(CodeDuplicateChildName, sub.loc, sub.keyword,
				fmt.Sprintf("node %q is already defined here", sub.arg))
			d.Related = []Location{existing.Location()}
			c.report(d)
			continue
		}
		siblings[key] = compiled
	}
}

func (c *compiler) compileType(leaf *statement) *Type {
	for _, st := range leaf.subs {
		if st.keyword != "type" {
			continue
		}
		kind, ok := builtinTypes[st.arg]
		if !ok {
			c.report(errorAt(CodeUnknownType, st.argLoc, st.keyword,
				fmt.Sprintf("%q is not a supported builtin type", st.arg)))
		}
		return &Type{kind: kind}
	}
	return nil
}
