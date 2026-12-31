package pdfkern

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// This file is what Arabic, Hebrew and Thai need: joined letters, the order from right to left, and marks on letters.

const (
	leftToRight = '\u200E' // the invisible marks that give a text its direction
	rightToLeft = '\u200F'
	joiner      = '\u200D'
	tatweel     = '\u0640'
	lam         = '\u0644'
	saraAm      = '\u0E33'
	nikhahit    = '\u0E4D'
)

// isControl reports the invisible characters that only direct the layout.
func isControl(r rune) bool {
	return r >= 0x200C && r <= 0x200F || r >= 0x202A && r <= 0x202E || r >= 0x2066 && r <= 0x2069
}

// logical is txt with the glyph of every character, in the order of reading.
func (d *Document) logical(txt string) []char { return d.shape(d.glyphs(txt)) }

// glyphs finds the characters of txt in the fonts, each on its own.
func (d *Document) glyphs(txt string) []char {
	list := make([]char, 0, len(txt))
	for i := 0; i < len(txt); {
		if d.alias != "" && strings.HasPrefix(txt[i:], d.alias) {
			c := char{r: '0', font: d.char('0').font, at: i, alias: true} // a fallback when the current font has no digits
			for _, r := range d.alias {
				c.count += d.char(r).count
			}
			c.width = c.count
			list = append(list, c)
			i += len(d.alias)
			continue
		}
		r, size := utf8.DecodeRuneInString(txt[i:])
		if isControl(r) {
			list = append(list, char{r: r, font: d.font, at: i, hidden: true})
		} else if r >= ' ' && r != 0x7F || r == '\t' {
			c := d.char(r)
			c.at = i
			if r == saraAm { // its ring is between the letter and a tone mark, so the tone mark goes on the ring
				ring, ok := c.font.char(nikhahit)
				ring.at, ring.hidden = i, true
				at := len(list)
				for at > 0 && list[at-1].r >= 0x0E48 && list[at-1].r <= 0x0E4B {
					at--
				}
				if ok && at < len(list) {
					list = slices.Insert(list, at, ring)
				}
			}
			if c.r == ' ' && d.wordSpacing != 0 {
				c.count += d.wordGap()
			}
			list = append(list, c)
		}
		i += size
	}
	return list
}

// shape lets the characters of a text change their neighbours.
func (d *Document) shape(list []char) []char {
	if slices.ContainsFunc(list, func(c char) bool {
		return c.hidden || c.r >= 0x300 && (unicode.Is(unicode.Mn, c.r) || isArabic(c.r))
	}) {
		list = joinArabic(list)
		placeMarks(list)
	}
	d.kern(list)
	return list
}

// kern gives each letter the distance from the one before it.
func (d *Document) kern(list []char) {
	last := -1
	for i := range list {
		c := &list[i]
		if c.hidden || c.mark {
			continue
		}
		if !d.noKerning && !d.tfpdf && last >= 0 && !c.alias && !list[last].alias && c.font == list[last].font && c.run == list[last].run &&
			c.font.ttf != nil {
			c.kern = c.font.ttf.kern(list[last].code, c.code)
		}
		last = i
	}
}

func isArabic(r rune) bool { return r >= 0x0600 && r <= 0x06FF }

// arabicForms has the first of the joined forms of a letter: alone, at the end, at the start and in the middle of a word.
// A letter with two forms does not join the next one.
var arabicForms = func() map[rune]struct {
	first rune
	count int
} {
	forms := map[rune]struct {
		first rune
		count int
	}{}
	add := func(count int, first rune, letters string) {
		for _, r := range letters {
			forms[r] = struct {
				first rune
				count int
			}{first, count}
			first += rune(count)
		}
	}
	add(1, 0xFE80, "\u0621")
	add(2, 0xFE81, "\u0622\u0623\u0624\u0625")
	add(4, 0xFE89, "\u0626")
	add(2, 0xFE8D, "\u0627")
	add(4, 0xFE8F, "\u0628")
	add(2, 0xFE93, "\u0629")
	add(4, 0xFE95, "\u062A\u062B\u062C\u062D\u062E")
	add(2, 0xFEA9, "\u062F\u0630\u0631\u0632")
	add(4, 0xFEB1, "\u0633\u0634\u0635\u0636\u0637\u0638\u0639\u063A\u0641\u0642\u0643\u0644\u0645\u0646\u0647")
	add(2, 0xFEED, "\u0648\u0649")
	add(4, 0xFEF1, "\u064A")
	// Persian, Urdu, Kurdish, Sindhi, Uyghur
	add(2, 0xFB50, "\u0671")
	add(4, 0xFB52, "\u067B\u067E\u0680\u067A\u067F\u0679\u06A4\u06A6\u0684\u0683\u0686\u0687")
	add(2, 0xFB82, "\u068D\u068C\u068E\u0688\u0698\u0691")
	add(4, 0xFB8E, "\u06A9\u06AF\u06B3\u06B1")
	add(2, 0xFB9E, "\u06BA")
	add(4, 0xFBA0, "\u06BB")
	add(2, 0xFBA4, "\u06C0")
	add(4, 0xFBA6, "\u06C1\u06BE")
	add(2, 0xFBAE, "\u06D2\u06D3")
	add(4, 0xFBD3, "\u06AD")
	add(2, 0xFBD7, "\u06C7\u06C6\u06C8")
	add(2, 0xFBDE, "\u06CB\u06C5\u06C9")
	add(4, 0xFBE4, "\u06D0")
	add(4, 0xFBFC, "\u06CC")
	return forms
}()

// joinArabic gives the letters the form that joins their neighbours, when the font has it.
func joinArabic(list []char) []char {
	// next is the neighbour that a letter can join: marks do not come between.
	next := func(i, step int) rune {
		for i += step; i >= 0 && i < len(list); i += step {
			if !unicode.Is(unicode.Mn, list[i].r) {
				return list[i].r
			}
		}
		return 0
	}
	joinsNext := func(r rune) bool { return arabicForms[r].count == 4 || r == tatweel || r == joiner }
	joinsBefore := func(r rune) bool { return arabicForms[r].count >= 2 || r == tatweel || r == joiner }
	out := make([]char, 0, len(list))
	for i := 0; i < len(list); i++ {
		c := list[i]
		letter, ok := arabicForms[c.r]
		if !ok {
			out = append(out, c)
			continue
		}
		before := letter.count >= 2 && joinsNext(next(i, -1))
		if k := strings.IndexRune("\u0622\u0623\u0625\u0627", nextOf(list, i)); c.r == lam && k >= 0 { // one glyph for two letters
			form := 0xFEF5 + rune(k) // each of the letters takes two bytes, as it has two forms
			if before {
				form++
			}
			if both, ok := c.font.char(form); ok {
				// The text of the glyph stays the character of the ligature: viewers turn a text of two letters around.
				both.at, both.run = c.at, c.run
				out = append(out, both)
				i++
				continue
			}
		}
		form := letter.first
		if before {
			form++
		}
		if letter.count == 4 && joinsBefore(next(i, 1)) {
			form += 2
		}
		if joined, ok := c.font.char(form); ok {
			joined.at, joined.run, joined.r = c.at, c.run, c.r
			c = joined
		}
		out = append(out, c)
	}
	return out
}

func nextOf(list []char, i int) rune {
	if i+1 < len(list) {
		return list[i+1].r
	}
	return 0
}

// placeMarks puts accents, vowels and tone marks where the font wants them on their letter.
func placeMarks(list []char) {
	base, pen := 0, 0 // pen is how far it moved since the start of the letter: a mark can have a width too
	for i := range list {
		if i > base && !list[i-1].hidden {
			pen += list[i-1].width
		}
		c := &list[i]
		if c.r == ' ' || !unicode.Is(unicode.Mn, c.r) {
			if !c.hidden {
				base, pen = i, 0
			}
			continue
		}
		c.mark = i > base
		for k := i - 1; k > base && list[k].hidden; k-- { // it must not take the mark away from its letter
			list[k].mark = true
		}
		if !c.mark || c.font.ttf == nil || c.font != list[base].font {
			continue
		}
		x, y, ok := c.font.ttf.attach(c.font.ttf.onLetters, list[base].code, c.code)
		for k, at := i-1, pen; k > base && k >= i-8; k-- { // on another mark, a letter has only a few
			if !list[k].hidden {
				at -= list[k].width
			}
			if dx, dy, on := c.font.ttf.attach(c.font.ttf.onMarks, list[k].code, c.code); on && list[k].placed {
				x, y, ok = at+list[k].dx+dx, list[k].dy+dy, true
				break
			}
		}
		if !ok {
			x, y, ok = placeHebrew(list[base], *c)
		}
		if !ok && c.width == 0 && isRightToLeft(list[base].r) { // the font drew it from the start of the letter
			x, y, ok = 0, 0, true
		}
		if ok {
			c.dx, c.dy, c.placed = x-pen, y, true
			c.width, c.count = 0, 0
		}
	}
}

// placeHebrew is where a dot or a vowel belongs on a Hebrew letter, for a font that does not tell it. The font can have a
// glyph for the two. Else the place is that of the fonts that do tell it, such as Noto Sans Hebrew.
func placeHebrew(letter, mark char) (x, y int, ok bool) {
	const dalet, vav, lamed, resh, shin = 'ד', 'ו', 'ל', 'ר', 'ש'
	const holam, holamForVav, dagesh, shinDot, sinDot, shortQamats = 0x5B9, 0x5BA, 0x5BC, 0x5C1, 0x5C2, 0x5C7
	f, both := mark.font.ttf, rune(0)
	switch {
	case mark.r == shinDot && letter.r == shin:
		both = 0xFB2A
	case mark.r == sinDot && letter.r == shin:
		both = 0xFB2B
	case mark.r == holam && letter.r == vav:
		both = 0xFB4B
	case mark.r == dagesh && letter.r >= 'א' && letter.r <= 'ת':
		both = 0xFB30 + letter.r - 'א'
	}
	if both != 0 {
		if x, y, ok = f.placeIn(f.glyph(both), letter.code, mark.code); ok {
			return x, y, true
		}
	}
	on, own := f.outline(letter.code), f.outline(mark.code)
	if !(letter.r >= 'א' && letter.r <= 0x5F2 || letter.r >= 0xFB1D && letter.r <= 0xFB4F) || len(on) == 0 || len(own) == 0 {
		return 0, 0, false
	}
	middle := (own.i16(2) + own.i16(6)) / 2
	switch {
	case mark.r == holam || mark.r == holamForVav: // over the left edge
		x = f.scale(on.i16(2) - middle)
		if letter.r == lamed { // which is high there
			x -= 70
		}
	case mark.r >= 0x5B0 && mark.r <= dagesh || mark.r == shortQamats: // in the middle
		x = f.scale((on.i16(2)+on.i16(6))/2 - middle)
		if mark.r != dagesh && letter.r == dalet { // under the stem
			x += 100
		} else if mark.r != dagesh && letter.r == resh {
			x += 165
		}
	default:
		return 0, 0, false
	}
	return x, 0, true
}

// visual is the list in the order of drawing, from left to right.
func (d *Document) visual(list []char) []char {
	list = d.reorder(list)
	return slices.DeleteFunc(list, func(c char) bool { return c.hidden })
}

// The classes of the bidirectional algorithm (Unicode Standard Annex 9) that make a difference here.
const (
	neutral = iota
	left
	right
	number
	separator // a comma or a colon: a part of the number when it is between digits
	numberEnd // a percent or a currency sign: a part of the number next to it
)

func directionOf(c char) int {
	switch r := c.r; {
	case c.alias || r >= '0' && r <= '9' || r >= 0x0660 && r <= 0x0669 || r >= 0x06F0 && r <= 0x06F9:
		return number
	case r == rightToLeft || isRightToLeft(r):
		return right
	case r == leftToRight || unicode.IsLetter(r):
		return left
	case strings.ContainsRune(".,:/+-", r):
		return separator
	case strings.ContainsRune("#%°$€£¥", r):
		return numberEnd
	}
	return neutral
}

func isRightToLeft(r rune) bool {
	return r >= 0x0590 && r <= 0x08FF && !unicode.Is(unicode.Mn, r) || r >= 0xFB1D && r <= 0xFDFF || r >= 0xFE70 && r <= 0xFEFC ||
		r >= 0x10800 && r <= 0x10FFF || r >= 0x1E800 && r <= 0x1EFFF
}

// textDirection is the direction of the first letter of list, and whether list has letters that go from right to left.
func textDirection(list []char) (first rune, mixed bool) {
	for _, c := range list {
		if c.mark {
			continue
		}
		switch directionOf(c) {
		case right:
			if mixed = true; first == 0 {
				first = rightToLeft
			}
			return first, true
		case left:
			if first == 0 {
				first = leftToRight
			}
		}
	}
	return first, false
}

var mirrored = map[rune]rune{'(': ')', ')': '(', '[': ']', ']': '[', '{': '}', '}': '{', '<': '>', '>': '<', '«': '»', '»': '«', '‹': '›', '›': '‹'}

// reorder puts the characters from left to right. The text has the direction of its first letter. This is the
// algorithm of Unicode without embeddings and without its rule for pairs of brackets.
func (d *Document) reorder(list []char) []char {
	class := make([]int, len(list))
	base, mixed := 0, false
	for i, c := range list {
		if c.mark && i > 0 {
			class[i] = class[i-1]
			continue
		}
		class[i] = directionOf(c)
		if class[i] == right {
			mixed = true
		}
		if base == 0 && (class[i] == left || class[i] == right) {
			base = class[i]
		}
	}
	if !mixed {
		return list
	}
	at := func(i int) int {
		if i < 0 || i >= len(list) {
			return base
		}
		return class[i]
	}
	for i := range class { // numbers
		if class[i] == separator && at(i-1) == number && at(i+1) == number {
			class[i] = number
		}
	}
	for i := range class {
		if class[i] == numberEnd && at(i-1) == number {
			class[i] = number
		}
	}
	for i := len(class) - 1; i >= 0; i-- {
		if class[i] == numberEnd && at(i+1) == number {
			class[i] = number
		}
	}
	strong := base
	for i, c := range class {
		switch c {
		case left, right:
			strong = c
		case number:
			if strong == left {
				class[i] = left
			}
		case separator, numberEnd:
			class[i] = neutral
		}
	}
	level := make([]int, len(list))
	for i := 0; i < len(class); {
		end := i + 1
		direction := class[i]
		if direction == neutral { // as its neighbours when they agree
			for end < len(class) && class[end] == neutral {
				end++
			}
			side := func(c int) int {
				if c == number {
					return right
				}
				return c
			}
			if direction = side(at(i - 1)); direction != side(at(end)) {
				direction = base
			}
			for k := i; k < end; k++ { // the next neutral characters must still see a neighbour that is not neutral
				class[k] = direction
			}
		}
		for ; i < end; i++ {
			switch {
			case direction == number:
				level[i] = 2
			case direction == right:
				level[i] = 1
			case base == right:
				level[i] = 2
			}
		}
	}
	if base == right { // spaces at the end belong to the text, not to its last word
		for i := len(list) - 1; i >= 0 && (list[i].r == ' ' || list[i].hidden); i-- {
			level[i] = 1
		}
	} else {
		for i := len(list) - 1; i >= 0 && (list[i].r == ' ' || list[i].hidden); i-- {
			level[i] = 0
		}
	}

	type unit struct{ from, to, level, kern int } // a letter with its marks
	var units []unit
	for i := range list {
		if list[i].mark && len(units) > 0 {
			units[len(units)-1].to = i + 1
			continue
		}
		kern := list[i].kern
		if n := len(units); n > 0 && units[n-1].level != level[i] { // they will not stand side by side
			kern = 0
		}
		units = append(units, unit{i, i + 1, level[i], kern})
	}
	for deep := 2; deep >= 1; deep-- {
		for i := 0; i < len(units); i++ {
			from := i
			for i < len(units) && units[i].level >= deep {
				i++
			}
			slices.Reverse(units[from:i])
		}
	}
	out := make([]char, 0, len(list))
	between := 0 // the space before the next letter that comes from the one before it
	for _, u := range units {
		kern := between
		if between = 0; u.level == 1 { // the letter that is read before it stands to its right
			between = u.kern
		} else {
			kern += u.kern
		}
		if m := mirrored[list[u.from].r]; m != 0 && u.level == 1 {
			other, ok := list[u.from].font.char(m)
			if !ok {
				other = d.char(m)
			}
			other.count, other.at, other.run = list[u.from].count, list[u.from].at, list[u.from].run
			list[u.from] = other
		}
		list[u.from].kern = kern
		out = append(out, list[u.from:u.to]...)
	}
	return out
}

// Thai has no spaces between words. A line can end between two letters that belong to different syllables; the words are
// not known.
const (
	thaiNotFirst = "ะาำๅๆฯ"
	thaiNotLast  = "เแโใไ"
)

func breaksThai(a, b rune) bool {
	return a >= 0x0E01 && a <= 0x0E5B && b >= 0x0E01 && b <= 0x0E5B && !unicode.Is(unicode.Mn, b) &&
		!(unicode.IsDigit(a) && unicode.IsDigit(b)) &&
		!strings.ContainsRune(thaiNotFirst, b) && !strings.ContainsRune(thaiNotLast, a)
}
