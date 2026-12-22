package yang

import (
	"fmt"
	"math"
	"strconv"

	"github.com/sdcio/yang-go/internal/syntax"
)

// assignedName is a name with an integer, which is assigned automatically if it
// is not written.
type assignedName struct {
	name        string
	number      int64
	status      Status
	description string
	reference   string
}

// EnumValue is one name of an enumeration, as described at one level of a type.
type EnumValue assignedName

func (e *EnumValue) Name() string        { return e.name }
func (e *EnumValue) Value() int32        { return int32(e.number) }
func (e *EnumValue) Description() string { return e.description }
func (e *EnumValue) Reference() string   { return e.reference }
func (e *EnumValue) Status() Status      { return e.status }

// BitValue is one name of a bits type, as described at one level of a type.
type BitValue assignedName

func (b *BitValue) Name() string        { return b.name }
func (b *BitValue) Position() uint32    { return uint32(b.number) }
func (b *BitValue) Description() string { return b.description }
func (b *BitValue) Reference() string   { return b.reference }
func (b *BitValue) Status() Status      { return b.status }

// numbering describes how the names of a type are numbered.
type numbering struct {
	name, number string // keywords of the statements
	min, max     int64
}

var (
	enumNumbers = numbering{"enum", "value", math.MinInt32, math.MaxInt32}
	bitNumbers  = numbering{"bit", "position", 0, math.MaxUint32}
)

// assignNames returns the names that typ gives to an enumeration or bits type,
// with their numbers. If typ restricts the type below, which is nil otherwise, it
// can only repeat names of the Effective Type there, and their numbers stay the
// same. ok is false after an error, and the names are then incomplete. A number
// that depends on a broken statement is not known and causes no diagnostic.
func (c *compiler) assignNames(typ *syntax.Statement, rule numbering, below *Type) (values []*assignedName, ok bool) {
	var inherited map[string]int64
	if below != nil {
		inherited = c.numbersOf(below.effective)
	}

	ok = true
	reject := func(st *syntax.Statement, message string, related ...*syntax.Statement) {
		c.rejectLink(CodeSyntaxError, st, message, related...)
		ok = false
	}
	names := map[string]*syntax.Statement{}
	numbers := map[int64]*syntax.Statement{}
	// known is false if a number before, or anywhere for lack of a position, is not.
	next, known := int64(0), !typ.MayLack(rule.name)
	for _, st := range typ.Subs {
		if st.Keyword != rule.name {
			continue
		}
		if first := names[st.Arg]; first != nil {
			reject(st, fmt.Sprintf("%s %q is already defined", rule.name, st.Arg), first)
			known = false
			continue
		}
		names[st.Arg] = st

		written := st.Sub(rule.number)
		number := next
		if written != nil {
			var err error
			number, err = strconv.ParseInt(written.Arg, 10, 64)
			if err != nil || number < rule.min || number > rule.max {
				reject(written, fmt.Sprintf("%s %s is not in the range from %d to %d", rule.number, written.Arg, rule.min, rule.max))
				known = false
				continue
			}
		}
		if below != nil {
			original, exists := inherited[st.Arg]
			if !exists {
				reject(st, fmt.Sprintf("type %.100q has no %s %q", typ.Arg, rule.name, st.Arg))
				continue
			}
			if written != nil && number != original {
				reject(written, fmt.Sprintf("%s %q has the %s %d in type %.100q", rule.name, st.Arg, rule.number, original, typ.Arg))
				continue
			}
			number = original
		} else {
			if written == nil && st.MayLack(rule.number) {
				ok, known = false, false
			}
			if written == nil && !known {
				continue
			}
			if number > rule.max {
				reject(st, fmt.Sprintf("%s %q needs a %s, because the highest possible one is taken", rule.name, st.Arg, rule.number))
				known = false
				continue
			}
			if first := numbers[number]; first != nil {
				reject(written, fmt.Sprintf("%s %.100q already has the %s %d", rule.name, first.Arg, rule.number, number), first)
				continue
			}
			if len(numbers) == 0 || number >= next {
				next = number + 1
			}
			numbers[number] = st
		}

		values = append(values, &assignedName{
			name:        st.Arg,
			number:      number,
			status:      statuses[argument(st, "status")],
			description: argument(st, "description"),
			reference:   argument(st, "reference"),
		})
	}
	return values, ok
}

// numbersOf returns the numbers of the names in t, an Effective Type that many
// types can restrict.
func (c *compiler) numbersOf(t *Type) map[string]int64 {
	if c.numbers[t] == nil {
		numbers := make(map[string]int64, len(t.names))
		for _, value := range t.names {
			numbers[value.name] = value.number
		}
		c.numbers[t] = numbers
	}
	return c.numbers[t]
}
