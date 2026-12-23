// Copyright 2026 Nokia
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Package yang compiles YANG modules into an immutable schema that is safe for
// concurrent reads. Problems are returned as diagnostics; nothing is logged.
package yang

import (
	"fmt"

	"github.com/sdcio/yang-go/internal/syntax"
)

// Compile compiles set into a schema. The schema is nil if any diagnostic has
// SeverityError; other diagnostics accompany a usable schema.
//
// One run reports the problems of all files. What cannot be read reliably is left
// out, and so are findings that can be a consequence of an error already
// reported. The order of the diagnostics depends only on set and opts. The file
// system is used by one goroutine at a time.
//
// The grammar of every statement is checked, typedefs, identities, features and
// extensions are resolved, groupings are expanded, augments and deviations are
// applied, leafrefs are resolved, defaults and the structure of the finished tree are
// checked, and when and must expressions are parsed. No if-feature condition hides
// anything; see Schema.View.
func Compile(set SchemaSet, opts CompileOptions) (*Schema, []Diagnostic) {
	c := compiler{
		set:            set.normalized(),
		policy:         opts.Policy,
		schema:         &Schema{},
		submodules:     submoduleFiles{included: map[submoduleName]bool{}},
		unlisted:       unlistedFiles{parsed: map[string]*sourceFile{}, headers: map[string]header{}},
		byName:         map[string][]*draft{},
		broken:         map[string]bool{},
		plainTypes:     map[typeName]*Type{},
		groupingFaults: map[int][]*groupingSource{},
		patterns:       patternCache{map[string]expression{}, map[Pattern]*Pattern{}},
		types:          map[placed]*Type{},
		uses:           map[placed]*grouping{},
		circular:       map[*syntax.Statement]bool{},
		reported:       map[string]int{},
		deviating:      map[*syntax.Statement]bool{},

		ifFeatures:     map[placed]*IfFeatureExpr{},
		ifFeatureTexts: map[string]*IfFeatureExpr{},

		names:        map[*Type]map[string]*assignedName{},
		joinedRanges: map[*Range][]Range{},

		expressions: newExpressionCache(),
		paths:       map[*LeafrefPath]origin{},
		badPaths:    map[badPath]bool{},

		extensions: newExtensionRecords(),

		typedefDefaults: map[*Typedef]placed{},
		badDefaults:     map[badDefault]bool{},
		ofUses:          map[*syntax.Statement]bool{},
	}
	c.forgetNodes()
	c.load()
	c.link()
	if opts.RetainAST {
		c.retainSource()
	}
	c.resolveExtensions()
	c.resolveFeatures()
	c.resolveIdentities()
	c.resolveTypedefs()
	c.linkGroupings()
	c.promote()
	c.build()
	c.applyAugments()
	c.applyDeviations()
	c.finish()
	c.resolveLeafrefs()
	c.checkTypedefDefaults()
	c.checkModules()
	c.checkAugments()
	c.checkUnusedGroupings()
	c.tolerateUnused()
	for _, d := range c.diags {
		if d.Severity == SeverityError {
			return nil, c.diags
		}
	}
	return c.schema, c.diags
}

type compiler struct {
	set    SchemaSet
	policy CompilePolicy
	schema *Schema
	diags  []Diagnostic

	submodules submoduleFiles
	unlisted   unlistedFiles
	drafts     []*draft            // in schema set order, followed by the modules that imports add
	byName     map[string][]*draft // all revisions of a module
	broken     map[string]bool     // names of modules left out because of errors in their files

	plainTypes map[typeName]*Type // shared by all type statements without substatements
	patterns   patternCache
	derivation []typedefStep // the typedefs in progress, outermost first

	names        map[*Type]map[string]*assignedName // results of namesOf
	joinedRanges map[*Range][]Range                 // results of joined, by the first interval

	types     map[placed]*Type           // of the leaves; nil for one with errors
	groupings []*grouping                // of all modules, those with a uses before what they use
	uses      map[placed]*grouping       // what a uses statement refers to; nil if that is not usable
	circular  map[*syntax.Statement]bool // the uses statements that close a circle of groupings
	reported  map[string]int             // findings inside groupings, with the index of the diagnostic; see reportWithin

	groupingFaults map[int][]*groupingSource // see recordGroupingFault

	expressions    expressionCache
	ifFeatures     map[placed]*IfFeatureExpr // nil for one with errors
	ifFeatureTexts map[string]*IfFeatureExpr // by text and the features that it names
	paths          map[*LeafrefPath]origin   // the path statements of leafrefs
	badPaths       map[badPath]bool          // findings about absolute paths

	extensions extensionRecords
	sources    map[*syntax.Statement]*RawStatement // of files, nodes and extensions; nil unless they are retained

	typedefDefaults map[*Typedef]placed        // the default statement that holds for each, its own or inherited; none if it is not known
	badDefaults     map[badDefault]bool        // findings about defaults of types with leafrefs
	ofUses          map[*syntax.Statement]bool // whether a condition is that of a uses statement, not of an augment

	augments []*augmentation // of all implemented modules, shallow targets first

	deviating    map[*syntax.Statement]bool // the properties that deviations state
	removedNodes []removedNode              // by deviations; the nodes in them are not listed

	nodeRecords

	unit      *unit      // whose statements are being compiled
	scope     *scope     // around those statements
	module    *Module    // that the nodes become part of
	expansion *expansion // that the statements are expanded in, or nil
	unused    bool       // the nodes are those of an unused grouping, which no augment can reach
	tooDeep   bool       // a finding about depth is reported
	usedDeep  bool       // and one that concerns the schema
	depth     int        // of nested nodes and uses statements
}

// nodeRecords holds what is known about nodes only during compilation.
type nodeRecords struct {
	origins    map[Node]origin   // of written nodes
	added      map[Node][]origin // the must, unique and if-feature statements that refines and deviations add
	conditions map[Node][]origin // the when and if-feature statements of the uses and augments that added the node directly, innermost first

	// refined has the properties that a refine or deviation replaces, by keyword.
	// Without a statement the property is deleted, or not known because of an error
	// if there is no unit either.
	refined map[nodeName]origin
	// defaults has the default statements of each leaf-list where a refine or
	// deviation changes them.
	defaults map[Node][]origin
	// removed has the must and unique statements that deviations delete.
	removed map[Node]map[*syntax.Statement]bool

	incomplete map[place]bool     // places that lack any number of children because of errors
	absent     map[childName]bool // children that have errors
}

// nodeName is the name of a property of a node.
type nodeName struct {
	node Node
	name string
}

// place is where children are: below a node, or else at the top level of a module.
type place struct {
	node   Node
	module *Module // nil if there is a node
}

// placeOf returns the place below parent, or the top level of module if parent is
// nil.
func placeOf(parent Node, module *Module) place {
	if parent != nil {
		module = nil
	}
	return place{parent, module}
}

// childName is the name of a child at a place.
type childName struct {
	place place
	name  string
}

func (c *compiler) forgetNodes() {
	c.nodeRecords = nodeRecords{
		origins:    map[Node]origin{},
		added:      map[Node][]origin{},
		conditions: map[Node][]origin{},
		refined:    map[nodeName]origin{},
		defaults:   map[Node][]origin{},
		removed:    map[Node]map[*syntax.Statement]bool{},
		incomplete: map[place]bool{},
		absent:     map[childName]bool{},
	}
}

// placed is a statement in one of the modules that its file is part of: revisions
// of a module can share a submodule, whose names then mean different things.
type placed struct {
	statement *syntax.Statement
	unit      *unit
}

// origin is a statement that defines a node or property.
type origin struct {
	statement *syntax.Statement
	unit      *unit
	expansion *expansion // nil outside groupings
}

// inSchema reports whether the nodes that are being built become part of the
// schema.
func (c *compiler) inSchema() bool {
	return !c.unused && c.module.conformance == ConformanceImplemented
}

func (c *compiler) severity(code DiagnosticCode) Severity { return c.policy.severity(code) }

// report adds d with the severity that the policy gives its code. A finding
// inside a grouping is reported for its first use only.
func (c *compiler) report(d Diagnostic) Severity {
	return c.reportWithin(d, c.expansion)
}

// reportWithin is report for a finding whose cause lies within the expansion
// cause, which is the current one or around it. It is reported again for each
// other use on the way there, because each of them can be wrong on its own.
func (c *compiler) reportWithin(d Diagnostic, cause *expansion) Severity {
	d.Severity = c.severity(d.Code)
	index := len(c.diags)
	if c.expansion != nil {
		d.UsesChain = c.expansion.usesChain()
	}
	if c.expansion != nil || c.unused {
		key := fmt.Sprint(d.Code, d.Location, d.Message, d.Related, d.UsesChain[:c.expansion.level()-cause.level()])
		if first, known := c.reported[key]; known {
			if c.groupingFaults[first] != nil {
				c.recordGroupingFault(first, cause)
			}
			return d.Severity
		}
		c.reported[key] = index
	}
	if d.Code.severity(PolicyTolerant) == SeverityError {
		c.recordGroupingFault(index, cause)
	}
	c.diags = append(c.diags, d)
	return d.Severity
}
