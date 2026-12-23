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

package conformance

import (
	"iter"
	"runtime"
	"testing"

	"github.com/sdcio/yang-go/yang"
)

// TestSRLinuxExtensions checks that every extension in the SR Linux models has a
// definition and, with the source retained, that all written nodes have theirs.
func TestSRLinuxExtensions(t *testing.T) {
	set := srlinux.load(t)
	schema, diags := yang.Compile(set, retainingOptions())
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

func retainingOptions() yang.CompileOptions {
	o := srlinuxOptions(yang.PolicyStrict)
	o.RetainAST = true
	return o
}

// BenchmarkSRLinuxRetainAST is BenchmarkSRLinux with the source retained.
func BenchmarkSRLinuxRetainAST(b *testing.B) {
	set := srlinux.load(b)
	var schema *yang.Schema
	before := liveHeap()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if schema, _ = yang.Compile(set, retainingOptions()); schema == nil {
			b.Fatal("no schema")
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(liveHeap()-before)/1e6, "live-MB")
	runtime.KeepAlive(schema)
}
