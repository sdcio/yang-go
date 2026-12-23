package yang

import (
	"strings"

	"github.com/sdcio/yang-go/internal/syntax"
)

// RawStatement is a parsed statement as written, without any effect of others.
// Its fields must not be changed, because nodes and extensions share it.
type RawStatement struct {
	Prefix        string // of an extension; empty for a statement of YANG itself
	Keyword       string
	Argument      string // after quotes, escape sequences and + are resolved
	HasArgument   bool
	Substatements []RawStatement
	Location      Location
}

// rawStatement copies st, so that the result does not keep it in memory.
func rawStatement(st *syntax.Statement) RawStatement {
	prefix, keyword, prefixed := strings.Cut(st.Keyword, ":")
	if !prefixed {
		prefix, keyword = "", st.Keyword
	}
	return RawStatement{
		Prefix:        prefix,
		Keyword:       keyword,
		Argument:      st.Arg,
		HasArgument:   st.HasArg,
		Substatements: rawSubstatements(st),
		Location:      Location(st.Pos),
	}
}

func rawSubstatements(st *syntax.Statement) []RawStatement {
	if len(st.Subs) == 0 {
		return nil
	}
	subs := make([]RawStatement, len(st.Subs))
	for i, sub := range st.Subs {
		subs[i] = rawStatement(sub)
	}
	return subs
}

// retainSource gives all modules their source statements. The revisions of a module
// that share a submodule share its source.
func (c *compiler) retainSource() {
	c.sources = map[*syntax.Statement]*RawStatement{}
	for _, d := range c.drafts {
		for _, u := range d.units {
			root := u.file.root
			if c.sources[root] == nil {
				raw := rawStatement(root)
				c.sources[root] = &raw
				c.indexSource(root, &raw)
			}
			d.statements = append(d.statements, c.sources[root])
		}
	}
}

// indexSource records the copies of the statements below st, whose own copy is raw,
// that nodes and extensions refer to.
func (c *compiler) indexSource(st *syntax.Statement, raw *RawStatement) {
	for i, sub := range st.Subs {
		if _, isNode := nodeKinds[sub.Keyword]; isNode || sub.Keyword == "input" || sub.Keyword == "output" || sub.IsExtension() {
			c.sources[sub] = &raw.Substatements[i]
		}
		c.indexSource(sub, &raw.Substatements[i])
	}
}
