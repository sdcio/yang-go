package syntax

import "slices"

// gap is what was left out directly below a statement because of an error. It
// tells whether a name that is not found can be a consequence of the error.
type gap struct {
	dropped []*Statement
	words   []string // of text that could not be divided into statements
}

// Drop records that sub, a substatement of s, is not usable. The caller keeps
// it out of s.Subs.
func (s *Statement) Drop(sub *Statement) { s.gap.dropped = append(s.gap.dropped, sub) }

func (s *Statement) lose(words []string) { s.gap.words = append(s.gap.words, words...) }

// MayLack reports whether what was left out directly below s can include a
// statement with the given keyword.
func (s *Statement) MayLack(keyword string) bool {
	return slices.Contains(s.gap.words, keyword) || slices.ContainsFunc(s.gap.dropped, func(sub *Statement) bool {
		return sub.Keyword == keyword || sub.Unknown
	})
}

// MayDefine reports whether what was left out directly below s can define name,
// if the statements whose keyword satisfies defines define names.
func (s *Statement) MayDefine(name string, defines func(keyword string) bool) bool {
	return slices.Contains(s.gap.words, name) || slices.ContainsFunc(s.gap.dropped, func(sub *Statement) bool {
		return (sub.Unknown || defines(sub.Keyword)) && (sub.BadArg || sub.Arg == name)
	})
}

// Gaps sums up what was left out anywhere in a file.
type Gaps struct {
	keywords map[string]bool
	names    map[definition]bool
	unnamed  map[string]bool // keywords of statements without a usable argument
}

// definition has no keyword if that is not known.
type definition struct{ keyword, name string }

// Gaps returns the gaps at and below s.
func (s *Statement) Gaps() *Gaps {
	g := &Gaps{keywords: map[string]bool{}, names: map[definition]bool{}, unnamed: map[string]bool{}}
	for _, sub := range s.gap.dropped {
		if sub.Unknown && len(sub.Subs) == 0 && IsIdentifier(sub.Arg) {
			g.keywords["include"] = true // possibly misspelled
		}
	}
	g.collect(s, false)
	return g
}

func (g *Gaps) collect(s *Statement, dropped bool) {
	switch {
	case !dropped:
	case s.Unknown:
		g.names[definition{"", s.Arg}] = true
	case s.BadArg:
		g.keywords[s.Keyword], g.unnamed[s.Keyword] = true, true
	default:
		g.keywords[s.Keyword], g.names[definition{s.Keyword, s.Arg}] = true, true
	}
	for _, word := range s.gap.words {
		g.keywords[word], g.names[definition{"", word}] = true, true
	}
	for _, sub := range s.gap.dropped {
		g.collect(sub, true)
	}
	for _, sub := range s.Subs {
		g.collect(sub, dropped)
	}
}

// MayLack reports whether a statement with the given keyword can be missing.
func (g *Gaps) MayLack(keyword string) bool { return g.keywords[keyword] }

// MayDefine reports whether a statement with the given keyword and argument can
// be missing.
func (g *Gaps) MayDefine(keyword, name string) bool {
	return g.unnamed[keyword] || g.names[definition{keyword, name}] || g.names[definition{"", name}]
}
