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
	"fmt"

	"github.com/sdcio/yang-go/internal/syntax"
)

// identity is an identity statement under compilation.
type identity struct {
	statement *syntax.Statement
	unit      *unit
	bases     []link[*identity]
	ambiguous bool // its name is defined twice in the module
	circular  bool // a circle leads back to it, which is reported
	state     identityState
	compiled  *Identity
	step      int // index in the path that is searched, while in progress
}

// identityState is the progress of the search for circles.
type identityState uint8

const (
	identityPending identityState = iota
	identityInProgress
	identityDone
)

// resolveIdentities compiles the identities of all modules and connects them
// with their bases. An identity whose base is wrong can still be referred to.
func (c *compiler) resolveIdentities() {
	var all []*identity
	for _, d := range c.drafts {
		all = append(all, c.collectIdentities(d)...)
	}
	for _, id := range all {
		for _, st := range id.statement.Subs {
			if st.Keyword != "base" {
				continue
			}
			if base := c.findIdentity(st, id.unit); base != nil {
				id.bases = append(id.bases, link[*identity]{st, base})
				id.compiled.bases = append(id.compiled.bases, base.compiled)
				base.compiled.derived = append(base.compiled.derived, id.compiled)
			}
		}
	}
	for _, id := range all {
		c.checkIdentityCycles(id)
	}
}

// collectIdentities returns the identities of d, which can only stand at the top
// level of a file. All files of a module share one set of names.
func (c *compiler) collectIdentities(d *draft) []*identity {
	var found []*identity
	d.identities = map[string]*identity{}
	for _, u := range d.units {
		for _, st := range u.file.root.Subs {
			if st.Keyword != "identity" {
				continue
			}
			id := &identity{statement: st, unit: u, compiled: &Identity{
				name:        st.Arg,
				module:      d.Module,
				status:      statuses[argument(st, "status")],
				description: argument(st, "description"),
				reference:   argument(st, "reference"),
				location:    Location(st.Pos),
				ifFeatures:  c.buildIfFeatures(st, u),
				extensions:  c.extensionsIn(st, u),
			}}
			found = append(found, id)
			d.Module.identities = append(d.Module.identities, id.compiled)
			if first := d.identities[st.Arg]; first != nil {
				c.rejectLink(CodeSyntaxError, st, fmt.Sprintf("identity %q is already defined", st.Arg), first.statement)
				first.ambiguous = true
				continue
			}
			d.identities[st.Arg] = id
		}
	}
	return found
}

// findIdentity returns the identity that the base statement st of u names. It
// returns nil if there is none or its meaning is not clear, which is reported
// here or was when the cause was found.
func (c *compiler) findIdentity(st *syntax.Statement, u *unit) *identity {
	d, name, ok := c.resolve(u, st, st.Arg)
	if !ok {
		return nil
	}
	id := d.identities[name]
	switch {
	case id == nil:
		if !d.lacksUnit && !d.mayDefine("identity", name) {
			c.rejectLink(CodeUnknownIdentity, st, fmt.Sprintf("identity %q is not defined", st.Arg))
		}
		return nil
	case id.ambiguous:
		return nil
	case d == u.draft && !u.sees(id.unit):
		owner := id.unit.file
		if u.mayLackView(owner, "identity", name) {
			return nil
		}
		c.rejectLink(CodeUnknownIdentity, st, u.invisible("identity", st.Arg, owner), id.statement)
		return nil
	}
	return id
}

// invisible returns the message for a definition in owner, another file of the
// module of u, that u cannot use in YANG 1.0.
func (u *unit) invisible(kind, name string, owner *sourceFile) string {
	if !owner.isSubmodule() {
		return fmt.Sprintf("%s %q is defined in module %.100q, whose definitions a YANG 1 submodule cannot use", kind, name, owner.name)
	}
	return fmt.Sprintf("%s %q is defined in submodule %.100q, which %s %.100q does not include",
		kind, name, owner.name, u.file.root.Keyword, u.file.name)
}

// checkIdentityCycles reports each base statement, reached from start and not
// checked before, that leads back to an identity on the way to it. It uses an
// explicit stack so that long chains cannot exhaust the call stack.
func (c *compiler) checkIdentityCycles(start *identity) {
	type step struct {
		identity  *identity
		reference *syntax.Statement // the base statement that led here; nil for start
		next      int               // index of the next base to follow
	}
	if start.state != identityPending {
		return
	}
	start.state = identityInProgress
	path := []step{{identity: start}}
	for len(path) > 0 {
		current := &path[len(path)-1]
		if current.next == len(current.identity.bases) {
			current.identity.state = identityDone
			path = path[:len(path)-1]
			continue
		}
		base := current.identity.bases[current.next]
		current.next++
		switch base.target.state {
		case identityPending:
			base.target.state, base.target.step = identityInProgress, len(path)
			path = append(path, step{identity: base.target, reference: base.statement})
		case identityInProgress:
			base.target.circular = true
			var others []*syntax.Statement
			steps := path[base.target.step+1:]
			for _, step := range steps[:min(len(steps), maxCycleSteps)] {
				others = append(others, step.reference)
			}
			c.rejectLink(CodeIdentityCycle, base.statement,
				fmt.Sprintf("identity %q is derived from itself, directly or through others", base.target.statement.Arg), others...)
		}
	}
}
