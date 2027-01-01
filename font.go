package pdfkern

import (
	"crypto/sha256"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf16"
)

// font is a font of a document: a TrueType font, or one of the 14 that every PDF viewer has.
type font struct {
	id   int // its number in the document: the resource is /F<id>
	ttf  *trueType
	used map[int]rune // the drawn glyphs of a TrueType font, with the character of each

	core   string // the name of a standard font
	widths *[256]uint16
}

// coreFonts are the fonts of every PDF viewer, by the key of fontKey.
var coreFonts = map[string]struct {
	name   string
	widths *[256]uint16
}{
	"courier/": {"Courier", &widthsCourier}, "courier/B": {"Courier-Bold", &widthsCourier},
	"courier/I": {"Courier-Oblique", &widthsCourier}, "courier/BI": {"Courier-BoldOblique", &widthsCourier},
	"helvetica/": {"Helvetica", &widthsHelvetica}, "helvetica/B": {"Helvetica-Bold", &widthsHelveticaBold},
	"helvetica/I": {"Helvetica-Oblique", &widthsHelvetica}, "helvetica/BI": {"Helvetica-BoldOblique", &widthsHelveticaBold},
	"times/": {"Times-Roman", &widthsTimes}, "times/B": {"Times-Bold", &widthsTimesBold},
	"times/I": {"Times-Italic", &widthsTimesItalic}, "times/BI": {"Times-BoldItalic", &widthsTimesBoldItalic},
	"symbol/": {"Symbol", &widthsSymbol}, "zapfdingbats/": {"ZapfDingbats", &widthsZapfDingbats},
}

// widthsCourier: every character has the same width.
var widthsCourier = func() (w [256]uint16) {
	for i := range w {
		w[i] = 600
	}
	return w
}()

func fontKey(family, style string) string {
	style = strings.ToUpper(style)
	key := strings.ToLower(strings.ReplaceAll(family, " ", "")) + "/"
	if key == "arial/" {
		key = "helvetica/"
	}
	if strings.Contains(style, "B") {
		key += "B"
	}
	if strings.Contains(style, "I") {
		key += "I"
	}
	return key
}

// AddUTF8Font adds a TrueType font from a file of the font folder (see New). The style is "", "B", "I" or "BI".
// SetFont then selects it by family and style.
func (d *Document) AddUTF8Font(family, style, file string) {
	if d.err != nil {
		return
	}
	data, err := os.ReadFile(filepath.Join(d.fontDir, file))
	if err != nil {
		d.SetError(fmt.Errorf("pdfkern: font %s: %w", family, err))
		return
	}
	d.AddUTF8FontFromBytes(family, style, data)
}

// AddUTF8FontFromBytes is AddUTF8Font with the content of the file, which must not change afterwards.
func (d *Document) AddUTF8FontFromBytes(family, style string, data []byte) {
	key := fontKey(family, style)
	if d.err != nil || d.fonts[key] != nil && d.fonts[key].ttf != nil {
		return
	}
	ttf, err := parseTrueType(data)
	if err != nil {
		d.SetError(fmt.Errorf("pdfkern: font %s: %w", family, err))
		return
	}
	d.addFont(key, &font{ttf: ttf, used: map[int]rune{}})
}

func (d *Document) addFont(key string, f *font) {
	d.allFonts = append(d.allFonts, f)
	f.id = len(d.allFonts)
	d.fonts[key] = f
}

// SetFallbackFonts sets the families that draw a character which the current font does not have, in this order.
// A family is used in the current style, or else in its regular one.
func (d *Document) SetFallbackFonts(families ...string) { d.fallback = families }

// SetFamilyFallbackFonts is SetFallbackFonts for the text of one family, which then does not use the list of
// SetFallbackFonts. With it a bold font that is a family of its own gets bold letters. No families gives the list of
// SetFallbackFonts back.
func (d *Document) SetFamilyFallbackFonts(family string, families ...string) {
	if d.fallbackOf == nil {
		d.fallbackOf = map[string][]string{}
	}
	d.fallbackOf[fontKey(family, "")] = families
}

// SetFont selects a font. The style joins "B" (bold), "I" (italic), "U" (underline) and "S" (strike out).
// An empty family keeps the current one, and so does a size of 0. The size is in points.
//
// Without AddUTF8Font there are the standard fonts Courier, Helvetica (or Arial), Times, Symbol and ZapfDingbats. They
// have only the characters of Western Europe.
func (d *Document) SetFont(family, style string, size float64) {
	if d.err != nil {
		return
	}
	if family == "" {
		family = d.family
	}
	key := fontKey(family, style)
	f := d.fonts[key]
	if f == nil {
		base, bi, _ := strings.Cut(key, "/")
		if base == "symbol" || base == "zapfdingbats" {
			bi = ""
		}
		core, ok := coreFonts[base+"/"+bi]
		if !ok {
			d.SetErrorf("pdfkern: the font %q with the style %q was not added", family, style)
			return
		}
		f = &font{core: core.name, widths: core.widths}
		d.addFont(key, f)
	}
	d.font, d.family, d.style = f, family, strings.ToUpper(style)
	if size > 0 {
		d.fontSize = size
	}
}

// SetFontStyle changes the style and keeps the family and the size.
func (d *Document) SetFontStyle(style string) { d.SetFont(d.family, style, 0) }

// SetFontSize changes the size, in points.
func (d *Document) SetFontSize(size float64) { d.fontSize = size }

// SetFontUnitSize changes the size, in the unit of the document.
func (d *Document) SetFontUnitSize(size float64) { d.fontSize = size * d.k }

// SetFontLocation sets the folder of AddUTF8Font.
func (d *Document) SetFontLocation(dir string) { d.fontDir = dir }

// GetFontFamily is the family of the current font, as SetFont got it.
func (d *Document) GetFontFamily() string { return d.family }

// GetFontStyle is the style of the current font.
func (d *Document) GetFontStyle() string { return d.style }

// GetFontSize is the size of the font in points and in the unit of the document.
func (d *Document) GetFontSize() (points, units float64) { return d.fontSize, d.fontSize / d.k }

// char is a character as a font draws it.
type char struct {
	r     rune
	font  *font
	code  int
	width int // how far the pen moves, in 1/1000 of the size
	count int // the width that alignment and line breaks use
	kern  int // the space before it, mostly negative
	at    int // where it starts in the text
	run   int // the part of a table cell that it belongs to

	alias  bool // the number of pages
	hidden bool // not drawn
	mark   bool // belongs to the letter before it
	placed bool // dx and dy are set
	dx, dy int  // from the end of the letter to the origin of the mark, in 1/1000 of the size
}

// char finds the glyph of r in the current font or in a fallback font.
func (d *Document) char(r rune) char {
	own, found := d.font.char(r)
	if found && !own.blank() {
		return own
	}
	fallback := d.fallback
	if own := d.fallbackOf[fontKey(d.family, "")]; len(own) > 0 {
		fallback = own
	}
	for _, family := range fallback {
		f := d.fonts[fontKey(family, d.style)]
		if f == nil {
			f = d.fonts[fontKey(family, "")]
		}
		if f != nil {
			if c, ok := f.char(r); ok && !c.blank() {
				return c
			}
		}
	}
	if found {
		return own
	}
	c := char{r: r, font: d.font} // glyph 0 is the box of a missing character
	if d.font.ttf != nil {
		c.width = d.font.ttf.width(0)
	} else {
		c.code, c.width = '?', int(d.font.widths['?'])
	}
	if !d.tfpdf {
		c.count = c.width
	}
	return c
}

// blank reports a character that should be visible but has no outline: some fonts have empty glyphs for the letters that
// they do not draw.
// shortcut: a composite glyph of empty parts is not found, look at its parts when a real font has one.
func (c char) blank() bool {
	return c.font.ttf != nil && unicode.In(c.r, unicode.L, unicode.N, unicode.P, unicode.S) &&
		c.font.ttf.outline(c.code).i16(0) == 0
}

func (f *font) char(r rune) (char, bool) {
	c := char{r: r, font: f}
	if f.ttf != nil {
		if r == '\t' || r == 0xA0 && f.ttf.glyph(r) == 0 {
			r, c.r = ' ', ' '
		}
		c.code = f.ttf.glyph(r)
		if c.code == 0 {
			return c, false
		}
		c.width = f.ttf.width(c.code)
	} else {
		code, ok := winAnsi(r)
		if f.core == "Symbol" || f.core == "ZapfDingbats" { // they have an encoding of their own
			code, ok = int(r), r < 256
		}
		if !ok {
			return c, false
		}
		c.code, c.width = code, int(f.widths[code])
	}
	c.count = c.width
	return c, true
}

// windows1252 are the characters of the bytes 0x80 to 0x9F.
var windows1252 = []rune("€\u0081‚ƒ„…†‡ˆ‰Š‹Œ\u008dŽ\u008f\u0090‘’“”•–—˜™š›œ\u009džŸ")

func winAnsi(r rune) (int, bool) {
	if r < 0x80 || r >= 0xA0 && r <= 0xFF {
		return int(r), true
	}
	if i := slices.Index(windows1252, r); i >= 0 && r > 0xFF {
		return 0x80 + i, true
	}
	return 0, false
}

func utf16BE(s string) []byte {
	var out []byte
	for _, v := range utf16.Encode([]rune(s)) {
		out = append(out, byte(v>>8), byte(v))
	}
	return out
}

// write adds the objects of the font to the file and returns the number of the font.
func (f *font) write(w *writer) ref {
	if f.ttf == nil {
		d := dict{"Type": name("Font"), "Subtype": name("Type1"), "BaseFont": name(f.core)}
		if f.core != "Symbol" && f.core != "ZapfDingbats" {
			d["Encoding"] = name("WinAnsiEncoding")
		}
		return w.add(d)
	}
	glyphs := slices.Sorted(maps.Keys(f.used))
	data := f.ttf.subset(glyphs)
	sum := sha256.Sum256(data)
	tag := make([]byte, 6) // the name of a part of a font starts with six letters
	for i := range tag {
		tag[i] = 'A' + sum[i]%26
	}
	base := name(string(tag) + "+" + f.ttf.psName)
	file := w.addStream(dict{"Length1": len(data)}, data)
	flags := 1 << 2 // a font with its own characters
	if f.ttf.fixed {
		flags |= 1
	}
	if f.ttf.angle != 0 {
		flags |= 1 << 6
	}
	stem := 80
	if f.ttf.bold {
		stem = 140
	}
	box := array{}
	for _, v := range f.ttf.box {
		box = append(box, v)
	}
	descriptor := w.add(dict{
		"Type": name("FontDescriptor"), "FontName": base, "Flags": flags, "FontBBox": box, "ItalicAngle": f.ttf.angle,
		"Ascent": f.ttf.ascent, "Descent": f.ttf.descent, "CapHeight": f.ttf.capHeight, "StemV": stem, "FontFile2": file,
	})
	widths := array{}
	for i := 0; i < len(glyphs); {
		run := array{}
		first := glyphs[i]
		for ; i < len(glyphs) && glyphs[i] == first+len(run); i++ {
			run = append(run, f.ttf.width(glyphs[i]))
		}
		widths = append(widths, first, run)
	}
	child := w.add(dict{
		"Type": name("Font"), "Subtype": name("CIDFontType2"), "BaseFont": base, "FontDescriptor": descriptor,
		"CIDSystemInfo": dict{"Registry": str("Adobe"), "Ordering": str("Identity"), "Supplement": 0},
		"CIDToGIDMap":   name("Identity"), "DW": f.ttf.width(0), "W": widths,
	})
	return w.add(dict{
		"Type": name("Font"), "Subtype": name("Type0"), "BaseFont": base, "Encoding": name("Identity-H"),
		"DescendantFonts": array{child}, "ToUnicode": w.addStream(dict{}, f.toUnicode(glyphs)),
	})
}

// toUnicode is the table that a viewer needs to search and copy the text.
func (f *font) toUnicode(glyphs []int) []byte {
	b := []byte("/CIDInit /ProcSet findresource begin\n12 dict begin\nbegincmap\n" +
		"/CIDSystemInfo << /Registry (Adobe) /Ordering (UCS) /Supplement 0 >> def\n" +
		"/CMapName /Adobe-Identity-UCS def\n/CMapType 2 def\n1 begincodespacerange\n<0000> <FFFF>\nendcodespacerange\n")
	for part := range slices.Chunk(glyphs, 100) {
		b = fmt.Appendf(b, "%d beginbfchar\n", len(part))
		for _, g := range part {
			b = fmt.Appendf(b, "<%04X> <%X>\n", g, utf16BE(string(f.used[g])))
		}
		b = append(b, "endbfchar\n"...)
	}
	return append(b, "endcmap\nCMapName currentdict /CMap defineresource pop\nend\nend"...)
}
