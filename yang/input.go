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
	"io/fs"
	"path"
	"slices"

	"github.com/sdcio/yang-go/internal/syntax"
)

// Conformance states whether a module contributes nodes to the schema.
type Conformance uint8

const (
	ConformanceImplemented Conformance = iota
	ConformanceImportOnly              // supplies definitions but no nodes
)

// ModuleInput selects one module file of a SchemaSet.
type ModuleInput struct {
	Path        string // path within SchemaSet.FS
	Conformance Conformance
}

// SchemaSet is the complete input of one compilation. Without SearchPaths
// and NeverImplemented only the listed modules are compiled, and an import never
// adds one.
//
// Submodules need no entry: they are looked up in FS by their file names, and if
// that fails by the content of the other .yang files. Listing one gives it
// precedence over unlisted files; its Conformance has no meaning, because it has
// that of its module.
type SchemaSet struct {
	FS      fs.FS
	Modules []ModuleInput

	// SearchPaths has directories within FS. A module that is imported and not
	// listed is looked up in them and the directories below, in the same way as a
	// submodule. This also holds for what it imports itself. An import without a
	// revision gets the newest one there; the order of the directories has no
	// meaning. What cannot be read counts as empty. Links to directories below a
	// search path are not followed, because they can lead in circles.
	//
	// The modules found are import-only, except those whose nodes an implemented
	// module uses in an augment, a leafref path or a deviation. These are
	// implemented too, unless the set lists another revision.
	// Module.Conformance tells which.
	//
	// With search paths, submodules are looked up only there and in the directories
	// of the listed files, and not in all of FS. One in the directory of its module
	// comes before newer ones elsewhere.
	SearchPaths []string

	// NeverImplemented has files within FS that are not part of the model, but that
	// an import or include may use if neither a listed file nor another one in
	// SearchPaths fits. They need not be in a search path. Such a module is always
	// import-only: what refers to its nodes is not applied, and neither are its own
	// deviations. An entry of Modules for one of these files has no effect.
	NeverImplemented []string
}

// normalized returns set with clean search paths and without the modules that are
// never implemented.
func (set SchemaSet) normalized() SchemaSet {
	cleaned := func(paths []string) []string {
		paths = slices.Clone(paths)
		for i, p := range paths {
			paths[i] = path.Clean(p)
		}
		return paths
	}
	set.SearchPaths, set.NeverImplemented = cleaned(set.SearchPaths), cleaned(set.NeverImplemented)
	if len(set.NeverImplemented) > 0 {
		never := map[string]bool{}
		for _, p := range set.NeverImplemented {
			never[p] = true
		}
		set.Modules = slices.DeleteFunc(slices.Clone(set.Modules), func(input ModuleInput) bool { return never[input.Path] })
	}
	return set
}

// hasUnlistedModules reports whether imports can add modules to set.
func (set SchemaSet) hasUnlistedModules() bool {
	return len(set.SearchPaths) > 0 || len(set.NeverImplemented) > 0
}

// DiscoverSchemaSet returns the set of all modules in the .yang files of fsys,
// in lexical order of their paths, each with the given conformance. Submodules
// are not listed. A file that is neither is listed, so that Compile reports it.
//
// Every revision of a module is listed. With ConformanceImplemented, Compile
// reports all but the newest unless the caller changes their conformance.
func DiscoverSchemaSet(fsys fs.FS, defaultConformance Conformance) (SchemaSet, error) {
	set := SchemaSet{FS: fsys}
	paths, err := yangFiles(fsys, ".", func(err error) error { return err })
	if err != nil {
		return SchemaSet{}, err
	}
	for _, path := range paths {
		src, err := readFile(fsys, path)
		if err != nil {
			return SchemaSet{}, err
		}
		if keyword, _ := syntax.Header(src); keyword != "submodule" {
			set.Modules = append(set.Modules, ModuleInput{Path: path, Conformance: defaultConformance})
		}
	}
	return set, nil
}

// PolicyMode selects how deviations from the YANG RFCs are treated.
type PolicyMode uint8

const (
	PolicyStrict   PolicyMode = iota // RFC rules
	PolicyTolerant                   // preset for vendor models; known quirks are warnings
)

// RuleAction sets the severity of one diagnostic code.
type RuleAction uint8

const (
	RuleDefault RuleAction = iota // as the mode says
	RuleForceError
	RuleForceWarning
	RuleForceInfo
)

// CompilePolicy governs which findings prevent a schema.
//
// Overrides take precedence over Mode. A lowered error is recovered from in the
// same way as under PolicyTolerant. Codes that are errors in both modes cannot
// be lowered, because the structure of the schema would have to be guessed; an
// override of such a code has no effect.
type CompilePolicy struct {
	Mode      PolicyMode
	Overrides map[DiagnosticCode]RuleAction
}

// CompileOptions configures Compile. The zero value is strict.
type CompileOptions struct {
	Policy CompilePolicy

	// RetainAST keeps the source statements, which Node.Statement and
	// Module.Statements return. The schema then takes about twice the memory.
	RetainAST bool
}
