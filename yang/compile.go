// Package yang compiles YANG modules into an immutable schema that is safe for
// concurrent reads. Problems are returned as diagnostics; nothing is logged.
package yang

import "github.com/sdcio/yang-go/internal/syntax"

// Compile compiles set into a schema. The schema is nil if any diagnostic has
// SeverityError; other diagnostics accompany a usable schema.
//
// The grammar of every statement is checked, and typedefs and identities are resolved, but only
// the data nodes, choices and cases written directly in a module or its
// submodules become nodes. Nothing is added by uses, augment, rpc, action or
// notification, and deviations are not applied. In a module with uses or
// augment, a key, unique leaf or default case that cannot be found is left out
// without a diagnostic.
func Compile(set SchemaSet, opts CompileOptions) (*Schema, []Diagnostic) {
	c := compiler{
		set:        set,
		mode:       opts.Policy.Mode,
		schema:     &Schema{},
		submodules: submoduleFiles{parsed: map[string]*sourceFile{}, included: map[submoduleName]bool{}},
		byName:     map[string][]*draft{},
		broken:     map[string]bool{},
		plainTypes: map[typeName]*Type{},
		patterns:   patternCache{map[string]expression{}, map[Pattern]*Pattern{}},
		origins:    map[Node]origin{},
	}
	c.load()
	c.link()
	c.resolveIdentities()
	c.resolveTypedefs()
	c.build()
	c.finish()
	for _, d := range c.diags {
		if d.Severity == SeverityError {
			return nil, c.diags
		}
	}
	return c.schema, c.diags
}

type compiler struct {
	set    SchemaSet
	mode   PolicyMode
	schema *Schema
	diags  []Diagnostic

	submodules submoduleFiles
	drafts     []*draft            // in schema set order
	byName     map[string][]*draft // all revisions of a module
	broken     map[string]bool     // names of modules left out because of errors in their files

	plainTypes map[typeName]*Type // shared by all type statements without substatements
	patterns   patternCache
	derivation []typedefStep // the typedefs in progress, outermost first

	origins map[Node]origin
	unit    *unit  // whose statements are being compiled
	scope   *scope // around those statements
}

// origin is where a written node comes from.
type origin struct {
	statement *syntax.Statement
	unit      *unit
}

// report adds d with the severity that the policy gives its code.
func (c *compiler) report(d Diagnostic) Severity {
	d.Severity = d.Code.severity(c.mode)
	c.diags = append(c.diags, d)
	return d.Severity
}
