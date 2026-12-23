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
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/sdcio/yang-go/internal/syntax"
)

// AppliedDeviation is a deviation statement that changed a node.
type AppliedDeviation struct {
	Module   *Module // that states the deviation
	Location Location
}

// deviationRecord is what deviations did to a node that is still there.
type deviationRecord struct {
	applied      []AppliedDeviation
	notSupported bool
}

// deviated returns the record of n, which it creates if there is none.
func (n *node) deviated() *deviationRecord {
	if n.deviation == nil {
		n.deviation = &deviationRecord{}
	}
	return n.deviation
}

// DeviatedNotSupported walks up because a node inside one that is not supported
// is not supported either.
func (n *node) DeviatedNotSupported() bool {
	for {
		if n.deviation != nil && n.deviation.notSupported {
			return true
		}
		if n.parent == nil {
			return false
		}
		n = n.parent.sealedNode()
	}
}

// deviationTarget is what the deviations of one node leave open until all of them
// are applied.
type deviationTarget struct {
	notSupported []*syntax.Statement // the deviate statements
	typeDeleted  *syntax.Statement   // the type statement in a deviate delete that no other type followed
}

// deviations is the state of applyDeviations.
type deviations struct {
	*compiler
	roots   children
	targets map[Node]*deviationTarget
	order   []Node          // the keys of targets in the order of their first deviation
	lost    map[string]bool // the targets of augments that are not applied, as canonical paths
	unclear bool            // a deviation whose target is not known is left out because of an error
}

// applyDeviations changes the nodes that the deviations of implemented modules
// name. They are applied in the order of module names, and within a module in that
// of its statements, which does not depend on the order of the set. The nodes that
// are not supported go last, so that other deviations still find what is in them.
func (c *compiler) applyDeviations() {
	c.expansion = nil
	d := &deviations{compiler: c, targets: map[Node]*deviationTarget{}}
	units := c.deviatingUnits()
	if len(units) == 0 {
		return
	}
	d.roots = newChildren(c.implementedNodes())
	for _, u := range units {
		d.enter(u)
		d.forgetBroken()
	}
	for _, u := range units {
		d.enter(u)
		for _, st := range u.file.root.Subs {
			if st.Keyword == "deviation" {
				d.apply(st)
			}
		}
	}
	for _, n := range d.order {
		d.complete(n, d.targets[n])
	}
	c.scope = nil
}

// deviatingUnits returns the files with deviations to apply. It reports modules
// that are listed, have some and are not implemented, unless another revision is:
// a server that deviates from a module implements the one that says so (RFC 8525
// §4).
func (c *compiler) deviatingUnits() []*unit {
	var units []*unit
	for _, d := range slices.SortedStableFunc(slices.Values(c.drafts), func(a, b *draft) int { return cmp.Compare(a.name, b.name) }) {
		if d.conformance == ConformanceImplemented {
			for _, u := range d.units {
				if u.file.root.Sub("deviation") != nil || u.mayLack(u.file.root, "deviation") {
					units = append(units, u)
				}
			}
			continue
		}
		if d.source != sourceListed || c.implemented(d) != d {
			continue
		}
		for _, u := range d.units {
			if st := u.file.root.Sub("deviation"); st != nil {
				c.rejectStatement(st, fmt.Sprintf("module %q has deviations and must be an implemented module, not an import-only one", d.name))
				break
			}
		}
	}
	return units
}

func (d *deviations) enter(u *unit) {
	d.module, d.unit, d.scope = u.draft.Module, u, u.scopes[u.file.root]
}

// deviatable names the kinds of node that have each property. An input, output or
// notification has must statements, and a leaf-list has defaults, only in YANG 1.1.
var deviatable = map[string][]NodeKind{
	"config":       {KindContainer, KindList, KindLeaf, KindLeafList, KindChoice, KindAnyData, KindAnyXML},
	"default":      {KindLeaf, KindLeafList, KindChoice},
	"mandatory":    {KindLeaf, KindChoice, KindAnyData, KindAnyXML},
	"max-elements": {KindList, KindLeafList},
	"min-elements": {KindList, KindLeafList},
	"must": {KindContainer, KindList, KindLeaf, KindLeafList, KindAnyData, KindAnyXML,
		KindInput, KindOutput, KindNotification},
	"type":   {KindLeaf, KindLeafList},
	"unique": {KindList},
	"units":  {KindLeaf, KindLeafList},
}

func (d *deviations) hasProperty(n Node, keyword string) bool {
	if d.unit.file.version == syntax.Version1 {
		switch n.Kind() {
		case KindInput, KindOutput, KindNotification:
			return false
		case KindLeafList:
			if keyword == "default" {
				return false
			}
		}
	}
	return slices.Contains(deviatable[keyword], n.Kind())
}

// forgetBroken leaves open the properties that deviations with errors in the
// current unit can change, so that what depends on them is not reported.
func (d *deviations) forgetBroken() {
	root := d.unit.file.root
	forget := func(path string, keywords []string) {
		if target, _ := d.find(root, path); target != nil {
			for _, keyword := range keywords {
				d.forgetProperty(target, keyword)
			}
		}
	}
	all := slices.Collect(maps.Keys(deviatable))
	if d.unit.mayLack(root, "deviation") {
		paths, unnamed := root.Missing("deviation")
		d.unclear = d.unclear || unnamed || slices.Contains(paths, "deviation")
		for _, path := range paths {
			switch {
			case !strings.HasPrefix(path, "/"): // not that of a deviation
			case d.unit.declaresPrefixes(path):
				forget(path, all)
			default:
				d.unclear = true
			}
		}
	}
	for _, st := range root.Subs {
		switch {
		case st.Keyword != "deviation":
		case !d.unit.declaresPrefixes(st.Arg):
			d.unclear = true
		case st.MayLack("deviate"):
			forget(st.Arg, all)
		default:
			for _, deviate := range st.Subs {
				if deviate.Keyword == "deviate" && deviate.Incomplete() {
					forget(st.Arg, slices.DeleteFunc(slices.Clone(all), func(keyword string) bool { return !deviate.MayLack(keyword) }))
				}
			}
		}
	}
}

// find is findDescendant for path, which is absolute, in the current unit. at is
// the deviation or, for one that is left out, the statement around it.
func (d *deviations) find(at *syntax.Statement, path string) (n Node, known bool) {
	return d.findDescendant(origin{statement: at, unit: d.unit}, d.module, nil, &d.roots, path[1:])
}

// apply applies the deviation statement st, except for what complete does.
func (d *deviations) apply(st *syntax.Statement) {
	for _, step := range strings.Split(st.Arg[1:], "/") {
		if _, _, ok := d.resolve(d.unit, st, step); !ok {
			return // reported now or with the import
		}
	}
	n, known := d.find(st, st.Arg)
	if n == nil {
		d.rejectTarget(st, known)
		return
	}
	target := d.targets[n]
	if target == nil {
		target = &deviationTarget{}
		d.targets[n] = target
		d.order = append(d.order, n)
	}
	record := n.sealedNode().deviated()
	record.applied = append(record.applied, AppliedDeviation{d.module, Location(st.Pos)})
	for _, deviate := range st.Subs {
		switch {
		case deviate.Keyword != "deviate":
		case deviate.Arg == "not-supported":
			target.notSupported = append(target.notSupported, deviate)
		default:
			d.deviate(deviate, n, target)
		}
	}
}

// rejectTarget reports the deviation st, whose target does not exist. known is false
// if the reason can be another error. PolicyStrict keeps UnknownChildName, so that
// lowering UnappliedDeviation does not hide a wrong path there.
func (d *deviations) rejectTarget(st *syntax.Statement, known bool) {
	never := d.neverImplemented(d.unit, st.Arg) != nil
	if !never {
		mayExist := !known || d.pathMayLackNodes(d.unit, st.Arg) && !d.namesImportOnly(d.unit, st.Arg)
		if mayExist || d.inUnappliedAugment(st.Arg) {
			return
		}
	}
	code := CodeUnknownChildName
	if never || d.policy.Mode == PolicyTolerant {
		code = CodeUnappliedDeviation
	}
	d.rejectLink(code, st, d.noNode(d.unit, st.Arg)+": "+d.missingStep(st))
}

// missingStep describes the first step in the path of st that leads nowhere. A node
// that an augment adds belongs to another module than those around it, so a prefix is
// easily wrong. The modules that have a node of that name there are named, too.
func (d *deviations) missingStep(st *syntax.Statement) string {
	path, at := "", &d.roots
	for _, step := range strings.Split(st.Arg[1:], "/") {
		path += "/" + step
		if n, _ := d.find(st, path); n != nil {
			at = &children{}
			if inside := branchOf(n); inside != nil {
				at = &inside.schema
			}
			continue
		}
		message := fmt.Sprintf("the step %q is not found", step)
		name := step[strings.Index(step, ":")+1:]
		var others []string
		for _, n := range at.byName(name) {
			others = append(others, strconv.Quote(n.Module().name))
		}
		switch slices.Sort(others); len(others) {
		case 0:
			return message
		case 1:
			return fmt.Sprintf("%s, but module %s has a node %q there", message, others[0], name)
		default:
			return fmt.Sprintf("%s, but modules %s have a node %q there", message, strings.Join(others, " and "), name)
		}
	}
	return "" // not reached: the path leads nowhere
}

// inUnappliedAugment reports whether path leads into the nodes of an augment that
// is not applied, which is reported.
func (d *deviations) inUnappliedAugment(path string) bool {
	if d.lost == nil {
		d.lost = map[string]bool{}
		for _, a := range d.augments {
			if a.statement != nil && a.target == nil {
				d.lost[a.unit.canonicalPath(a.path)] = true
			}
		}
	}
	path = d.unit.canonicalPath(path)
	for end := strings.LastIndexByte(path, '/'); end > 0; end = strings.LastIndexByte(path[:end], '/') {
		if d.lost[path[:end]] {
			return true
		}
	}
	return false
}

// canonicalPath replaces the prefixes in path, which u declares, by the names of
// the modules.
func (u *unit) canonicalPath(path string) string {
	var b strings.Builder
	for _, step := range strings.Split(path[1:], "/") {
		b.WriteByte('/')
		if d, local, _ := u.resolve(step); d != nil {
			b.WriteString(d.name + ":" + local)
		} else {
			b.WriteString(step)
		}
	}
	return b.String()
}

// deviate applies the deviate statement st, which adds, replaces or deletes
// properties of n.
func (d *deviations) deviate(st *syntax.Statement, n Node, target *deviationTarget) {
	seen := map[string]bool{}
	for _, sub := range st.Subs {
		if deviatable[sub.Keyword] == nil {
			continue // see deviateExtensions
		}
		if !d.hasProperty(n, sub.Keyword) {
			d.report(d.about(n, diagnosticAt(CodeSyntaxError, Location(sub.Pos), sub.Keyword,
				fmt.Sprintf("statement %q cannot apply to %q, which is %s in YANG %s", sub.Keyword, n.Name(), kindOf(n), d.unit.file.version))))
			continue
		}
		d.deviating[sub] = true
		first := !seen[sub.Keyword]
		seen[sub.Keyword] = true
		switch st.Arg {
		case "add":
			d.addProperty(sub, n, target)
		case "replace":
			d.replaceProperty(sub, n, target, first)
		case "delete":
			d.deleteProperty(sub, n, target)
		}
	}
	d.deviateExtensions(st, n)
}

// addProperty adds sub to n, which must not have that property unless it can
// have several of it.
func (d *deviations) addProperty(sub *syntax.Statement, n Node, target *deviationTarget) {
	if !isMultiple(n, sub.Keyword) && len(d.valuesOf(n, sub.Keyword)) > 0 {
		d.rejectProperty(sub, n, fmt.Sprintf("%q already has a %q statement, which only a replace can change", n.Name(), sub.Keyword))
		return
	}
	d.set(sub, n, target)
}

// replaceProperty replaces all statements of n with the keyword of sub. The
// following ones of the same deviate statement, for which first is false, add to
// it.
func (d *deviations) replaceProperty(sub *syntax.Statement, n Node, target *deviationTarget, first bool) {
	if first {
		if len(d.valuesOf(n, sub.Keyword)) == 0 && !hasImplicitValue(sub.Keyword) {
			d.rejectProperty(sub, n, fmt.Sprintf("%q has no %q statement to replace", n.Name(), sub.Keyword))
			if sub.Keyword == "type" {
				target.typeDeleted = nil // that it has no type is reported now
			}
			return
		}
		d.clear(n, sub.Keyword)
	}
	d.set(sub, n, target)
}

// deleteProperty removes the statement of n that has the keyword and argument of
// sub. The only default or units is removed even if its argument is another one.
func (d *deviations) deleteProperty(sub *syntax.Statement, n Node, target *deviationTarget) {
	values, value := d.valuesOf(n, sub.Keyword), d.valueOf(sub)
	switch {
	case slices.Contains(values, value):
	case len(values) == 1 && (sub.Keyword == "default" || sub.Keyword == "units"):
		if d.unclear || d.isUnknown(n, sub.Keyword) {
			return
		}
		value = values[0]
		d.rejectPropertyAs(CodeDeviateDeleteMismatch, sub, n, fmt.Sprintf("%q has \"%s %.100s\", not \"%s %.100s\", to delete",
			n.Name(), sub.Keyword, value, sub.Keyword, sub.Arg))
	default:
		d.rejectProperty(sub, n, fmt.Sprintf("%q has no statement \"%s %.100s\" to delete", n.Name(), sub.Keyword, sub.Arg))
		return
	}
	switch sub.Keyword {
	case "must", "unique":
		for _, own := range d.statementsOf(n, sub.Keyword) {
			if own.statement.Arg == sub.Arg {
				d.removeStatement(n, own.statement)
				break
			}
		}
	case "default":
		if ll, ok := n.(*LeafList); ok {
			i := slices.Index(ll.defaults, value)
			d.removeDefault(ll, i)
			ll.defaults = slices.Delete(slices.Clone(ll.defaults), i, i+1)
			return
		}
		d.clear(n, sub.Keyword)
	case "type":
		d.clear(n, sub.Keyword)
		target.typeDeleted = sub
	default:
		d.clear(n, sub.Keyword)
	}
}

// isMultiple reports whether n can have several statements with keyword.
func isMultiple(n Node, keyword string) bool {
	return keyword == "must" || keyword == "unique" || keyword == "default" && n.Kind() == KindLeafList
}

// hasImplicitValue reports whether every node has the property, written or not.
func hasImplicitValue(keyword string) bool {
	switch keyword {
	case "config", "mandatory", "min-elements", "max-elements":
		return true
	}
	return false
}

// rejectProperty reports sub, which does not suit the properties of n, unless an
// error can be the reason.
func (d *deviations) rejectProperty(sub *syntax.Statement, n Node, message string) {
	d.rejectPropertyAs(CodeSyntaxError, sub, n, message)
}

func (d *deviations) rejectPropertyAs(code DiagnosticCode, sub *syntax.Statement, n Node, message string) {
	if d.unclear || d.isUnknown(n, sub.Keyword) {
		return
	}
	diag := diagnosticAt(code, Location(sub.Pos), sub.Keyword, message)
	diag.Related = []Location{n.Location()}
	d.report(d.about(n, diag))
}

// isUnknown reports whether an error leaves open which statements with keyword n
// has.
func (c *compiler) isUnknown(n Node, keyword string) bool {
	if changed, ok := c.refined[nodeName{n, keyword}]; ok && changed.statement == nil && changed.unit == nil {
		return true
	}
	written := c.origins[n].statement
	return written != nil && written.MayLack(keyword)
}

// valueOf returns the argument of st, a statement of the current unit, in a form
// that can be compared with the results of valuesOf.
func (d *deviations) valueOf(st *syntax.Statement) string {
	if st.Keyword == "type" {
		return d.unit.typeNamed(st.Arg)
	}
	return st.Arg
}

// typeNamed returns name with its prefix replaced by the module that it means.
func (u *unit) typeNamed(name string) string {
	if builtinTypes[name] != 0 {
		return name
	}
	if d, local, _ := u.resolve(name); d != nil {
		return d.name + ":" + local
	}
	return name
}

// valuesOf returns the arguments of the statements with keyword that n has now. A
// default or units that only a typedef has are not a property of the node.
func (d *deviations) valuesOf(n Node, keyword string) []string {
	var values []string
	switch keyword {
	case "must", "unique":
		for _, own := range d.statementsOf(n, keyword) {
			values = append(values, own.statement.Arg)
		}
		return values
	case "default":
		switch n := n.(type) {
		case *Leaf:
			if n.hasDefault {
				values = append(values, n.defaultValue)
			}
			return values
		case *LeafList:
			return n.defaults
		}
	}
	// The other properties of a node occur at most once.
	if property := d.property(n, keyword); property.statement != nil {
		if keyword == "type" {
			return []string{property.unit.typeNamed(property.statement.Arg)}
		}
		return []string{property.statement.Arg}
	}
	return nil
}

func (d *deviations) removeStatement(n Node, st *syntax.Statement) {
	if d.removed[n] == nil {
		d.removed[n] = map[*syntax.Statement]bool{}
	}
	d.removed[n][st] = true
}

// clear removes all statements with keyword from n.
func (d *deviations) clear(n Node, keyword string) {
	if keyword == "must" || keyword == "unique" {
		for _, own := range d.statementsOf(n, keyword) {
			d.removeStatement(n, own.statement)
		}
		return
	}
	if d.isUnknown(n, keyword) {
		return // it stays unknown
	}
	d.refined[nodeName{n, keyword}] = origin{unit: d.unit}
	switch keyword {
	case "default":
		switch n := n.(type) {
		case *Leaf:
			n.defaultValue, n.hasDefault = "", false
		case *LeafList:
			n.defaults = nil
			d.defaults[n] = nil
		}
	case "units":
		setUnits(n, "", false)
	case "type":
		setType(n, nil)
	case "mandatory":
		setMandatory(n, false)
	case "min-elements":
		entriesOf(n).min = 0
	case "max-elements":
		e := entriesOf(n)
		e.max, e.bounded = 0, false
	}
}

// set gives n the property that sub states, beside those it has if it can have
// several.
func (d *deviations) set(sub *syntax.Statement, n Node, target *deviationTarget) {
	stated := origin{statement: sub, unit: d.unit}
	switch sub.Keyword {
	case "must", "unique":
		d.added[n] = append(d.added[n], stated)
		return
	case "default":
		switch n := n.(type) {
		case *Leaf:
			n.defaultValue, n.hasDefault = sub.Arg, true
		case *LeafList:
			n.defaults = append(n.defaults, sub.Arg)
			d.addDefault(n, stated, false)
		}
	case "units":
		setUnits(n, sub.Arg, true)
	case "type":
		setType(n, d.buildType(sub, d.scope))
		target.typeDeleted = nil
	case "mandatory":
		setMandatory(n, sub.Arg == "true")
	case "min-elements":
		entriesOf(n).min = d.parseLimit(sub)
	case "max-elements":
		e := entriesOf(n)
		e.max, e.bounded = d.parseMaximum(sub)
	}
	if !d.isUnknown(n, sub.Keyword) {
		d.refined[nodeName{n, sub.Keyword}] = stated
	}
}

func setUnits(n Node, units string, has bool) {
	switch n := n.(type) {
	case *Leaf:
		n.units, n.hasUnits = units, has
	case *LeafList:
		n.units, n.hasUnits = units, has
	}
}

func setType(n Node, typ *Type) {
	switch n := n.(type) {
	case *Leaf:
		n.typ = typ
	case *LeafList:
		n.typ = typ
	}
}

func setMandatory(n Node, mandatory bool) {
	switch n := n.(type) {
	case *Leaf:
		n.mandatory = mandatory
	case *Choice:
		n.mandatory = mandatory
	case *AnyData:
		n.mandatory = mandatory
	case *AnyXML:
		n.mandatory = mandatory
	}
}

// complete does to n what can only be done after all deviations.
func (d *deviations) complete(n Node, target *deviationTarget) {
	if st := target.typeDeleted; st != nil && len(target.notSupported) == 0 && !d.unclear && !d.isUnknown(n, "type") {
		diag := diagnosticAt(CodeSyntaxError, Location(st.Pos), st.Keyword, fmt.Sprintf("the deviations leave %q without a type", n.Name()))
		diag.Related = []Location{n.Location()}
		d.report(d.about(n, diag))
	}
	if len(target.notSupported) == 0 {
		return
	}
	whole := n
	if cs, ok := n.Parent().(*Case); ok && cs.implicit {
		whole = cs // it stands for nothing but n
	}
	if d.policy.Mode != PolicyTolerant {
		d.remove(whole, Location(target.notSupported[0].Pos))
		return
	}
	whole.sealedNode().deviated().notSupported = true
	n.sealedNode().deviated().notSupported = true
	for _, st := range target.notSupported {
		diag := diagnosticAt(CodeDeviateNotSupportedRetained, Location(st.Pos), st.Keyword,
			fmt.Sprintf("node %q is not supported, but stays in the schema", n.SchemaPath()))
		diag.Related = []Location{n.Location()}
		d.report(d.about(n, diag))
	}
}

// removedNode is a node that a deviation took out of the tree.
type removedNode struct {
	node Node
	by   Location // of the deviate statement
}

// remove takes n out of the tree, because of the deviate statement by. An input or
// output always exists, so it only becomes empty.
func (d *deviations) remove(n Node, by Location) {
	d.removedNodes = append(d.removedNodes, removedNode{n, by})
	if n.Kind() == KindInput || n.Kind() == KindOutput {
		inside := &branchOf(n).schema
		for _, child := range inside.nodes {
			child.sealedNode().deviated().notSupported = true
		}
		*inside = children{}
		delete(d.origins, n)
		delete(d.added, n)
		n.sealedNode().setExtensions(nil)
		return
	}
	n.sealedNode().deviated().notSupported = true
	siblings := &d.draftOf(n.Module()).top.schema
	if n.Parent() != nil {
		siblings = &branchOf(n.Parent()).schema
	}
	*siblings = children{nodes: slices.DeleteFunc(siblings.nodes, func(other Node) bool { return other == n })}
}

// isAround reports whether n is inside or is the node around.
func isAround(around, n Node) bool {
	for ; n != nil; n = n.Parent() {
		if n == around {
			return true
		}
	}
	return false
}

// removalsOnPath returns the deviate statements that took nodes below n out of the
// tree whose names are in path. They explain why path leads nowhere.
func (c *compiler) removalsOnPath(n Node, path string) []Location {
	var found []Location
	for _, r := range c.removedNodes {
		if r.node != n && isAround(n, r.node) && slices.ContainsFunc(strings.Split(path, "/"), func(step string) bool {
			return step[strings.Index(step, ":")+1:] == r.node.Name()
		}) {
			found = append(found, r.by)
		}
	}
	return found
}
