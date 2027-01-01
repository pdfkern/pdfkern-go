package pdfkern

import (
	"bytes"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// maxDepth is how deep arrays and dictionaries of a file may nest.
const maxDepth = 100

var errSyntax = errors.New("syntax error")

// keyword is a word that is no value: obj, stream, xref, ...
type keyword string

// lexer reads the values of a PDF file.
type lexer struct {
	data []byte
	pos  int
	far  int // the last position before it went back
}

// read is how much was read from a position on.
func (l *lexer) read(from int) int { return max(l.pos, l.far) - from }

func isSpace(c byte) bool {
	return c == ' ' || c == '\n' || c == '\r' || c == '\t' || c == '\f' || c == 0
}

func isDelimiter(c byte) bool { return bytes.IndexByte([]byte("()<>[]{}/%"), c) >= 0 }

func (l *lexer) skipSpace() {
	for l.pos < len(l.data) {
		switch c := l.data[l.pos]; {
		case isSpace(c):
			l.pos++
		case c == '%':
			for l.pos < len(l.data) && l.data[l.pos] != '\n' && l.data[l.pos] != '\r' {
				l.pos++
			}
		default:
			return
		}
	}
}

// has skips the text s when it is next.
func (l *lexer) has(s string) bool {
	if l.pos <= len(l.data) && bytes.HasPrefix(l.data[l.pos:], []byte(s)) {
		l.pos += len(s)
		return true
	}
	return false
}

// word reads up to the next space or delimiter.
func (l *lexer) word() string {
	start := l.pos
	for l.pos < len(l.data) && !isSpace(l.data[l.pos]) && !isDelimiter(l.data[l.pos]) {
		l.pos++
	}
	return string(l.data[start:l.pos])
}

// value reads a value, a reference or a keyword.
func (l *lexer) value(depth int) (any, error) {
	if depth > maxDepth {
		return nil, errors.New("values nest too deep")
	}
	l.skipSpace()
	if l.pos >= len(l.data) {
		return nil, fmt.Errorf("%w: the file ends", errSyntax)
	}
	switch {
	case l.has("<<"):
		return l.dict(depth)
	case l.has("<"):
		return l.hexString()
	case l.has("("):
		return l.literalString()
	case l.has("/"):
		return l.name(), nil
	case l.has("["):
		list := array{}
		for {
			l.skipSpace()
			if l.has("]") {
				return list, nil
			}
			v, err := l.value(depth + 1)
			if err != nil {
				return nil, err
			}
			if _, bad := v.(keyword); bad {
				return nil, fmt.Errorf("%w in an array at byte %d", errSyntax, l.pos)
			}
			list = append(list, v)
		}
	}
	w := l.word()
	switch w {
	case "":
		return nil, fmt.Errorf("%w at byte %d", errSyntax, l.pos)
	case "true":
		return true, nil
	case "false":
		return false, nil
	case "null":
		return nil, nil
	}
	if strings.Trim(w, "+-.0123456789eE") != "" || w[0] >= 'A' { // Go knows more kinds of numbers
		return keyword(w), nil
	}
	n, err := strconv.Atoi(w)
	if err != nil {
		if f, err := strconv.ParseFloat(w, 64); err == nil {
			return f, nil
		}
		return keyword(w), nil
	}
	if n >= 0 && w[0] != '+' { // perhaps "12 0 R"
		back := l.pos
		l.skipSpace()
		if _, err := strconv.ParseUint(l.word(), 10, 32); err == nil {
			l.skipSpace()
			if l.word() == "R" {
				return srcRef{n}, nil
			}
		}
		l.far, l.pos = max(l.far, l.pos), back
	}
	return n, nil
}

func (l *lexer) dict(depth int) (any, error) {
	d := dict{}
	for {
		l.skipSpace()
		if l.has(">>") {
			return d, nil
		}
		if !l.has("/") {
			return nil, fmt.Errorf("%w in a dictionary at byte %d", errSyntax, l.pos)
		}
		key := l.name()
		v, err := l.value(depth + 1)
		if err != nil {
			return nil, err
		}
		if _, bad := v.(keyword); bad {
			return nil, fmt.Errorf("%w in a dictionary at byte %d", errSyntax, l.pos)
		}
		d[key] = v
	}
}

func (l *lexer) name() name {
	w := l.word()
	if !bytes.ContainsRune([]byte(w), '#') {
		return name(w)
	}
	var out []byte
	for i := 0; i < len(w); i++ {
		if w[i] == '#' && i+2 < len(w) {
			if c, err := strconv.ParseUint(w[i+1:i+3], 16, 8); err == nil {
				out = append(out, byte(c))
				i += 2
				continue
			}
		}
		out = append(out, w[i])
	}
	return name(out)
}

func (l *lexer) hexString() (any, error) {
	end := bytes.IndexByte(l.data[l.pos:], '>')
	if end < 0 {
		return nil, fmt.Errorf("%w: a string does not end", errSyntax)
	}
	s, err := unhex(l.data[l.pos : l.pos+end])
	l.pos += end + 1
	return str(s), err
}

// unhex reads hexadecimal digits with spaces between them. A missing last digit is 0.
func unhex(in []byte) ([]byte, error) {
	out := make([]byte, 0, len(in)/2+1)
	digits := 0
	for _, c := range in {
		if isSpace(c) {
			continue
		}
		var v byte
		switch {
		case c >= '0' && c <= '9':
			v = c - '0'
		case c|0x20 >= 'a' && c|0x20 <= 'f':
			v = c | 0x20 - 'a' + 10
		default:
			return nil, fmt.Errorf("%w: %q is no hexadecimal digit", errSyntax, c)
		}
		if digits%2 == 0 {
			out = append(out, v<<4)
		} else {
			out[len(out)-1] |= v
		}
		digits++
	}
	return out, nil
}

func (l *lexer) literalString() (any, error) {
	out := str{}
	for open := 1; l.pos < len(l.data); {
		c := l.data[l.pos]
		l.pos++
		switch c {
		case '(':
			open++
		case ')':
			if open--; open == 0 {
				return out, nil
			}
		case '\\':
			if l.pos >= len(l.data) {
				continue
			}
			c = l.data[l.pos]
			l.pos++
			if at := bytes.IndexByte([]byte("nrtbf"), c); at >= 0 {
				c = "\n\r\t\b\f"[at]
			} else if c >= '0' && c <= '7' {
				c -= '0'
				for range 2 {
					if l.pos < len(l.data) && l.data[l.pos] >= '0' && l.data[l.pos] <= '7' {
						c = c<<3 | (l.data[l.pos] - '0')
						l.pos++
					}
				}
			} else if c == '\n' || c == '\r' { // the string goes on in the next line
				if c == '\r' {
					l.has("\n")
				}
				continue
			}
		}
		out = append(out, c) // also \r, which should become \n: many programs write bytes this way, and viewers show them
	}
	return nil, fmt.Errorf("%w: a string does not end", errSyntax)
}
