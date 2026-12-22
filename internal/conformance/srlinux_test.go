//go:build conformance

// Package conformance compiles external model sets, which
// scripts/fetch-models.sh fetches. It is built only with the conformance tag.
package conformance

import (
	"cmp"
	"fmt"
	"iter"
	"maps"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/sdcio/yang-go/yang"
)

// TestSRLinux compiles the set as it is shipped. What needs a schema leaves out
// the modules in unusable and makes those in superseded import-only.
var (
	// unusable has the modules that no policy can compile because of a fault in
	// the models, by path, with the reason.
	unusable = map[string]string{
		"ietf/ietf-snmp.yang": "includes a revision of ietf-snmp-community that is not shipped",
	}
	// superseded has the modules that the set also has in a newer revision.
	superseded = []string{
		"ietf/ietf-datastores@2017-08-17.yang",
		"ietf/ietf-yang-library@2016-06-21.yang",
		"ietf/ietf-yang-library@2017-08-17.yang",
	}
)

var policies = []struct {
	name string
	mode yang.PolicyMode
}{
	{"Strict", yang.PolicyStrict},
	{"Tolerant", yang.PolicyTolerant},
}

// srlinux returns the SR Linux models with all modules implemented. The
// variable SRLINUX_MODELS names another directory to take them from.
func srlinux(tb testing.TB) yang.SchemaSet {
	tb.Helper()
	dir := cmp.Or(os.Getenv("SRLINUX_MODELS"), "../../.models/srlinux")
	set, err := yang.DiscoverSchemaSet(os.DirFS(dir), yang.ConformanceImplemented)
	if err != nil {
		tb.Fatalf("no models in %s: %v; fetch them with scripts/fetch-models.sh", dir, err)
	}
	if len(set.Modules) == 0 {
		tb.Fatalf("no modules in %s", dir)
	}
	return set
}

// usable returns the part of set that compiles under both policies.
func usable(set yang.SchemaSet) yang.SchemaSet {
	set.Modules = slices.DeleteFunc(slices.Clone(set.Modules), func(m yang.ModuleInput) bool {
		return unusable[m.Path] != ""
	})
	for i, m := range set.Modules {
		if slices.Contains(superseded, m.Path) {
			set.Modules[i].Conformance = yang.ConformanceImportOnly
		}
	}
	return set
}

// TestSRLinux lists what is reported for the whole set. Findings do not fail it,
// because the compiler is not complete.
func TestSRLinux(t *testing.T) {
	set := srlinux(t)
	for _, policy := range policies {
		t.Run(policy.name, func(t *testing.T) {
			schema, diags := yang.Compile(set, yang.CompileOptions{Policy: yang.CompilePolicy{Mode: policy.mode}})
			t.Logf("%d modules, %d diagnostics\n%s", len(set.Modules), len(diags), inventory(diags))
			if failed := slices.ContainsFunc(diags, isError); failed != (schema == nil) {
				t.Errorf("schema = %v with errors = %v", schema, failed)
			}
		})
	}
}

// TestSRLinuxTree compiles the usable modules, which must give a schema, and
// checks that every node is found by its own paths and every leafref has a target.
func TestSRLinuxTree(t *testing.T) {
	set := usable(srlinux(t))
	for _, policy := range policies {
		t.Run(policy.name, func(t *testing.T) {
			schema := mustCompile(t, set, policy.mode)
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

// BenchmarkSRLinux measures the compilation of the usable modules, reading the
// files included. live-MB is what the schema keeps on the heap after garbage
// collection, in units of 10^6 bytes.
func BenchmarkSRLinux(b *testing.B) {
	set := usable(srlinux(b))
	for _, policy := range policies {
		b.Run(policy.name, func(b *testing.B) {
			var schema *yang.Schema
			before := liveHeap()
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				schema = mustCompile(b, set, policy.mode)
			}
			b.StopTimer()
			b.ReportMetric(float64(liveHeap()-before)/1e6, "live-MB")
			runtime.KeepAlive(schema)
		})
	}
}

func mustCompile(tb testing.TB, set yang.SchemaSet, mode yang.PolicyMode) *yang.Schema {
	tb.Helper()
	schema, diags := yang.Compile(set, yang.CompileOptions{Policy: yang.CompilePolicy{Mode: mode}})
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
