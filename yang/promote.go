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
	"maps"
	"slices"
	"strings"

	"github.com/sdcio/yang-go/internal/syntax"
)

// promote implements the modules from search paths whose nodes an implemented
// module uses in an augment, a leafref path or a deviation (RFC 7950 §5.6.5), and
// those that they refer to in turn. Of several revisions it takes the newest.
//
// The revision of one module can change which references there are, so the search
// starts over until nothing changes. If the choices keep undoing each other, the
// last rounds only add to them, as in decisiveIncludes. No round depends on the
// order of the set.
func (c *compiler) promote() {
	if !slices.ContainsFunc(c.drafts, func(d *draft) bool { return d.source == sourceSearched }) {
		return
	}
	r := references{compiler: c, of: map[*draft]map[string]*draft{}}
	promoted := map[string]*draft{}
	for round := 0; ; round++ {
		next := r.reach(promoted)
		if round >= maxRevisionRounds {
			for _, d := range promoted {
				keepNewest(next, d)
			}
		}
		if maps.Equal(next, promoted) {
			break
		}
		promoted = next
	}
	for _, d := range promoted {
		d.conformance = ConformanceImplemented
	}
}

// keepNewest enters d in found, which has modules by name, unless a newer
// revision is there.
func keepNewest(found map[string]*draft, d *draft) {
	if other := found[d.name]; other == nil || d.revision > other.revision {
		found[d.name] = d
	}
}

// references finds the modules to promote whose nodes the statements of a module
// use. This is decided before there are nodes, because the nodes depend on it.
type references struct {
	*compiler
	of map[*draft]map[string]*draft // results of from

	// For the module whose references are being collected.
	found   map[string]*draft
	seen    map[placed]bool // the typedefs and groupings in pending, now or before
	pending []definition    // typedefs and groupings that are used
}

// reach returns the modules that the implemented ones refer to, directly or
// through each other, each in the newest revision referred to. It goes on from
// the revisions in promoted, or if it has none of a module, from those found.
func (r *references) reach(promoted map[string]*draft) map[string]*draft {
	var next []*draft
	for _, d := range r.drafts {
		if d.conformance == ConformanceImplemented {
			next = append(next, d)
		}
	}
	reached := map[string]*draft{}
	visited := map[*draft]bool{}
	for len(next) > 0 {
		for _, d := range next {
			for _, target := range r.from(d) {
				keepNewest(reached, target)
			}
		}
		next = nil
		for name, d := range reached {
			if chosen := promoted[name]; chosen != nil {
				d = chosen
			}
			if !visited[d] {
				visited[d] = true
				next = append(next, d)
			}
		}
	}
	return reached
}

// from returns the modules that can be promoted and that d refers to, also
// through the typedefs and groupings that its nodes use. Those that nothing uses
// do not count.
func (r *references) from(d *draft) map[string]*draft {
	if found, known := r.of[d]; known {
		return found
	}
	r.found, r.seen = map[string]*draft{}, map[placed]bool{}
	for _, u := range d.units {
		r.visit(u.file.root, u.scopes[u.file.root])
	}
	for len(r.pending) > 0 {
		def := r.pending[len(r.pending)-1]
		r.pending = r.pending[:len(r.pending)-1]
		r.visit(def.statement, def.scope)
	}
	r.of[d] = r.found
	return r.found
}

// isPromotable reports whether d is from a search path and the caller lists no
// revision of the module.
func (c *compiler) isPromotable(d *draft) bool {
	return d.source == sourceSearched && !slices.ContainsFunc(c.byName[d.name], func(other *draft) bool {
		return other.source == sourceListed
	})
}

// visit adds what the statements below st, which stands in s, refer to.
func (r *references) visit(st *syntax.Statement, s *scope) {
	if inner := s.unit.scopes[st]; inner != nil {
		s = inner
	}
	for _, sub := range st.Subs {
		switch {
		case sub.IsExtension():
			continue
		case sub.Keyword == "typedef" || sub.Keyword == "grouping":
			continue
		case sub.Keyword == "type":
			if td := s.typedef(sub.Arg); td != nil {
				r.use(td.definition)
			}
		case sub.Keyword == "uses":
			if g, _ := r.findGrouping(sub, s); g != nil {
				r.use(g.definition)
			}
		case sub.Keyword == "path":
			r.addPath(sub.Arg, s.unit)
		case (sub.Keyword == "augment" || sub.Keyword == "deviation") && strings.HasPrefix(sub.Arg, "/"):
			for _, step := range strings.Split(sub.Arg[1:], "/") {
				r.addName(step, s.unit)
			}
		}
		r.visit(sub, s)
	}
}

func (r *references) use(def definition) {
	if at := (placed{def.statement, def.scope.unit}); !r.seen[at] && !def.broken {
		r.seen[at] = true
		r.pending = append(r.pending, def)
	}
}

// addPath adds the modules that a leafref path in u names, also in predicates. A
// path that calls deref() is not followed.
func (r *references) addPath(path string, u *unit) {
	if strings.Contains(path, "deref(") {
		return
	}
	parser := pathParser{rest: path, namespace: func(name string) (string, bool) {
		r.addName(name, u)
		return "", true
	}}
	parser.steps()
}

// addName adds the module that a name in u belongs to. A name without a prefix is
// in the module of the node concerned, which is implemented already.
func (r *references) addName(name string, u *unit) {
	if !strings.Contains(name, ":") {
		return
	}
	if d, _, _ := u.resolve(name); d != nil && r.isPromotable(d) {
		keepNewest(r.found, d)
	}
}
