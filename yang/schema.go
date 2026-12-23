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

package yang

import (
	"fmt"
	"iter"
	"slices"
	"strings"
)

// Schema is the result of a successful compilation. It is immutable. Its
// children are the top-level nodes of all implemented modules, in schema set
// order; they are looked up like those of a BranchNode.
type Schema struct {
	branch
	modules     []*Module
	byName      map[string]*Module
	byNamespace map[string]*Module

	features   []*Feature       // of all modules; each comes after those that its conditions name
	conditions []*IfFeatureExpr // each distinct one
}

// Modules returns all modules in schema set order, import-only ones and every
// revision included. Those from search paths follow, by name and revision.
// Submodules are part of their module.
func (s *Schema) Modules() iter.Seq[*Module] { return slices.Values(s.modules) }

// Module returns the module with the given name, or nil. Of several revisions
// it is the implemented one, or else the newest.
func (s *Schema) Module(name string) *Module { return s.byName[name] }

// ModuleByNamespace is Module for a namespace. If several modules share it, the
// first implemented one is found.
func (s *Schema) ModuleByNamespace(ns string) *Module { return s.byNamespace[ns] }

// FindDataPath finds a node in the Data View by its RFC 7951 path, such as
// "/module-a:system/hostname". An unqualified first segment is accepted if one
// module matches and is an *AmbiguousPathError if several do. An unqualified
// later segment belongs to its parent's module.
func (s *Schema) FindDataPath(path string) (Node, error) {
	return s.find(path, dataOf, everyNode)
}

// FindSchemaPath is FindDataPath for the Schema View, whose paths name the
// choices and cases on the way to a node. It also finds RPCs, actions and
// notifications and the nodes in them, such as "/module-a:reset/input/delay".
func (s *Schema) FindSchemaPath(path string) (Node, error) {
	return s.find(path, func(b *branch) *children { return &b.schema }, everyNode)
}

func dataOf(b *branch) *children { return &b.data }

func everyNode(_, _ Node) bool { return true }

// find follows path through the children that view selects, as far as visible
// accepts them below the node before.
func (s *Schema) find(path string, view func(*branch) *children, visible func(n, parent Node) bool) (Node, error) {
	rest, ok := strings.CutPrefix(path, "/")
	if !ok {
		return nil, fmt.Errorf("path %q does not start with \"/\"", path)
	}

	var found Node
	siblings := view(&s.branch)
	for _, segment := range strings.Split(rest, "/") {
		parent := found
		moduleName, local, qualified := strings.Cut(segment, ":")
		switch {
		case qualified:
			module := s.Module(moduleName)
			if module == nil {
				return nil, fmt.Errorf("path %q: unknown module %q", path, moduleName)
			}
			found = siblings.ofModule(module, local)
		case found != nil:
			found = siblings.ofModule(found.Module(), segment)
		default:
			candidates := slices.DeleteFunc(siblings.byName(segment), func(n Node) bool { return !visible(n, nil) })
			if len(candidates) > 1 {
				return nil, &AmbiguousPathError{Path: path, Segment: segment, Candidates: candidates}
			}
			if len(candidates) == 1 {
				found = candidates[0]
			}
		}
		if found == nil || !visible(found, parent) {
			return nil, fmt.Errorf("path %q: no node %q", path, segment)
		}
		siblings = &children{}
		if inside := branchOf(found); inside != nil {
			siblings = view(inside)
		}
	}
	return found, nil
}

// AmbiguousPathError reports an unqualified first path segment that matches
// top-level nodes of more than one module.
type AmbiguousPathError struct {
	Path       string
	Segment    string
	Candidates []Node // in schema set order
}

func (e *AmbiguousPathError) Error() string {
	names := make([]string, len(e.Candidates))
	for i, candidate := range e.Candidates {
		names[i] = candidate.QualifiedName()
	}
	return fmt.Sprintf("path %q: segment %q is ambiguous: %s", e.Path, e.Segment, strings.Join(names, ", "))
}

// Module is a compiled YANG module. It is immutable and is not itself a Node.
type Module struct {
	name        string
	namespace   string
	prefix      string
	version     string
	revision    string
	description string
	prefixes    map[string]*Module

	conformance Conformance
	top         branch // empty for an import-only module
	typedefs    []*Typedef
	identities  []*Identity
	features    []*Feature

	extensionDefs []*ExtensionDef
	extensions    []*ExtensionInstance
	statements    []*RawStatement
}

func (m *Module) Name() string      { return m.name }
func (m *Module) Namespace() string { return m.namespace }

// Prefix returns the prefix the module declares for itself.
func (m *Module) Prefix() string { return m.prefix }

// YangVersion returns "1" or "1.1".
func (m *Module) YangVersion() string { return m.version }

// Revision returns the date of the newest revision, or an empty string if the
// module states none.
func (m *Module) Revision() string { return m.revision }

// Description returns what the module statement itself says, not a submodule or a
// revision. It is empty if there is none.
func (m *Module) Description() string { return m.description }

func (m *Module) Conformance() Conformance { return m.conformance }

// ResolvePrefix returns the module that a prefix stands for in the module
// statement, including the module's own prefix, or nil. Submodules declare
// their own prefixes, which can differ.
func (m *Module) ResolvePrefix(prefix string) *Module { return m.prefixes[prefix] }

// DataChildren returns the module's top-level nodes in the Data View: its own,
// then those of its submodules. An import-only module has none in either view.
func (m *Module) DataChildren() iter.Seq[Node] { return m.top.DataChildren() }

func (m *Module) SchemaChildren() iter.Seq[Node] { return m.top.SchemaChildren() }

// RPCs returns the RPCs of the module, then those of its submodules. An
// import-only module has none.
func (m *Module) RPCs() iter.Seq[*RPC] { return ofType[*RPC](m.top.schema.nodes) }

// Notifications returns the top-level notifications in the same order as RPCs.
func (m *Module) Notifications() iter.Seq[*Notification] {
	return ofType[*Notification](m.top.schema.nodes)
}

// Typedefs returns the typedefs at the top level of the module, then those of its
// submodules. Those inside other statements can only be reached from a Type.
func (m *Module) Typedefs() iter.Seq[*Typedef] { return slices.Values(m.typedefs) }

// Identities returns the identities of the module, then those of its submodules.
func (m *Module) Identities() iter.Seq[*Identity] { return slices.Values(m.identities) }

// Features returns the features of the module, then those of its submodules.
func (m *Module) Features() iter.Seq[*Feature] { return slices.Values(m.features) }

// ExtensionDefs returns the extensions that the module defines, then those of its
// submodules.
func (m *Module) ExtensionDefs() iter.Seq[*ExtensionDef] { return slices.Values(m.extensionDefs) }

// Extensions returns the extensions written directly in the module statement, then
// those in its submodule statements.
func (m *Module) Extensions() iter.Seq[*ExtensionInstance] { return slices.Values(m.extensions) }

// Statements returns the source of the module, then that of each submodule, as
// written. There is none unless CompileOptions.RetainAST.
func (m *Module) Statements() iter.Seq[*RawStatement] { return slices.Values(m.statements) }
