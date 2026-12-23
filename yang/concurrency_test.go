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

package yang_test

import (
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/sdcio/yang-go/yang"
)

// One schema and several views of it are read by many goroutines at once. Only
// the race detector shows most of the possible faults.
func TestConcurrentReads(t *testing.T) {
	var wide strings.Builder
	for i := range 40 {
		fmt.Fprintf(&wide, "leaf n%d { if-feature %s; type string; } ", i, []string{"f", "g"}[i%2])
	}
	set := oneModule("1.1", `feature f; feature g; extension e { argument a; }
identity base; identity derived { base base; if-feature f; }
typedef t { type enumeration { enum one { if-feature f; } enum two; } }
grouping g { m:e "group"; leaf x { type t; m:e "leaf"; } }
container wide { `+wide.String()+`}
list l { key k; unique u; leaf k { type leafref { path "/m:target"; } } leaf u { type string { pattern "a+"; length "1..5"; } must "../m:k"; } uses g; }
leaf target { type identityref { base base; } }
choice c { case a { leaf in-a { when "/m:target"; type union { type int8 { range "1..5"; } type t; } } } container in-b; }
rpc r { input { leaf i { type t; } } } notification n { leaf j { type string; } }`)
	schema := set.compileRetaining(t, yang.PolicyStrict)

	views := []*yang.View{schema.View(only("m:f")), schema.View(only("m:g")), schema.View(everything{})}
	want := [][]string{readAll(schema, views[0]), readAll(schema, views[1]), readAll(schema, views[2])}
	if len(want[0]) == 0 || reflect.DeepEqual(want[0], want[1]) {
		t.Fatalf("views see %v and %v", want[0], want[1])
	}
	var running sync.WaitGroup
	for i := range 16 {
		running.Add(1)
		go func() {
			defer running.Done()
			for range 5 {
				if got := readAll(schema, views[i%3]); !reflect.DeepEqual(got, want[i%3]) {
					t.Errorf("view %d reads %v, want %v", i%3, got, want[i%3])
				}
				if got := readAll(schema, schema.View(only("m:g"))); !reflect.DeepEqual(got, want[1]) {
					t.Errorf("a view of its own reads %v, want %v", got, want[1])
				}
			}
		}()
	}
	running.Wait()
}

// readAll calls every method without arguments of everything it can reach from
// schema, and looks up all nodes by path and name. It returns what view shows.
func readAll(schema *yang.Schema, view *yang.View) []string {
	r := reader{seen: map[any]bool{}}
	r.read(reflect.ValueOf(schema))
	kinds := map[reflect.Type]bool{}
	for object := range r.seen {
		kinds[reflect.TypeOf(object)] = true
	}
	seen := []string{fmt.Sprint(len(r.seen), " objects of ", len(kinds), " types")}
	for object := range r.seen {
		switch object := object.(type) {
		case yang.Node:
			if found, err := schema.FindSchemaPath(object.SchemaPath()); err != nil || found != object {
				seen = append(seen, "lost "+object.SchemaPath())
			}
			if path := object.DataPath(); path != "" {
				_, _ = view.FindDataPath(path)
			}
			_ = view.IsEnabled(object)
		case *yang.EnumValue:
			_ = view.IsEnumEnabled(object)
		case *yang.Identity:
			_ = view.IsIdentityEnabled(object)
		}
	}
	var walk func(parent yang.BranchNode)
	walk = func(parent yang.BranchNode) {
		for n := range view.DataChildren(parent) {
			seen = append(seen, n.SchemaPath())
			if view.DataChild(parent, n.Namespace(), n.Name()) != n || len(view.DataChildrenByName(parent, n.Name())) != 1 {
				seen = append(seen, "not found by name")
			}
			if branch, ok := n.(yang.BranchNode); ok {
				walk(branch)
			}
		}
	}
	walk(nil)
	return seen
}

// A reader follows pointers, methods without arguments and iterators of the
// packages of this module.
type reader struct{ seen map[any]bool }

func (r reader) read(v reflect.Value) {
	switch v.Kind() {
	case reflect.Interface:
		if !v.IsNil() {
			r.read(v.Elem())
		}
	case reflect.Slice:
		for i := range v.Len() {
			r.read(v.Index(i))
		}
	case reflect.Func: // an iterator with one value
		if typ := v.Type(); typ.NumIn() == 1 && typ.NumOut() == 0 && typ.In(0).Kind() == reflect.Func && !v.IsNil() {
			v.Call([]reflect.Value{reflect.MakeFunc(typ.In(0), func(args []reflect.Value) []reflect.Value {
				for _, arg := range args {
					r.read(arg)
				}
				return []reflect.Value{reflect.ValueOf(true)}
			})})
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				r.read(v.Field(i))
			}
		}
	case reflect.Pointer:
		if v.IsNil() || !strings.HasPrefix(v.Type().Elem().PkgPath(), "github.com/sdcio/yang-go/") || r.seen[v.Interface()] {
			return
		}
		r.seen[v.Interface()] = true
		for i := range v.NumMethod() {
			if method := v.Method(i); method.Type().NumIn() == 0 {
				for _, result := range method.Call(nil) {
					r.read(result)
				}
			}
		}
		r.read(v.Elem())
	}
}
