package yang

import (
	"github.com/sdcio/yang-go/internal/syntax"
)

// typeName is what a type statement refers to.
type typeName struct {
	kind    BuiltinKind
	typedef *Typedef // nil for a builtin type
}

// buildType compiles the type statement typ, which stands in s. It returns nil
// if the type, or one that it depends on, has errors. All are reported by then,
// so callers just leave out what needs the type.
func (c *compiler) buildType(typ *syntax.Statement, s *scope) *Type {
	name := typeName{kind: builtinTypes[typ.Arg]}
	if name.kind == 0 {
		td := c.findTypedef(typ, s)
		if td == nil {
			return nil
		}
		name.typedef = c.compileTypedef(td, typ)
		if name.typedef == nil {
			return nil
		}
		name.kind = name.typedef.typ.kind
	}
	if t := c.plainTypes[name]; t != nil && len(typ.Subs) == 0 {
		return t
	}

	t := &Type{kind: name.kind, typedef: name.typedef}
	if t.typedef != nil {
		t.derivedFrom = t.typedef.typ
	}
	if !c.restrict(t, typ, s) {
		return nil
	}
	t.merge()
	if len(typ.Subs) == 0 {
		c.plainTypes[name] = t
	}
	return t
}

// restrict adds what the substatements of typ say to t. It returns false after
// reporting an error.
func (c *compiler) restrict(t *Type, typ *syntax.Statement, s *scope) bool {
	ok := true
	for _, sub := range typ.Subs {
		if sub.Keyword == "type" {
			member := c.buildType(sub, s)
			t.members = append(t.members, member)
			ok = ok && member != nil
		}
	}
	return ok
}

// merge computes the Effective Type of t from that of the level below.
func (t *Type) merge() {
	if t.derivedFrom == nil {
		t.effective = t
		return
	}
	t.effective = t.derivedFrom.effective
}
