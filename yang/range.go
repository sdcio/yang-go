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
	"math"
	"sort"
	"strconv"
	"strings"
)

// Number is an exact integer or decimal64 value: Value divided by ten to the
// power of FractionDigits, and negated if Negative. Zero is never negative.
type Number struct {
	Negative       bool
	Value          uint64
	FractionDigits uint8 // that of the decimal64 type; 0 for integers and lengths
}

// Range is an interval that includes both bounds, which are concrete values
// even if they are written as min or max.
type Range struct {
	Min, Max Number
}

// integerRanges holds the values of each integer type.
var integerRanges = map[BuiltinKind]Range{
	BuiltinInt8:   signedRange(math.MaxInt8),
	BuiltinInt16:  signedRange(math.MaxInt16),
	BuiltinInt32:  signedRange(math.MaxInt32),
	BuiltinInt64:  signedRange(math.MaxInt64),
	BuiltinUint8:  {Max: Number{Value: math.MaxUint8}},
	BuiltinUint16: {Max: Number{Value: math.MaxUint16}},
	BuiltinUint32: {Max: Number{Value: math.MaxUint32}},
	BuiltinUint64: {Max: Number{Value: math.MaxUint64}},
}

var fullLength = Range{Max: Number{Value: math.MaxUint64}}

func signedRange(limit uint64) Range {
	return Range{Min: Number{Negative: true, Value: limit + 1}, Max: Number{Value: limit}}
}

func decimalRange(fractionDigits uint8) Range {
	r := signedRange(math.MaxInt64)
	r.Min.FractionDigits, r.Max.FractionDigits = fractionDigits, fractionDigits
	return r
}

// compare orders numbers with the same FractionDigits.
func (n Number) compare(other Number) int {
	switch {
	case n.Negative && other.Negative:
		return cmp.Compare(other.Value, n.Value)
	case n.Negative:
		return -1
	case other.Negative:
		return 1
	}
	return cmp.Compare(n.Value, other.Value)
}

// precedes reports whether no value lies between n and the larger number next.
func (n Number) precedes(next Number) bool {
	switch {
	case !n.Negative:
		return next.Value-n.Value == 1
	case next.Negative:
		return n.Value-next.Value == 1
	}
	return n.Value == 1 && next.Value == 0
}

// parseNumber reads an integer, or a decimal if the result can have fraction
// digits. ok is false if the text is not exactly a Number.
func parseNumber(text string, fractionDigits uint8) (n Number, ok bool) {
	digits := strings.TrimPrefix(text, "+")
	digits, negative := strings.CutPrefix(digits, "-")
	digits, fraction, hasPoint := strings.Cut(digits, ".")
	fraction = strings.TrimRight(fraction, "0")
	if hasPoint && fractionDigits == 0 || len(fraction) > int(fractionDigits) {
		return Number{}, false
	}
	value, err := strconv.ParseUint(digits+fraction+strings.Repeat("0", int(fractionDigits)-len(fraction)), 10, 64)
	if err != nil {
		return Number{}, false
	}
	return Number{Negative: negative && value != 0, Value: value, FractionDigits: fractionDigits}, true
}

// parseIntervals reads the argument of a range or length statement that
// restricts a type with the values in allowed, which are joined. problem tells what is wrong with
// it, or is empty.
func parseIntervals(argument string, allowed []Range) (intervals []Range, problem string) {
	lowest, highest := allowed[0].Min, allowed[len(allowed)-1].Max
	parseBound := func(text string) (Number, bool) {
		switch text = strings.Trim(text, " \t\r\n"); text {
		case "min":
			return lowest, true
		case "max":
			return highest, true
		}
		n, ok := parseNumber(text, lowest.FractionDigits)
		if !ok {
			problem = "the type has no value " + text
		}
		return n, ok
	}
	for _, part := range strings.Split(argument, "|") {
		first, last, isPair := strings.Cut(part, "..")
		if !isPair {
			last = first
		}
		low, ok := parseBound(first)
		if !ok {
			return nil, problem
		}
		high, ok := parseBound(last)
		if !ok {
			return nil, problem
		}
		if low.compare(high) > 0 || len(intervals) > 0 && intervals[len(intervals)-1].Max.compare(low) >= 0 {
			return nil, "the values are not in ascending order"
		}
		intervals = append(intervals, Range{low, high})
	}
	if !within(intervals, allowed) {
		return nil, "it allows values that the restricted type does not have"
	}
	return intervals, ""
}

// join merges intervals that have no gap between them. They are in ascending
// order.
func join(intervals []Range) []Range {
	joined := []Range{intervals[0]}
	for _, r := range intervals[1:] {
		if last := &joined[len(joined)-1]; last.Max.precedes(r.Min) {
			last.Max = r.Max
		} else {
			joined = append(joined, r)
		}
	}
	return joined
}

// within reports whether every value of narrow is also in wide, which is in
// ascending order with a gap between any two intervals.
func within(narrow, wide []Range) bool {
	for _, r := range narrow {
		i := sort.Search(len(wide), func(i int) bool { return wide[i].Max.compare(r.Min) >= 0 })
		if i == len(wide) || wide[i].Min.compare(r.Min) > 0 || wide[i].Max.compare(r.Max) < 0 {
			return false
		}
	}
	return true
}
