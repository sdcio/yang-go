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
	"os"
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/sdcio/yang-go/yang"
)

// searchSet returns the Schema Set that implements all modules in dirs, which are
// parts of .models, and finds what they import in search.
func searchSet(tb testing.TB, dirs []string, search ...string) yang.SchemaSet {
	tb.Helper()
	set := yang.SchemaSet{FS: os.DirFS(modelsDir), SearchPaths: search}
	for _, dir := range dirs {
		found, err := yang.DiscoverSchemaSet(os.DirFS(modelsDir+dir), yang.ConformanceImplemented)
		if err != nil || len(found.Modules) == 0 {
			tb.Fatalf("no models in %s: %v; fetch them with scripts/fetch-models.sh", dir, err)
		}
		for _, input := range found.Modules {
			input.Path = path.Join(dir, input.Path)
			set.Modules = append(set.Modules, input)
		}
	}
	return set
}

func srlinuxNative(tb testing.TB) yang.SchemaSet {
	return searchSet(tb, []string{"srlinux/srl_nokia/models"}, "srlinux/ietf", "srlinux/openconfig")
}

// searched returns the modules that are not listed in set, by conformance. They
// follow the listed ones, none of which can be missing in a schema.
func searched(set yang.SchemaSet, schema *yang.Schema) map[yang.Conformance][]string {
	found := map[yang.Conformance][]string{}
	for _, m := range slices.Collect(schema.Modules())[len(set.Modules):] {
		found[m.Conformance()] = append(found[m.Conformance()], m.Name())
	}
	return found
}

// TestSearchSRLinuxNative compiles the native models alone, with the others only
// in search paths, in two orders.
func TestSearchSRLinuxNative(t *testing.T) {
	for _, policy := range policies {
		t.Run(policy.name, func(t *testing.T) {
			set := srlinuxNative(t)
			schema, diags := yang.Compile(set, options(policy.mode))
			if schema == nil {
				t.Fatalf("no schema\n%s", inventory(diags))
			}
			found := searched(set, schema)
			t.Logf("%d modules listed; found import-only: %v; found implemented: %v", len(set.Modules),
				found[yang.ConformanceImportOnly], found[yang.ConformanceImplemented])
			want := result(t, "", set, schema, diags)

			slices.Reverse(set.Modules)
			slices.Reverse(set.SearchPaths)
			schema, diags = yang.Compile(set, options(policy.mode))
			if got := result(t, "", set, schema, diags); string(got) != string(want) {
				t.Errorf("the reverse order gives\n%s\nwant\n%s", got, want)
			}
		})
	}
}

// checkPromoted compiles set and compares the modules that it finds and implements
// with want.
func checkPromoted(t *testing.T, set yang.SchemaSet, want ...string) {
	t.Helper()
	schema := mustCompile(t, set, options(yang.PolicyTolerant))
	found := searched(set, schema)
	t.Logf("found import-only: %v", found[yang.ConformanceImportOnly])
	if got := found[yang.ConformanceImplemented]; !slices.Equal(got, want) {
		t.Errorf("found and implemented: %v, want %v", got, want)
	}
}

// The augments of arista-rpc-netconf need ietf-netconf, which Arista ships in the
// directory YangModels.
func TestSearchArista(t *testing.T) {
	set := searchSet(t, []string{"eos/experimental", "eos/openconfig", "eos/release"}, "eos/YangModels", "standard/ietf/RFC", "standard/iana")
	set.Modules = slices.DeleteFunc(set.Modules, func(input yang.ModuleInput) bool {
		return eos.excluded(strings.TrimPrefix(input.Path, "eos/"))
	})
	checkPromoted(t, set, "ietf-netconf")
}

// The OpenConfig models use only an identity of ietf-interfaces.
func TestSearchSRLinuxOpenConfig(t *testing.T) {
	checkPromoted(t, searchSet(t, []string{"srlinux/openconfig"}, "srlinux"))
}

// The files about tools are often left out. Nothing may depend on their nodes.
func TestSearchSRLinuxWithoutTools(t *testing.T) {
	set := srlinuxNative(t)
	for _, input := range set.Modules {
		if strings.Contains(input.Path, "tools") {
			set.NeverImplemented = append(set.NeverImplemented, input.Path)
		}
	}
	schema, diags := yang.Compile(set, options(yang.PolicyTolerant))
	if schema == nil {
		t.Fatalf("no schema\n%s", inventory(diags))
	}
	var used []string
	for m := range schema.Modules() {
		if m.Conformance() == yang.ConformanceImportOnly {
			used = append(used, m.Name())
		} else if strings.Contains(m.Name(), "tools") {
			t.Errorf("%s is implemented", m.Name())
		}
	}
	t.Logf("%d files left out; import-only: %v\n%s", len(set.NeverImplemented), used, inventory(diags))
}

// BenchmarkSearchSRLinuxNative measures the compilation of the native models with
// the others in search paths.
func BenchmarkSearchSRLinuxNative(b *testing.B) {
	set := srlinuxNative(b)
	for range b.N {
		mustCompile(b, set, options(yang.PolicyTolerant))
	}
}
