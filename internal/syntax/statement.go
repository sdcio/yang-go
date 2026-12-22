// Package syntax turns YANG text into statements with exact source positions.
// It knows how statements are written, not which statements exist.
package syntax

// Position is the start of a token in a source file and its byte span.
type Position struct {
	File      string
	Module    string // empty when the module name is not known
	Line      int    // 1-based
	Column    int    // 1-based Unicode code points
	ByteStart int
	ByteEnd   int // exclusive
}

// Statement is one parsed statement before any semantic checks. Its strings
// are copies, so keeping one does not keep the source text alive.
type Statement struct {
	Keyword string
	Arg     string
	HasArg  bool
	Pos     Position // the keyword
	ArgPos  Position // the argument, or the keyword when there is none
	Subs    []*Statement
}

// Sub returns the first substatement with the given keyword, or nil.
func (s *Statement) Sub(keyword string) *Statement {
	for _, sub := range s.Subs {
		if sub.Keyword == keyword {
			return sub
		}
	}
	return nil
}

// Error is a violation of the YANG syntax or grammar.
type Error struct {
	Pos     Position
	Keyword string // statement concerned, if known
	Message string
	Related []Position // other positions that explain the error
}
