package pdfkern

import (
	"bytes"
	"fmt"
	"math"
	"slices"
	"strconv"
)

// The values of a PDF file. An integer is an int, a real number a float64, a boolean a bool and null is nil.
type (
	name   string          // /Name
	str    []byte          // (text)
	array  []any           // [ ... ]
	dict   map[name]any    // << ... >>
	ref    int             // a reference to an object of the document that is written
	srcRef struct{ n int } // a reference to an object of a Source
	exact  float64         // a number of a Source, which keeps all its decimals
	stream struct {
		dict dict
		data []byte // as in the file: still packed by the filters of the dictionary
	}
)

// appendValue writes v. seal, when set, encrypts the strings.
func appendValue(b []byte, v any, seal func([]byte) []byte) []byte {
	switch v := v.(type) {
	case nil:
		return append(b, "null"...)
	case bool:
		return strconv.AppendBool(b, v)
	case int:
		return strconv.AppendInt(b, int64(v), 10)
	case float64:
		return appendNumber(b, v)
	case exact:
		return strconv.AppendFloat(b, float64(v), 'f', -1, 64)
	case name:
		return appendName(b, v)
	case ref:
		return append(strconv.AppendInt(b, int64(v), 10), " 0 R"...)
	case str:
		if seal != nil {
			v = seal(v)
		}
		return appendString(b, v)
	case array:
		b = append(b, '[')
		for i, item := range v {
			if i > 0 {
				b = append(b, ' ')
			}
			b = appendValue(b, item, seal)
		}
		return append(b, ']')
	case dict:
		keys := make([]name, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		b = append(b, "<<"...)
		for _, k := range keys {
			b = append(appendName(b, k), ' ')
			b = append(appendValue(b, v[k], seal), '\n')
		}
		return append(b, ">>"...)
	}
	panic(fmt.Sprintf("pdfkern: no PDF form for %T", v)) // a mistake in this package, not in the input
}

// appendNumber writes a number with at most 5 decimals. PDF has no exponents.
func appendNumber(b []byte, v float64) []byte {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return append(b, '0')
	}
	at := len(b)
	b = strconv.AppendFloat(b, v, 'f', 5, 64)
	b = bytes.TrimRight(b, "0")
	b = bytes.TrimSuffix(b, []byte("."))
	if string(b[at:]) == "-0" {
		b = append(b[:at], '0')
	}
	return b
}

func appendName(b []byte, n name) []byte {
	b = append(b, '/')
	for i := range len(n) {
		if c := n[i]; c <= ' ' || c > '~' || c == '#' || isDelimiter(c) {
			b = fmt.Appendf(b, "#%02X", c)
		} else {
			b = append(b, c)
		}
	}
	return b
}

func appendString(b []byte, s []byte) []byte {
	b = append(b, '(')
	for _, c := range s {
		switch c {
		case '(', ')', '\\':
			b = append(b, '\\', c)
		case '\r': // a plain one is read as \n
			b = append(b, '\\', 'r')
		default:
			b = append(b, c)
		}
	}
	return append(b, ')')
}

// textString is a text for a reader of the document: a title, an author or a bookmark.
func textString(s string) str {
	ascii := true
	for i := range len(s) {
		ascii = ascii && s[i] < 0x80
	}
	if ascii {
		return str(s)
	}
	return append(str{0xFE, 0xFF}, utf16BE(s)...)
}
