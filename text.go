package pdfkern

import (
	"fmt"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"
)

// chars is txt as it is drawn, from left to right. Control characters are left out.
func (d *Document) chars(txt string) []char { return d.visual(d.logical(txt)) }

func widthOf(list []char) (sum int) {
	for _, c := range list {
		sum += c.kern + c.count
	}
	return sum
}

// units is a width in 1/1000 of the font size in the unit of the document.
func (d *Document) units(width int) float64 { return float64(width) * d.fontSize / 1000 / d.k }

// wordGap is the word spacing in 1/1000 of the font size.
func (d *Document) wordGap() int {
	if d.wordSpacing == 0 || d.fontSize == 0 {
		return 0
	}
	return int(math.Round(d.wordSpacing * d.k * 1000 / d.fontSize))
}

// SetWordSpacing makes every space wider by a length, or narrower when it is negative. 0 ends it.
func (d *Document) SetWordSpacing(space float64) { d.wordSpacing = space }

// SetUnderlineThickness makes the underline thicker than the font says: 2 is twice as thick, and 1 the usual one.
func (d *Document) SetUnderlineThickness(times float64) { d.underline = times }

// SetTextRenderingMode sets how letters are drawn: 0 fills them, 1 draws their line with the draw colour, 2 does both
// and 3 draws nothing, so that the text can only be searched. Use ClipText for the modes that clip.
func (d *Document) SetTextRenderingMode(mode int) {
	if mode < 0 || mode > 3 {
		d.SetErrorf("pdfkern: the text rendering mode %d is not one of 0 to 3", mode)
		return
	}
	d.textMode = mode
}

// SetKerning turns kerning off, or on again. Kerning moves letters such as "AV" closer together, as the TrueType font
// says. It is on from the start, but off with SetTFPDFCompat. The standard fonts have none.
func (d *Document) SetKerning(on bool) { d.noKerning = !on }

// hasFont reports that a text can be drawn or measured.
func (d *Document) hasFont() bool {
	if d.err == nil && d.font == nil {
		d.SetErrorf("pdfkern: there is no font, call SetFont first")
	}
	return d.err == nil
}

// GetStringWidth is the width of txt in the current font.
func (d *Document) GetStringWidth(txt string) float64 {
	if !d.hasFont() {
		return 0
	}
	return d.units(widthOf(d.chars(txt)))
}

// AliasNbPages sets a text, "{nb}" when empty, that becomes the number of pages of the whole document. Call it before
// the text is drawn.
func (d *Document) AliasNbPages(alias string) {
	if alias == "" {
		alias = "{nb}"
	}
	d.alias = alias
}

// show draws txt with its baseline starting at (x, y). gap is added after every space, in 1/1000 of the font size.
func (d *Document) show(x, y float64, txt string, gap float64) { d.showChars(x, y, d.chars(txt), gap) }

func (d *Document) showChars(x, y float64, list []char, gap float64) {
	color := d.text != d.fill && d.textMode < 4 // Q would end the clipping of the letters
	if color {
		d.putf("q ")
		d.putColor(d.text, "rg")
	}
	d.putf("BT %n %n Td", x*d.k, (d.h-y)*d.k)
	if d.textMode != 0 {
		d.putf(" %d Tr", d.textMode)
	}
	gap += float64(d.wordGap())
	total := 0.0
	for len(list) > 0 {
		f, n := list[0].font, 0
		if list[0].alias { // Output puts the number of pages here
			for _, r := range "0123456789" {
				if digit, _ := f.char(r); f.ttf != nil && digit.code != 0 {
					f.used[digit.code] = r
				}
			}
			d.putf(" /%s %n Tf %s", d.resource(f), d.fontSize, aliasMark(f))
			total += float64(list[0].width)
			list = list[1:]
			continue
		}
		for n < len(list) && list[n].font == f && !list[n].alias {
			n++
		}
		d.putf(" /%s %n Tf [<", d.resource(f), d.fontSize)
		for _, c := range list[:n] {
			total += float64(c.width + c.kern)
			if c.kern != 0 {
				d.putf("> %d <", -c.kern)
			}
			if c.placed {
				d.putf(">] TJ %n Ts [%d <", float64(c.dy)*d.fontSize/1000, -c.dx)
			}
			if f.ttf == nil {
				d.page.content = fmt.Appendf(d.page.content, "%02X", c.code)
			} else {
				d.page.content = fmt.Appendf(d.page.content, "%04X", c.code)
				if _, ok := f.used[c.code]; !ok && c.code != 0 {
					f.used[c.code] = c.r
				}
			}
			if c.placed { // back to the end of the letter
				d.putf("> %d] TJ 0 Ts [<", f.ttf.width(c.code)+c.dx)
			}
			if c.r == ' ' && gap != 0 {
				total += gap
				d.putf("> %n <", -gap)
			}
		}
		d.putf(">] TJ")
		list = list[n:]
	}
	if d.textMode != 0 {
		d.putf(" 0 Tr")
	}
	d.putf(" ET\n")
	thick, under := 50, -100
	if d.font.ttf != nil {
		thick, under = d.font.ttf.underSize, d.font.ttf.underAt
	}
	line := func(at int, times float64) {
		size := d.fontSize / 1000
		d.putf("%n %n %n %n re f\n", x*d.k, (d.h-y)*d.k+float64(at)*size, total*size, -float64(thick)*times*size)
	}
	if d.textMode < 3 {
		if strings.Contains(d.style, "U") {
			line(under, d.underline)
		}
		if strings.Contains(d.style, "S") {
			line(300, 1)
		}
	}
	if color {
		d.putf("Q\n")
	}
}

// aliasMark holds the place of the number of pages in the content of a page. A page has no zero bytes else.
func aliasMark(f *font) string { return fmt.Sprintf("\x00%d\x00", f.id) }

// digits is the number n as the font draws it.
func (f *font) digits(n int) string {
	var b strings.Builder
	b.WriteString("<")
	for _, r := range fmt.Sprint(n) {
		c, _ := f.char(r)
		if f.ttf == nil {
			fmt.Fprintf(&b, "%02X", c.code)
		} else {
			fmt.Fprintf(&b, "%04X", c.code)
		}
	}
	return b.String() + "> Tj"
}

// Text draws txt with its baseline starting at (x, y). It does not move the position.
func (d *Document) Text(x, y float64, txt string) {
	if d.onPage("a text") && d.hasFont() {
		d.show(x, y, txt, 0)
	}
}

// Cell is CellFormat with only a size and a text.
func (d *Document) Cell(w, h float64, txt string) { d.CellFormat(w, h, txt, "", 0, "", false, 0, "") }

// CellFormat draws a cell with a line of text at the current position. A cell that does not fit goes on a new page.
//
// A width of 0 goes to the right margin. The border is "", "1" for all sides, or some of "L", "T", "R" and "B". ln is
// where the position goes: 0 to the right of the cell, 1 to the start of the next line, 2 below the cell. align joins
// "L", "C", "R" or "J" (the spaces fill the width) with "T", "M", "B" or "A" (baseline). link is a number of AddLink or
// 0, and linkStr a web address or empty.
func (d *Document) CellFormat(w, h float64, txt, border string, ln int, align string, fill bool, link int, linkStr string) {
	if !d.onPage("a cell") {
		return
	}
	d.breakPage(h)
	if d.err != nil {
		return
	}
	if w == 0 {
		w = d.w - d.right - d.x
	}
	border = strings.ToUpper(border)
	if h > 0 && (fill || border == "1") {
		style := "D"
		if fill && border == "1" {
			style = "FD"
		} else if fill {
			style = "F"
		}
		d.Rect(d.x, d.y, w, h, style)
	}
	if border != "1" {
		for _, side := range border {
			switch side {
			case 'L':
				d.Line(d.x, d.y, d.x, d.y+h)
			case 'T':
				d.Line(d.x, d.y, d.x+w, d.y)
			case 'R':
				d.Line(d.x+w, d.y, d.x+w, d.y+h)
			case 'B':
				d.Line(d.x, d.y+h, d.x+w, d.y+h)
			}
		}
	}
	if txt != "" && d.hasFont() {
		d.cellText(w, h, txt, strings.ToUpper(align), link, linkStr)
	}
	d.lastHeight = h
	switch ln {
	case 0:
		d.x += w
	case 1:
		d.x, d.y = d.left, d.y+h
	default:
		d.y += h
	}
}

func (d *Document) cellText(w, h float64, txt, align string, link int, linkStr string) {
	size := d.fontSize / d.k
	width := d.GetStringWidth(txt)
	dx, dy, gap := d.cellMargin, 0.0, 0.0
	switch {
	case strings.Contains(align, "R"):
		dx = w - d.cellMargin - width
	case strings.Contains(align, "C"):
		dx = (w - width) / 2
	case strings.Contains(align, "J"):
		spaces := 0
		for _, c := range d.chars(txt) {
			if c.r == ' ' {
				spaces++
			}
		}
		if spaces > 0 {
			gap = (w - 2*d.cellMargin - width) / size * 1000 / float64(spaces)
			width = w - 2*d.cellMargin
		}
	}
	switch {
	case strings.Contains(align, "T"):
		dy = (size - h) / 2
	case strings.Contains(align, "B"):
		dy = (h - size) / 2
	case strings.Contains(align, "A"):
		descent := -0.19 * size
		if t := d.font.ttf; t != nil && t.ascent > t.descent {
			descent = float64(t.descent) * size / float64(t.ascent-t.descent)
		}
		dy = (h-size)/2 - descent
	}
	d.show(d.x+dx, d.y+dy+0.5*h+0.3*size, txt, gap)
	if link > 0 || linkStr != "" {
		d.addLink(d.x+dx, d.y+dy+0.5*h-0.5*size, width, size, link, linkStr)
	}
}

// line is a part of a text that fits in a width.
type line struct {
	text string
	full bool   // the text goes on, and the line broke between words: it may be justified
	mark string // gives the line the direction of its text
	at   int    // where it starts in the text
	list []char // its characters
}

// Characters that do not start or do not end a line of Chinese or Japanese.
const (
	notFirst = "、。，．：；？！）］｝〉》」』】〕’”ー々…,.:;?!)]}"
	notLast  = "（［｛〈《「『【〔‘“([{"
)

func isCJK(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana) || r >= 0x3000 && r <= 0x303F || r >= 0xFF00 && r <= 0xFFEF
}

// breaks reports that a line may end between a and b.
func (d *Document) breaks(a, b rune) bool {
	return breaksThai(a, b) || !d.tfpdf && (isCJK(a) || isCJK(b)) && a != ' ' && b != ' ' && !strings.ContainsRune(notFirst, b) && !strings.ContainsRune(notLast, a)
}

// lines breaks txt. first is the width of the first line and rest that of the others. A first line that has no room for
// its first word is empty when the word fits better in the next one.
func (d *Document) lines(txt string, first, rest float64) []line {
	txt = strings.ReplaceAll(txt, "\r", "")
	room := func(w float64) float64 { return w*d.k*1000/d.fontSize + 1e-6 }
	var out []line
	for _, part := range strings.Split(txt, "\n") {
		limit := room(rest)
		if len(out) == 0 {
			limit = room(first)
		}
		out = append(out, d.breakLines(part, d.logical(part), nil, limit, room(rest))...)
	}
	return out
}

// breakLines breaks a text without line feeds, of which list has the characters. The widths are in 1/1000 of the font
// size; scales, when set, has for each character the size of its font as a part of it.
func (d *Document) breakLines(part string, list []char, scales []float64, first, rest float64) []line {
	var out []line
	mark := ""
	if direction, mixed := textDirection(list); mixed {
		mark = string(direction)
	}
	start, end, width := 0, -1, 0.0        // the line, its last possible end
	begin, last, next, after := 0, 0, 0, 0 // the characters of the line, and where the next line starts
	var before rune
	for i := 0; i < len(list); {
		c := list[i]
		limit := rest
		if len(out) == 0 {
			limit = first
		}
		r, _ := utf8.DecodeRuneInString(part[c.at:]) // c.r is a space for a tab and a no-break space too
		if r == ' ' {
			end, last, next, after = c.at, i, c.at+1, i+1
		} else if i > begin && d.breaks(before, r) {
			end, last, next, after = c.at, i, c.at, i
		}
		more := c.count
		if i > begin {
			more += c.kern
		}
		if scales == nil {
			width += float64(more)
		} else {
			width += float64(more) * scales[i]
		}
		before = r
		if width <= limit {
			i++
			continue
		}
		switch {
		case end >= 0:
			out = append(out, line{part[start:end], true, mark, start, list[begin:last]})
			start, i = next, after
		case len(out) == 0 && first < rest:
			out = append(out, line{})
			i = begin
		default: // one long word
			if i == begin {
				i++
			}
			for i < len(list) && list[i].mark {
				i++
			}
			to := len(part)
			if i < len(list) {
				to = list[i].at
			}
			out = append(out, line{part[start:to], false, mark, start, list[begin:i]})
			start = to
		}
		begin, end, width, before = i, -1, 0, 0
	}
	return append(out, line{part[start:], false, mark, start, list[begin:]})
}

// SplitText breaks txt in lines as MultiCell does in a cell of the width w.
func (d *Document) SplitText(txt string, w float64) []string {
	if !d.hasFont() {
		return nil
	}
	var out []string
	for _, l := range d.lines(strings.TrimRight(txt, "\r\n"), w-2*d.cellMargin, w-2*d.cellMargin) {
		out = append(out, l.text)
	}
	return out
}

// MultiCell draws a text that is broken in lines of the height h. Then the position is below it, at the left margin.
//
// A width of 0 goes to the right margin. align is "L", "C", "R" or "J"; empty is "J". See CellFormat for border and
// fill.
func (d *Document) MultiCell(w, h float64, txt, border, align string, fill bool) {
	if !d.onPage("a text") || !d.hasFont() {
		return
	}
	if w == 0 {
		w = d.w - d.right - d.x
	}
	border = strings.ToUpper(border)
	if border == "1" {
		border = "LTRB"
	}
	sides := strings.NewReplacer("T", "", "B", "").Replace(border)
	if align = strings.ToUpper(align); align == "" {
		align = "J"
	}
	room := w - 2*d.cellMargin
	lines := d.lines(strings.TrimRight(txt, "\r\n"), room, room)
	for i, l := range lines {
		b, a := sides, align
		if i == 0 && strings.Contains(border, "T") {
			b += "T"
		}
		if i == len(lines)-1 && strings.Contains(border, "B") {
			b += "B"
		}
		if !l.full {
			a = strings.Replace(a, "J", "L", 1)
		}
		d.CellFormat(w, h, l.mark+l.text, b, 2, a, fill, 0, "")
	}
	d.x = d.left
}

// Write draws a text from the current position on. At the right margin it goes on at the left margin of the next line,
// h below. Then the position is at the end of the text.
func (d *Document) Write(h float64, txt string) { d.write(h, txt, 0, "") }

// WriteLinkString is Write with a link to a web address.
func (d *Document) WriteLinkString(h float64, txt, target string) { d.write(h, txt, 0, target) }

// WriteLinkID is Write with a link of AddLink.
func (d *Document) WriteLinkID(h float64, txt string, link int) { d.write(h, txt, link, "") }

func (d *Document) write(h float64, txt string, link int, linkStr string) {
	if !d.onPage("a text") || !d.hasFont() || txt == "" {
		return
	}
	end := d.w - d.right - 2*d.cellMargin
	lines := d.lines(txt, end-d.x, end-d.left)
	for i, l := range lines {
		last := i == len(lines)-1
		if last && l.text == "" {
			break
		}
		width, ln := d.GetStringWidth(l.text), 0
		if !last {
			ln = 1
		}
		d.CellFormat(max(width, 1e-9), h, l.mark+l.text, "", ln, "", false, link, linkStr)
	}
}

// Ln starts a new line, h below. A negative h takes the height of the last cell.
func (d *Document) Ln(h float64) {
	if h < 0 {
		h = d.lastHeight
	}
	d.x, d.y = d.left, d.y+h
}

// Cellf is Cell with a formatted text.
func (d *Document) Cellf(w, h float64, format string, args ...any) {
	d.Cell(w, h, fmt.Sprintf(format, args...))
}

// Writef is Write with a formatted text.
func (d *Document) Writef(h float64, format string, args ...any) {
	d.Write(h, fmt.Sprintf(format, args...))
}

// SubWrite is Write in another font size, and higher by an offset, both in points: a small text above or below the line.
func (d *Document) SubWrite(h float64, txt string, size, offset float64, link int, linkStr string) {
	if d.err != nil {
		return
	}
	old := d.fontSize
	up := (size-old)/d.k*0.3 + offset/d.k
	d.fontSize = size
	d.y -= up
	d.write(h, txt, link, linkStr)
	d.y += up
	d.fontSize = old
}

// WriteAligned writes a text in lines of a width from the left margin on, with "L", "C" or "R". A width of 0 goes to the
// right margin. Then the position is at the end of the text.
func (d *Document) WriteAligned(width, h float64, txt, align string) {
	if !d.onPage("a text") || !d.hasFont() {
		return
	}
	if width == 0 {
		width = d.w - d.left - d.right
	}
	room := width - 2*d.cellMargin
	for i, l := range d.lines(strings.TrimRight(txt, "\r\n"), room, room) {
		if i > 0 {
			d.y += h
		}
		d.x = d.left
		free := width - d.GetStringWidth(l.text) - 2*d.cellMargin
		d.CellFormat(width, h, l.mark+l.text, "", 0, align, false, 0, "")
		switch strings.ToUpper(align) {
		case "R":
		case "C":
			d.x -= free / 2
		default:
			d.x -= free
		}
	}
}
