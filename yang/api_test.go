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
	"cmp"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
)

// The API document lists exactly what the packages export, with the same types.
func TestAPIDocument(t *testing.T) {
	document, err := os.ReadFile("../docs/api.md")
	if err != nil {
		t.Fatal(err)
	}
	const path = "github.com/sdcio/yang-go/yang"
	documented := map[string]map[string]string{"yang": {}, "xpath": {}}
	name := ""
	for i, part := range strings.Split(string(document), "```") {
		code, isGo := strings.CutPrefix(part, "go\n")
		if i%2 == 0 || !isGo {
			continue
		}
		if rest, named := strings.CutPrefix(strings.TrimSpace(code), "package "); named {
			name = strings.Fields(rest)[0]
		} else {
			code = "package " + name + "\n" + code
		}
		if err := documentedAPI(code, documented[name]); err != nil {
			t.Fatalf("Go block %d: %v", i/2+1, err)
		}
	}
	load := importer.ForCompiler(token.NewFileSet(), "source", nil)
	for name, importPath := range map[string]string{"yang": path, "xpath": path + "/xpath"} {
		pkg, err := load.Import(importPath)
		if err != nil {
			t.Fatal(err)
		}
		exported := exportedAPI(pkg)
		for _, key := range slices.Sorted(maps.Keys(exported)) {
			if got, ok := documented[name][key]; !ok {
				t.Errorf("%s: %s %s is not in the document", name, key, exported[key])
			} else if got != exported[key] {
				t.Errorf("%s: %s is %s, but %s in the document", name, key, exported[key], got)
			}
		}
		for _, key := range slices.Sorted(maps.Keys(documented[name])) {
			if _, ok := exported[key]; !ok {
				t.Errorf("%s: %s is only in the document", name, key)
			}
		}
	}
}

// exportedAPI describes what pkg exports by name: the signatures of functions and
// methods, the types of fields and the kinds of types and constants. The methods of
// Node and BranchNode are not repeated for the types that have them.
func exportedAPI(pkg *types.Package) map[string]string {
	api := map[string]string{}
	qualifier := func(other *types.Package) string {
		if other == pkg {
			return ""
		}
		return other.Name()
	}
	text := func(typ types.Type) string { return types.TypeString(typ, qualifier) }
	signature := func(sig *types.Signature) string {
		list := func(tuple *types.Tuple) string {
			var parts []string
			for i := range tuple.Len() {
				parts = append(parts, text(tuple.At(i).Type()))
			}
			return strings.Join(parts, ", ")
		}
		return "(" + list(sig.Params()) + ") (" + list(sig.Results()) + ")"
	}
	common := map[string]bool{}
	for _, name := range []string{"Node", "BranchNode"} {
		if obj := pkg.Scope().Lookup(name); obj != nil {
			methods := obj.Type().Underlying().(*types.Interface)
			for i := range methods.NumMethods() {
				common[methods.Method(i).Name()] = true
			}
		}
	}
	for _, name := range pkg.Scope().Names() {
		obj := pkg.Scope().Lookup(name)
		if !obj.Exported() {
			continue
		}
		switch obj := obj.(type) {
		case *types.Func:
			api[name] = signature(obj.Type().(*types.Signature))
		case *types.Const:
			api[name] = "const"
		case *types.Var:
			api[name] = "var " + text(obj.Type())
		case *types.TypeName:
			switch under := obj.Type().Underlying().(type) {
			case *types.Struct:
				api[name] = "struct"
				for i := range under.NumFields() {
					if f := under.Field(i); f.Exported() {
						api[name+"."+f.Name()] = text(f.Type())
					}
				}
			case *types.Interface:
				api[name] = "interface"
				for i := range under.NumMethods() {
					if m := under.Method(i); m.Exported() {
						api[name+"."+m.Name()] = signature(m.Type().(*types.Signature))
					}
				}
				continue
			default:
				api[name] = text(under)
			}
			methods := types.NewMethodSet(types.NewPointer(obj.Type()))
			isNode := methods.Lookup(pkg, "sealedNode") != nil
			for i := range methods.Len() {
				if m := methods.At(i).Obj(); m.Exported() && !(isNode && common[m.Name()]) {
					api[name+"."+m.Name()] = signature(m.Type().(*types.Signature))
				}
			}
		}
	}
	return api
}

// documentedAPI adds what code declares to api, described like exportedAPI does.
func documentedAPI(code string, api map[string]string) error {
	file, err := parser.ParseFile(token.NewFileSet(), "", code, parser.SkipObjectResolution)
	if err != nil {
		return err
	}
	signature := func(typ *ast.FuncType) string {
		list := func(fields *ast.FieldList) string {
			var parts []string
			if fields != nil {
				for _, f := range fields.List {
					for range max(1, len(f.Names)) {
						parts = append(parts, types.ExprString(f.Type))
					}
				}
			}
			return strings.Join(parts, ", ")
		}
		return "(" + list(typ.Params) + ") (" + list(typ.Results) + ")"
	}
	var failure error
	add := func(name, description string) {
		if api[name] != "" {
			failure = cmp.Or(failure, fmt.Errorf("%s is there twice", name))
		}
		api[name] = description
	}
	for _, decl := range file.Decls {
		if f, isFunc := decl.(*ast.FuncDecl); isFunc {
			name := f.Name.Name
			if f.Recv != nil {
				receiver := f.Recv.List[0].Type
				if star, isPointer := receiver.(*ast.StarExpr); isPointer {
					receiver = star.X
				}
				name = types.ExprString(receiver) + "." + name
			}
			add(name, signature(f.Type))
			continue
		}
		for _, spec := range decl.(*ast.GenDecl).Specs {
			switch spec := spec.(type) {
			case *ast.ValueSpec:
				for _, name := range spec.Names {
					if name.IsExported() {
						add(name.Name, "const")
					}
				}
			case *ast.TypeSpec:
				name := spec.Name.Name
				fields := &ast.FieldList{}
				switch typ := spec.Type.(type) {
				case *ast.StructType:
					add(name, "struct")
					fields = typ.Fields
				case *ast.InterfaceType:
					add(name, "interface")
					fields = typ.Methods
				default:
					add(name, types.ExprString(typ))
				}
				for _, f := range fields.List {
					for _, n := range f.Names {
						if !n.IsExported() {
							continue
						}
						if method, isMethod := f.Type.(*ast.FuncType); isMethod {
							add(name+"."+n.Name, signature(method))
						} else {
							add(name+"."+n.Name, types.ExprString(f.Type))
						}
					}
					if len(f.Names) == 0 && types.ExprString(f.Type) == "Node" { // BranchNode
						for key, description := range api {
							if method, ok := strings.CutPrefix(key, "Node."); ok {
								defer add(name+"."+method, description)
							}
						}
					}
				}
			}
		}
	}
	return failure
}
