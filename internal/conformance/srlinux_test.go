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

//go:build conformance

// Package conformance compiles external model sets, which
// scripts/fetch-models.sh fetches. It is built only with the conformance tag.
package conformance

import (
	"cmp"
	"fmt"
	"iter"
	"maps"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/sdcio/yang-go/yang"
)

var policies = []struct {
	name string
	mode yang.PolicyMode
}{
	{"Strict", yang.PolicyStrict},
	{"Tolerant", yang.PolicyTolerant},
}

// srlinuxOptions accepts under both policies that ietf-snmp includes a revision
// that is not shipped. It would leave no schema under Strict.
func srlinuxOptions(mode yang.PolicyMode) yang.CompileOptions {
	o := options(mode)
	o.Policy.Overrides = map[yang.DiagnosticCode]yang.RuleAction{yang.CodeIncludeRevisionMismatch: yang.RuleForceWarning}
	return o
}

// TestSRLinuxTree compiles the models, which must give a schema, and
// checks that every node is found by its own paths and every leafref has a target.
func TestSRLinuxTree(t *testing.T) {
	for _, m := range []modelSet{srlinux, srlinux2510} {
		t.Run(m.name, func(t *testing.T) { checkSRLinuxTree(t, m) })
	}
}

func checkSRLinuxTree(t *testing.T, m modelSet) {
	set := m.load(t)
	for _, policy := range policies {
		if m.name == srlinux2510.name && policy.mode == yang.PolicyStrict {
			continue // it has errors that only Tolerant accepts
		}
		t.Run(policy.name, func(t *testing.T) {
			schema := mustCompile(t, set, srlinuxOptions(policy.mode))
			kinds := map[yang.NodeKind]int{}
			total, whens, musts, leafrefs := 0, 0, 0, 0
			for n := range nodes(schema.SchemaChildren()) {
				kinds[n.Kind()]++
				total++
				for when := range n.When() {
					whens++
					if when.Expr == nil {
						t.Errorf("%s has a when without an expression", n.SchemaPath())
					}
				}
				for must := range n.Must() {
					musts++
					if must.Expr == nil {
						t.Errorf("%s has a must without an expression", n.SchemaPath())
					}
				}
				if found, err := schema.FindSchemaPath(n.SchemaPath()); err != nil || found != n {
					t.Errorf("schema path %s finds %v, %v", n.SchemaPath(), found, err)
				}
				if path := n.DataPath(); path != "" {
					if found, err := schema.FindDataPath(path); err != nil || found != n {
						t.Errorf("data path %s finds %v, %v", path, found, err)
					}
				}
				if path := leafrefPath(n); path != nil {
					leafrefs++
					target, ok := path.Target.(interface{ ReferencedBy() iter.Seq[yang.Node] })
					if !ok || !slices.Contains(slices.Collect(target.ReferencedBy()), n) {
						t.Errorf("%s: leafref %q leads to %v, which does not refer back", n.SchemaPath(), path.Raw, path.Target)
					}
				}
			}
			t.Logf("%d modules, %d nodes, by kind %v, %d leafrefs, %d when and %d must expressions", len(set.Modules), total, kinds, leafrefs, whens, musts)
		})
	}
}

// leafrefPath returns nil if n does not have a leafref type.
func leafrefPath(n yang.Node) *yang.LeafrefPath {
	if typed, ok := n.(interface{ Type() *yang.Type }); ok {
		return typed.Type().LeafrefPath()
	}
	return nil
}

// BenchmarkSRLinux measures the compilation, reading the files included. live-MB is what the schema keeps on the heap after garbage
// collection, in units of 10^6 bytes.
func BenchmarkSRLinux(b *testing.B) {
	set := srlinux.load(b)
	for _, policy := range policies {
		b.Run(policy.name, func(b *testing.B) {
			var schema *yang.Schema
			before := liveHeap()
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				schema = mustCompile(b, set, srlinuxOptions(policy.mode))
			}
			b.StopTimer()
			b.ReportMetric(float64(liveHeap()-before)/1e6, "live-MB")
			runtime.KeepAlive(schema)
		})
	}
}

func mustCompile(tb testing.TB, set yang.SchemaSet, options yang.CompileOptions) *yang.Schema {
	tb.Helper()
	schema, diags := yang.Compile(set, options)
	if schema == nil {
		tb.Fatalf("no schema\n%s", inventory(slices.DeleteFunc(diags, func(d yang.Diagnostic) bool { return !isError(d) })))
	}
	return schema
}

// liveHeap returns the bytes in use after garbage collection. The second
// collection frees what the first one only took out of the pools.
func liveHeap() int64 {
	runtime.GC()
	runtime.GC()
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	return int64(stats.HeapAlloc)
}

func isError(d yang.Diagnostic) bool { return d.Severity == yang.SeverityError }

// inventory lists diags by severity, the worst first, and code. It gives all
// errors but only the first of the others.
func inventory(diags []yang.Diagnostic) string {
	type class struct {
		severity yang.Severity
		code     yang.DiagnosticCode
	}
	byClass := map[class][]yang.Diagnostic{}
	for _, d := range diags {
		byClass[class{d.Severity, d.Code}] = append(byClass[class{d.Severity, d.Code}], d)
	}
	names := map[yang.Severity]string{yang.SeverityError: "error", yang.SeverityWarning: "warning", yang.SeverityInfo: "info"}
	var out strings.Builder
	for _, k := range slices.SortedFunc(maps.Keys(byClass), func(a, b class) int {
		return cmp.Or(cmp.Compare(b.severity, a.severity), cmp.Compare(a.code, b.code))
	}) {
		found := byClass[k]
		fmt.Fprintf(&out, "%s %s: %d\n", names[k.severity], k.code, len(found))
		if k.severity != yang.SeverityError {
			found = found[:1]
		}
		for _, d := range found {
			fmt.Fprintf(&out, "    %s:%d:%d: %s\n", d.Location.File, d.Location.Line, d.Location.Column, d.Message)
		}
	}
	return out.String()
}

// operation is what RPCs and actions have in common.
type operation interface {
	Input() *yang.Input
	Output() *yang.Output
}

// nodes returns the given nodes and all below them.
func nodes(top iter.Seq[yang.Node]) iter.Seq[yang.Node] {
	return func(yield func(yang.Node) bool) {
		var walk func(iter.Seq[yang.Node]) bool
		walk = func(level iter.Seq[yang.Node]) bool {
			for n := range level {
				if !yield(n) {
					return false
				}
				inside := []yang.Node{n}
				if op, ok := n.(operation); ok { // an RPC or action is not a BranchNode
					inside = []yang.Node{op.Input(), op.Output()}
					if !yield(inside[0]) || !yield(inside[1]) {
						return false
					}
				}
				for _, parent := range inside {
					if branch, ok := parent.(yang.BranchNode); ok && !walk(branch.SchemaChildren()) {
						return false
					}
				}
			}
			return true
		}
		walk(top)
	}
}
