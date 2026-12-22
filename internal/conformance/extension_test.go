//go:build conformance

package conformance

import (
	"iter"
	"runtime"
	"testing"

	"github.com/sdcio/yang-go/yang"
)

// TestSRLinuxExtensions checks that every extension in the usable modules has a
// definition and, with the source retained, that all written nodes have theirs.
func TestSRLinuxExtensions(t *testing.T) {
	set := usable(srlinux(t))
	schema, diags := yang.Compile(set, yang.CompileOptions{RetainAST: true})
	if schema == nil {
		t.Fatalf("no schema\n%s", inventory(diags))
	}
	counts := map[string]int{}
	count := func(where string, e *yang.ExtensionInstance) {
		counts[where]++
		if e.Def == nil {
			t.Errorf("%s:%d: %s has no definition", e.Location.File, e.Location.Line, e.Name)
		}
	}
	each := func(where string, all iter.Seq[*yang.ExtensionInstance]) {
		for e := range all {
			count(where, e)
		}
	}
	for n := range nodes(schema.SchemaChildren()) {
		each("node", n.Extensions())
		for _, e := range n.Provenance().Extensions {
			count("provenance", e.Instance)
		}
		for must := range n.Must() {
			for _, e := range must.Extensions {
				count("must", e)
			}
		}
		if typed, ok := n.(interface{ Type() *yang.Type }); ok {
			each("type of a node", typed.Type().Extensions())
		}
		if st := n.Statement(); st != nil && st.Location != n.Location() {
			t.Errorf("%s: statement at %+v, node at %+v", n.SchemaPath(), st.Location, n.Location())
		}
		switch cs, isCase := n.(*yang.Case); {
		case n.Kind() == yang.KindInput || n.Kind() == yang.KindOutput: // these need not be written
		case (n.Statement() == nil) != (isCase && cs.Implicit()):
			t.Errorf("%s: Statement() = %v", n.SchemaPath(), n.Statement())
		}
	}
	for m := range schema.Modules() {
		each("module", m.Extensions())
		for id := range m.Identities() {
			each("identity", id.Extensions())
		}
		for f := range m.Features() {
			each("feature", f.Extensions())
		}
		for td := range m.Typedefs() {
			each("typedef", td.Extensions())
			each("type of a typedef", td.Type().Extensions())
		}
	}
	t.Logf("extensions by place, each node counted: %v", counts)
}

// BenchmarkSRLinuxRetainAST is BenchmarkSRLinux with the source retained.
func BenchmarkSRLinuxRetainAST(b *testing.B) {
	set := usable(srlinux(b))
	var schema *yang.Schema
	before := liveHeap()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if schema, _ = yang.Compile(set, yang.CompileOptions{RetainAST: true}); schema == nil {
			b.Fatal("no schema")
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(liveHeap()-before)/1e6, "live-MB")
	runtime.KeepAlive(schema)
}
