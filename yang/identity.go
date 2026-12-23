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
	"cmp"
	"iter"
	"slices"
)

// Identity is a named value for identityref types. It is immutable. If a schema
// has several revisions of a module, each has its own identities.
type Identity struct {
	name        string
	module      *Module
	bases       []*Identity
	derived     []*Identity // directly, in no particular order
	status      Status
	description string
	reference   string
	location    Location
	ifFeatures  []*IfFeatureExpr
	extensions  []*ExtensionInstance
}

func (id *Identity) Name() string { return id.name }

func (id *Identity) Module() *Module { return id.module }

// Bases returns the identities that the base statements name, in that order.
// YANG 1.0 allows at most one.
func (id *Identity) Bases() iter.Seq[*Identity] { return slices.Values(id.bases) }

// IsDerivedFrom reports whether base is one of the bases of id, directly or
// through others. An identity is not derived from itself.
func (id *Identity) IsDerivedFrom(base *Identity) bool {
	for len(id.bases) == 1 {
		id = id.bases[0]
		if id == base {
			return true
		}
	}
	if len(id.bases) == 0 {
		return false
	}
	// Different ways can lead to the same identity; it is followed only once.
	seen := map[*Identity]bool{}
	for pending := []*Identity{id}; len(pending) > 0; {
		last := len(pending) - 1
		next := pending[last]
		pending = pending[:last]
		for _, b := range next.bases {
			if b == base {
				return true
			}
			if !seen[b] {
				seen[b] = true
				pending = append(pending, b)
			}
		}
	}
	return false
}

// IsDerivedFromOrSelf is IsDerivedFrom, but also true if id is base.
func (id *Identity) IsDerivedFromOrSelf(base *Identity) bool {
	return id == base || id.IsDerivedFrom(base)
}

// derivedFromAll returns the identities that are derived from each of bases, in the
// order that Type.Identities states.
func derivedFromAll(bases []*Identity) []*Identity {
	if len(bases) == 0 {
		return nil
	}
	var found []*Identity
	seen := map[*Identity]bool{}
	for pending := []*Identity{bases[0]}; len(pending) > 0; {
		last := len(pending) - 1
		next := pending[last]
		pending = pending[:last]
		for _, id := range next.derived {
			if seen[id] {
				continue
			}
			seen[id] = true
			pending = append(pending, id)
			if !slices.ContainsFunc(bases[1:], func(base *Identity) bool { return !id.IsDerivedFrom(base) }) {
				found = append(found, id)
			}
		}
	}
	slices.SortFunc(found, func(a, b *Identity) int {
		return cmp.Or(
			cmp.Compare(a.module.name, b.module.name),
			cmp.Compare(a.module.revision, b.module.revision),
			cmp.Compare(a.name, b.name),
			// The set can have a revision twice.
			cmp.Compare(a.location.File, b.location.File),
			cmp.Compare(a.module.conformance, b.module.conformance),
		)
	})
	return found
}

// IfFeatures returns the conditions under which the identity exists.
func (id *Identity) IfFeatures() iter.Seq[*IfFeatureExpr] { return slices.Values(id.ifFeatures) }

func (id *Identity) Description() string { return id.description }
func (id *Identity) Reference() string   { return id.reference }
func (id *Identity) Status() Status      { return id.status }
func (id *Identity) Location() Location  { return id.location }

// Extensions returns the extensions written directly in the identity.
func (id *Identity) Extensions() iter.Seq[*ExtensionInstance] { return slices.Values(id.extensions) }
