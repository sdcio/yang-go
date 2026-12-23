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
	"slices"
	"strings"

	"github.com/sdcio/yang-go/internal/syntax"
)

// LeafrefPath is the path of a leafref type. Its fields must not be changed,
// because types can share it.
//
// A path has a meaning only for the leaf or leaf-list that has the type. In the
// type of a Typedef, Target is therefore nil and a name without a prefix has no
// Namespace; the type of a node has both.
type LeafrefPath struct {
	Raw      string        // as written
	Absolute bool          // starts at the top level, not at the node
	Steps    []LeafrefStep // empty if the path calls deref(), which CodeLeafrefDerefInPath reports
	Target   Node          // *Leaf or *LeafList; nil if it is not known, which is reported
}

// LeafrefStep is ".." or the name of a node.
type LeafrefStep struct {
	Parent     bool // true for "..", which has no name
	Namespace  string
	Prefix     string // empty when there is none
	Local      string
	Predicates []LeafrefPredicate
}

// LeafrefPredicate selects the entries of a list whose key has the value that is
// found at CurrentPath, seen from the node with the leafref type.
type LeafrefPredicate struct {
	KeyNamespace string
	KeyLocal     string
	CurrentPath  []LeafrefStep // begins with ".."
}

// placement tells what the meaning of a type depends on.
type placement uint8

const (
	anywhere placement = iota // only on the type itself
	inModule                  // also on the module of the node, because of an absolute leafref path
	atNode                    // also on the place of the node, because of a relative one
)

// buildPath compiles the path statement st of u. It returns nil if a prefix has
// no meaning, which is reported here or was when the module was linked.
func (c *compiler) buildPath(st *syntax.Statement, u *unit) *LeafrefPath {
	path := &LeafrefPath{Raw: st.Arg}
	if strings.Contains(st.Arg, "deref(") {
		c.report(diagnosticAt(CodeLeafrefDerefInPath, Location(st.ArgPos), st.Keyword,
			fmt.Sprintf("the grammar does not allow deref() in leafref path %q, so its target is not known", st.Arg)))
		return path
	}
	path.Absolute = strings.HasPrefix(st.Arg, "/")
	parser := pathParser{rest: st.Arg, namespace: func(name string) (string, bool) {
		if !strings.Contains(name, ":") {
			return "", true
		}
		d, _, ok := c.resolve(u, st, name)
		if !ok {
			return "", false
		}
		return d.namespace, true
	}}
	path.Steps = parser.steps()
	if parser.failed {
		return nil
	}
	c.paths[path] = origin{statement: st, unit: u}
	return path
}

// pathParser divides a path that the grammar has accepted.
type pathParser struct {
	rest      string
	namespace func(name string) (namespace string, ok bool)
	failed    bool // a namespace is not known
}

func (p *pathParser) skipSpace() { p.rest = strings.TrimLeft(p.rest, " \t\r\n") }

// accept skips token if it comes next.
func (p *pathParser) accept(token string) bool {
	p.skipSpace()
	rest, ok := strings.CutPrefix(p.rest, token)
	p.rest = rest
	return ok
}

// steps parses up to the end of the path or of the predicate around it.
func (p *pathParser) steps() []LeafrefStep {
	var steps []LeafrefStep
	p.accept("/")
	for {
		if p.accept("..") {
			steps = append(steps, LeafrefStep{Parent: true})
		} else {
			step := LeafrefStep{}
			step.Namespace, step.Prefix, step.Local = p.name()
			for p.accept("[") {
				var predicate LeafrefPredicate
				predicate.KeyNamespace, _, predicate.KeyLocal = p.name()
				for _, token := range []string{"=", "current", "(", ")"} {
					p.accept(token)
				}
				predicate.CurrentPath = p.steps()
				p.accept("]")
				step.Predicates = append(step.Predicates, predicate)
			}
			steps = append(steps, step)
		}
		if !p.accept("/") {
			return steps
		}
	}
}

func (p *pathParser) name() (namespace, prefix, local string) {
	p.skipSpace()
	end := strings.IndexAny(p.rest, "/[]= \t\r\n")
	if end < 0 {
		end = len(p.rest)
	}
	name := p.rest[:end]
	p.rest = p.rest[end:]
	namespace, ok := p.namespace(name)
	p.failed = p.failed || !ok
	prefix, local, prefixed := strings.Cut(name, ":")
	if !prefixed {
		return namespace, "", name
	}
	return namespace, prefix, local
}

// inNamespace returns steps with the given namespace for names without a prefix.
func inNamespace(steps []LeafrefStep, namespace string) []LeafrefStep {
	steps = slices.Clone(steps)
	for i := range steps {
		step := &steps[i]
		if step.Prefix == "" && !step.Parent {
			step.Namespace = namespace
		}
		step.Predicates = slices.Clone(step.Predicates)
		for j := range step.Predicates {
			predicate := &step.Predicates[j]
			if predicate.KeyNamespace == "" {
				predicate.KeyNamespace = namespace
			}
			predicate.CurrentPath = inNamespace(predicate.CurrentPath, namespace)
		}
	}
	return steps
}

// resolveLeafrefs finds the targets of all leafrefs in the schema, and with them
// the Effective Types and the Reverse Leafrefs. The nodes of import-only modules
// are not part of the schema, and their paths are not followed.
func (c *compiler) resolveLeafrefs() {
	r := c.newLeafrefResolver(&c.schema.data)
	for _, d := range c.drafts {
		r.collect(d.top.schema.nodes)
	}
	r.resolve()
	for _, n := range r.leaves {
		for _, ref := range r.references(*typeOf(n)) {
			switch target := ref.path.Target.(type) {
			case *Leaf:
				target.referencedBy = append(target.referencedBy, n)
			case *LeafList:
				target.referencedBy = append(target.referencedBy, n)
			}
		}
	}
}

// resolveUnusedLeafrefs does the same for top, the nodes of an unused grouping,
// to report what is wrong. A path that leaves the grouping is not judged, because
// it depends on where the grouping is meant to be used.
func (c *compiler) resolveUnusedLeafrefs(top *branch) {
	if c.module.conformance == ConformanceImportOnly {
		return
	}
	r := c.newLeafrefResolver(&top.data)
	r.collect(top.schema.nodes)
	r.resolve()
}

// typeOf returns where n, a leaf or leaf-list, has its type. It is nil for other
// nodes.
func typeOf(n Node) **Type {
	switch n := n.(type) {
	case *Leaf:
		return &n.typ
	case *LeafList:
		return &n.typ
	}
	return nil
}

// leafrefResolver gives leaves types of their own where these contain leafrefs.
// Leaves for which a type has the same meaning share it.
type leafrefResolver struct {
	c      *compiler
	top    *children // the data nodes above which there is no other
	leaves []Node    // leaves and leaf-lists whose types contain leafrefs

	bound    map[boundType]*Type
	settled  map[*Type]bool // the Effective Type is complete
	progress map[Node]int   // for leaves whose targets are not followed to the end: 1 + the index in the current search, or 0
}

// boundType is a type as the nodes in one place see it.
type boundType struct {
	typ    *Type
	module *Module
	place  Node // see dataPlace; for an absolute path the operation, if any
}

// reference is a leafref anywhere in the type of a leaf.
type reference struct {
	path      *LeafrefPath
	statement *syntax.Statement
}

func (c *compiler) newLeafrefResolver(top *children) *leafrefResolver {
	return &leafrefResolver{c: c, top: top, bound: map[boundType]*Type{}, settled: map[*Type]bool{}, progress: map[Node]int{}}
}

func (r *leafrefResolver) collect(nodes []Node) {
	for _, n := range nodes {
		if typ := typeOf(n); typ != nil && *typ != nil && (*typ).placement != anywhere {
			r.leaves = append(r.leaves, n)
		} else if inside := branchOf(n); inside != nil {
			r.collect(inside.schema.nodes)
		}
	}
}

func (r *leafrefResolver) resolve() {
	for _, n := range r.leaves {
		typ := typeOf(n)
		*typ = r.bind(*typ, n, false)
		r.progress[n] = 0
	}
	for _, n := range r.leaves {
		r.follow(n)
	}
	r.c.expansion = nil
}

// dataPlace returns what is around n in the tree that XPath sees: a data node, or
// the input, output or notification that n is directly in, or nil at the top level.
func dataPlace(n Node) Node {
	for n = n.Parent(); n != nil && n.sealedNode().inParentScope(); n = n.Parent() {
	}
	return n
}

// operationPart returns the input, output or notification that place is in, or
// nil.
func operationPart(place Node) Node {
	for ; place != nil; place = place.Parent() {
		switch place.Kind() {
		case KindInput, KindOutput, KindNotification:
			return place
		}
	}
	return nil
}

// bind returns t as the leaf n sees it, with a Target in each path. derived tells
// that n does not name the type itself, but gets it from a typedef.
func (r *leafrefResolver) bind(t *Type, n Node, derived bool) *Type {
	if t.placement == anywhere {
		return t
	}
	place := dataPlace(n)
	if t.placement == inModule {
		place = operationPart(place)
	}
	key := boundType{t, n.Module(), place}
	if bound := r.bound[key]; bound != nil {
		return bound
	}
	bound := *t
	switch {
	case t.derivedFrom != nil:
		bound.derivedFrom = r.bind(t.derivedFrom, n, true)
		bound.path = bound.derivedFrom.path
	case t.kind == BuiltinLeafRef:
		bound.path = r.bindPath(t.path, n, derived)
	default:
		bound.members = make([]*Type, len(t.members))
		for i, member := range t.members {
			bound.members[i] = r.bind(member, n, derived)
		}
	}
	r.bound[key] = &bound
	return &bound
}

func (r *leafrefResolver) bindPath(path *LeafrefPath, n Node, derived bool) *LeafrefPath {
	bound := *path
	bound.Steps = inNamespace(path.Steps, n.Namespace())
	r.c.paths[&bound] = r.c.paths[path]
	walk := pathWalk{leafrefResolver: r, origin: r.c.paths[path], path: &bound, leaf: n, derived: derived}
	bound.Target = walk.target()
	return &bound
}

// pathWalk follows one path for one leaf.
type pathWalk struct {
	*leafrefResolver
	origin
	path    *LeafrefPath
	leaf    Node
	derived bool
	at      Node // where the walk is, see dataPlace
}

// target returns nil if the path does not lead to a leaf or leaf-list, or not in
// the way that it says.
func (w *pathWalk) target() Node {
	w.at = w.leaf
	below := w.top
	if w.path.Absolute {
		w.at = nil
		below = &w.c.schema.data
	}
	for i, step := range w.path.Steps {
		if step.Parent {
			if w.at == nil {
				if !w.c.unused {
					w.reject("it leads above the top level")
				}
				return nil
			}
			w.at = w.parent()
			continue
		}
		next := w.child(step, below)
		if next == nil {
			if !w.isOpen(i) {
				w.reject(w.missing(step), w.removals(step)...)
			}
			return nil
		}
		w.at = next
		if !w.checkPredicates(step) {
			return nil
		}
	}
	switch w.at.(type) {
	case *Leaf, *LeafList:
	default:
		w.reject(fmt.Sprintf("%q is %s, not a leaf or leaf-list", w.at.Name(), kindOf(w.at)))
		return nil
	}
	return w.at
}

// parent returns the place around the current one. The parameters of an RPC or
// action are directly below it, without a step for the input or output (RFC 7950
// §6.4.1).
func (w *pathWalk) parent() Node {
	at := w.at
	if at.Kind() == KindInput || at.Kind() == KindOutput {
		at = at.Parent()
	}
	return dataPlace(at)
}

// child returns the node that step leads to, or nil. below has the nodes at the
// top level. Besides data nodes there is the RPC, action or notification that the
// leaf is part of, but no other one.
func (w *pathWalk) child(step LeafrefStep, below *children) Node {
	if w.at != nil {
		inside := branchOf(w.at)
		if inside == nil {
			return nil
		}
		below = &inside.data
	}
	if n := below.get(step.Namespace, step.Local); n != nil {
		return n
	}
	part := operationPart(dataPlace(w.leaf))
	if part == nil {
		return nil
	}
	operation := part
	if part.Kind() != KindNotification {
		operation = part.Parent()
	}
	if keyOf(operation) == (childKey{step.Namespace, step.Local}) && dataPlace(operation) == w.at {
		return part
	}
	return nil
}

// isOpen reports whether it is not certain that the path is wrong, although there
// is no node for step i: because of an error that is reported, or because an
// unused grouping can be meant for a place where there is one.
func (w *pathWalk) isOpen(i int) bool {
	owners := make([]*draft, i+1) // of the steps
	for j, step := range w.path.Steps[:i+1] {
		owners[j] = w.owner(step)
	}
	owner := owners[i]
	implemented := owner.conformance == ConformanceImplemented
	unprefixed := func(step LeafrefStep) bool { return step.Prefix == "" }
	switch {
	case !w.c.unused:
	case !w.path.Absolute && w.at == nil:
		return true
	case w.path.Absolute && (!implemented || slices.ContainsFunc(w.path.Steps[:i+1], unprefixed)):
		return true
	}
	if !implemented {
		return w.c.broken[owner.name]
	}
	for _, d := range owners {
		if d != nil && d.conformance == ConformanceImplemented && (d.lacksUnit || d.lacksNodes || w.c.broken[d.name]) {
			return true
		}
	}
	siblings := owner.top.schema.nodes
	if w.at != nil {
		inside := branchOf(w.at)
		if inside == nil {
			return false
		}
		siblings = inside.schema.nodes
	}
	return w.c.mayLackData(placeOf(w.at, owner.Module), siblings, w.path.Steps[i].Local)
}

// owner returns the module that the name in step belongs to, in the revision that
// is implemented if there is one. It is nil for "..".
func (w *pathWalk) owner(step LeafrefStep) *draft {
	if step.Parent {
		return nil
	}
	if step.Prefix == "" {
		return w.c.draftOf(w.leaf.Module())
	}
	d, _, _ := w.unit.resolve(step.Prefix + ":" + step.Local)
	return w.c.implemented(d)
}

// mayLackData is mayLack for the Data View: the node can also be missing in a
// choice among nodes, the children at p.
func (c *compiler) mayLackData(p place, nodes []Node, name string) bool {
	if c.mayLack(p, name) {
		return true
	}
	return slices.ContainsFunc(nodes, func(n Node) bool {
		return n.sealedNode().inParentScope() && c.mayLackData(placeOf(n, nil), branchOf(n).schema.nodes, name)
	})
}

// missing says that step leads nowhere.
func (w *pathWalk) missing(step LeafrefStep) string {
	owner := w.owner(step)
	name := owner.name + ":" + step.Local
	switch {
	case owner.conformance == ConformanceImportOnly:
		return fmt.Sprintf("module %q is not implemented, so there is no node %q", owner.name, name)
	case w.at == nil:
		return fmt.Sprintf("there is no node %q at the top level", name)
	}
	return fmt.Sprintf("%q has no child %q", w.at.Name(), name)
}

// removals returns the deviate statements that took the node that step names out
// of the tree.
func (w *pathWalk) removals(step LeafrefStep) []Location {
	var found []Location
	for _, r := range w.c.removedNodes {
		if keyOf(r.node) == (childKey{step.Namespace, step.Local}) && dataPlace(r.node) == w.at {
			found = append(found, r.by)
		}
	}
	return found
}

// checkPredicates reports the first predicate of step that does not compare a
// key of the list that the walk has reached, or one for the second time (RFC 7950
// §9.9.2).
func (w *pathWalk) checkPredicates(step LeafrefStep) bool {
	if len(step.Predicates) == 0 {
		return true
	}
	list, ok := w.at.(*List)
	if !ok {
		w.reject(fmt.Sprintf("%q cannot have a predicate, because it is %s", w.at.Name(), kindOf(w.at)))
		return false
	}
	compared := map[childKey]bool{}
	for _, predicate := range step.Predicates {
		key := childKey{predicate.KeyNamespace, predicate.KeyLocal}
		if !slices.ContainsFunc(list.keys, func(leaf *Leaf) bool { return keyOf(leaf) == key }) {
			if !w.c.lacksKeys(list) {
				w.reject(fmt.Sprintf("list %q has no key %q", list.name, predicate.KeyLocal))
			}
			return false
		}
		if compared[key] {
			w.reject(fmt.Sprintf("key %q of list %q is compared more than once", predicate.KeyLocal, list.name))
			return false
		}
		compared[key] = true
	}
	return true
}

// lacksKeys reports whether list has fewer keys than it should because of an
// error.
func (c *compiler) lacksKeys(list *List) bool {
	if st := c.property(list, "key").statement; st != nil {
		return len(list.keys) < len(strings.Fields(st.Arg))
	}
	return !list.keyless
}

// reject reports the path. An absolute path is wrong for the same reason
// wherever it is used, a relative one in each place on its own. related has other
// positions that explain the problem.
func (w *pathWalk) reject(problem string, related ...Location) {
	c := w.c
	d := diagnosticAt(CodeUnresolvedLeafref, Location(w.statement.ArgPos), w.statement.Keyword,
		fmt.Sprintf("leafref path %q has no target: %s", w.path.Raw, problem))
	if w.path.Absolute {
		key := badPath{w.statement, problem}
		if c.badPaths[key] {
			return
		}
		c.badPaths[key] = true
	}
	if w.derived {
		d.Related = []Location{w.leaf.Location()}
	}
	d.Related = append(d.Related, related...)
	d = c.about(w.leaf, d)
	c.expansion = w.leaf.sealedNode().expansion
	cause := c.expansion
	if !w.path.Absolute {
		var around *expansion
		if w.at != nil {
			around = w.at.sealedNode().expansion
		}
		cause = commonExpansion(c.expansion, around)
	}
	c.reportWithin(d, cause)
}

// badPath is a finding about an absolute path.
type badPath struct {
	statement *syntax.Statement
	problem   string
}

// references returns the leafrefs in t, a bound type, that have a target, one for
// each target.
func (r *leafrefResolver) references(t *Type) []reference {
	var found []reference
	targets := map[Node]bool{}
	visited := map[*Type]bool{}
	var visit func(*Type)
	visit = func(t *Type) {
		for t.derivedFrom != nil {
			t = t.derivedFrom
		}
		if t.placement == anywhere || visited[t] {
			return
		}
		visited[t] = true
		if t.kind == BuiltinLeafRef && t.path.Target != nil && !targets[t.path.Target] {
			targets[t.path.Target] = true
			found = append(found, reference{t.path, r.c.paths[t.path].statement})
		}
		for _, member := range t.members {
			visit(member)
		}
	}
	visit(t)
	return found
}

// follow completes the type of start after those of the leaves that it refers to,
// directly or through others. It reports each path that leads back to a leaf on
// the way to it. It uses an explicit stack so that long chains cannot exhaust the
// call stack.
func (r *leafrefResolver) follow(start Node) {
	type step struct {
		leaf       Node
		references []reference
		next       int // index of the next reference to follow
	}
	var path []step
	enter := func(n Node) {
		path = append(path, step{leaf: n, references: r.references(*typeOf(n))})
		r.progress[n] = len(path)
	}
	if index, pending := r.progress[start]; !pending || index != 0 {
		return
	}
	enter(start)
	for len(path) > 0 {
		current := &path[len(path)-1]
		if current.next == len(current.references) {
			r.settle(*typeOf(current.leaf))
			delete(r.progress, current.leaf)
			path = path[:len(path)-1]
			continue
		}
		target := current.references[current.next].path.Target
		current.next++
		index, pending := r.progress[target]
		switch {
		case !pending:
		case index == 0:
			enter(target)
		default:
			var others []reference
			cause := current.leaf.sealedNode().expansion
			for _, s := range path[index-1:] {
				others = append(others, s.references[s.next-1])
				cause = commonExpansion(cause, s.leaf.sealedNode().expansion)
			}
			r.rejectCycle(current.leaf, target, others, cause)
		}
	}
}

// rejectCycle reports the last of references, a path of closing that leads back
// to target. The others lead from there to closing.
func (r *leafrefResolver) rejectCycle(closing, target Node, references []reference, cause *expansion) {
	last := len(references) - 1
	st := references[last].statement
	d := diagnosticAt(CodeLeafrefCycle, Location(st.ArgPos), st.Keyword,
		fmt.Sprintf("the leafref of %q refers to itself, directly or through others", target.Name()))
	for _, other := range references[:min(last, maxCycleSteps)] {
		d.Related = append(d.Related, Location(other.statement.Pos))
	}
	r.c.expansion = closing.sealedNode().expansion
	r.c.reportWithin(r.c.about(closing, d), cause)
}

// settle computes the Effective Type of t, a bound type, whose targets have
// theirs. That of a leafref is the one of its target.
func (r *leafrefResolver) settle(t *Type) {
	if t.placement == anywhere || r.settled[t] {
		return
	}
	r.settled[t] = true
	if t.derivedFrom != nil {
		r.settle(t.derivedFrom)
	}
	for _, member := range t.members {
		r.settle(member)
	}
	t.merge()
	if t.kind == BuiltinLeafRef && t.path.Target != nil {
		if target := *typeOf(t.path.Target); target != nil { // nil after an error
			t.effective = target.effective
		}
	}
}
