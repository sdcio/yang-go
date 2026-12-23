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
	"slices"
	"strings"

	"github.com/sdcio/yang-go/internal/syntax"
)

// promote implements the modules from search paths whose nodes an implemented
// module uses in an augment, a leafref path or a deviation (RFC 7950 §5.6.5). A
// module that is promoted can refer to others, so this goes on until there is
// none left. The modules of each round are found before any of them changes, so
// that the result does not depend on the order of the set.
func (c *compiler) promote() {
	if !slices.ContainsFunc(c.drafts, func(d *draft) bool { return d.source == sourceSearched }) {
		return
	}
	r := references{seen: map[placed]bool{}}
	var next []*draft
	for _, d := range c.drafts {
		if d.conformance == ConformanceImplemented {
			next = append(next, d)
		}
	}
	for len(next) > 0 {
		r.newest = map[string]*draft{}
		for _, d := range next {
			for _, u := range d.units {
				r.collect(c, u)
			}
		}
		next = nil
		for _, d := range r.newest {
			if c.isPromotable(d) {
				d.conformance = ConformanceImplemented
				next = append(next, d)
			}
		}
	}
}

// isPromotable reports whether d can be promoted: it is from a search path, the
// caller lists no revision of the module, and none is implemented.
func (c *compiler) isPromotable(d *draft) bool {
	return d.source == sourceSearched && !slices.ContainsFunc(c.byName[d.name], func(other *draft) bool {
		return other.source == sourceListed || other.conformance == ConformanceImplemented
	})
}

// references finds the modules whose nodes the statements of a module use. This
// is decided before there are nodes, because the nodes depend on it.
type references struct {
	newest  map[string]*draft // the modules found, by name
	seen    map[placed]bool   // the typedefs and groupings in pending, now or before
	pending []definition      // typedefs and groupings that are used
}

// collect adds what u refers to, also through the typedefs and groupings that its
// nodes use. Those that nothing uses do not count.
func (r *references) collect(c *compiler, u *unit) {
	r.visit(c, u.file.root, u.scopes[u.file.root])
	for len(r.pending) > 0 {
		def := r.pending[len(r.pending)-1]
		r.pending = r.pending[:len(r.pending)-1]
		r.visit(c, def.statement, def.scope)
	}
}

// visit adds what the statements below st, which stands in s, refer to.
func (r *references) visit(c *compiler, st *syntax.Statement, s *scope) {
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
			if g, _ := c.findGrouping(sub, s); g != nil {
				r.use(g.definition)
			}
		case sub.Keyword == "path":
			r.addPath(sub.Arg, s.unit)
		case (sub.Keyword == "augment" || sub.Keyword == "deviation") && strings.HasPrefix(sub.Arg, "/"):
			for _, step := range strings.Split(sub.Arg[1:], "/") {
				r.addName(step, s.unit)
			}
		}
		r.visit(c, sub, s)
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
	if d, _, _ := u.resolve(name); d != nil && d.source == sourceSearched {
		if found := r.newest[d.name]; found == nil || d.revision > found.revision {
			r.newest[d.name] = d
		}
	}
}
