package pdfkern

import (
	"bytes"
	"math"
	"os"
	"strings"
	"testing"
	"time"
)

func scriptDoc(t *testing.T) *Document {
	d := newTest(t)
	for _, name := range []string{"Hebrew", "Arabic", "Thai"} {
		d.AddUTF8Font(name, "", "NotoSans"+name+"-Light.ttf")
	}
	d.SetFont("dejavu", "", 12)
	d.SetFallbackFonts("hebrew", "arabic", "thai")
	return d
}

func drawn(d *Document, txt string) string {
	var b strings.Builder
	for _, c := range d.chars(txt) {
		b.WriteRune(c.r)
	}
	return b.String()
}

func TestRightToLeftOrder(t *testing.T) {
	d := scriptDoc(t)
	for txt, want := range map[string]string{
		"Lea Tester (A)":         "Lea Tester (A)",
		"אבג דה":                 "הד גבא",
		"Team אבג 12 x":          "Team 12 גבא x",
		"אבג (דה) 3.5 Team":      "Team 3.5 (הד) גבא",
		"אב, 50% team one":       "team one 50% ,בא",
		"\u200Fteam אב":          "בא team",
		"אבג 10:30-":             "-10:30 גבא",
		"a\u200Eb\u2066c\u2069d": "abcd",
	} {
		if got := drawn(d, txt); got != want {
			t.Errorf("%q is drawn as %q, want %q", txt, got, want)
		}
	}
}

func TestArabicLettersJoin(t *testing.T) {
	d := scriptDoc(t)
	d.SetFont("arabic", "", 12)
	for txt, want := range map[string]string{ // the forms, from left to right
		"محمد":               "\uFEAA\uFEE4\uFEA4\uFEE3",
		"دار":                "\uFEAD\uFE8D\uFEA9",
		"سلام":               "\uFEE1\uFEFC\uFEB3",
		"گی":                 "\uFBFD\uFB94",
		"ب":                  "\uFE8F",
		"\u0628\u200Dx":      "x\uFE91"[1:],
		"\u0628\u0640":       "\u0640\uFE91",
		"\u0628\u200C\u0628": "\uFE8F\uFE8F",
	} {
		var got, expect []int
		for _, c := range d.chars(txt) {
			if c.font == d.font && c.code != 0 {
				got = append(got, c.code)
			}
		}
		for _, r := range want {
			expect = append(expect, d.font.ttf.glyph(r))
		}
		if len(got) != len(expect) {
			t.Errorf("%q: %d glyphs, want %d", txt, len(got), len(expect))
			continue
		}
		for i := range got {
			if got[i] != expect[i] {
				t.Errorf("%q: glyph %d is %d, want %d", txt, i, got[i], expect[i])
			}
		}
	}
}

func TestMarksStandOnTheirLetter(t *testing.T) {
	d := scriptDoc(t)
	d.SetFont("thai", "", 12)
	list := d.chars("ที่") // the tone mark is on the vowel, which is on the letter
	if len(list) != 3 || !list[1].placed || !list[2].placed || list[2].dy <= list[1].dy {
		t.Errorf("the marks are at %+v", list)
	}
	if got, want := d.GetStringWidth("ที่"), d.GetStringWidth("ท"); got != want {
		t.Errorf("the width with marks is %v, want %v", got, want)
	}
	plain, raised := d.chars("น้า"), d.chars("น้ำ")
	if len(raised) != 3 || raised[1].dy <= plain[1].dy {
		t.Error("the tone mark is not above the ring")
	}
}

func TestLinesOfOtherScripts(t *testing.T) {
	d := scriptDoc(t)
	for _, compat := range []bool{false, true} {
		d.SetTFPDFCompat(compat)
		for _, txt := range []string{
			strings.Repeat("שלום team אבג 12 ", 9), strings.Repeat("محمد سلام علاء ", 9),
			strings.Repeat("น้ำทิพย์เกรียงศักดิ์ผู้ใหญ่", 6), strings.Repeat("مُحَمَّدسلاملا", 9),
		} {
			lines := d.SplitText(txt, 40)
			if len(lines) < 3 || strings.ReplaceAll(strings.Join(lines, ""), " ", "") != strings.ReplaceAll(txt, " ", "") {
				t.Errorf("text is lost: %q", lines)
			}
			for _, l := range lines {
				if first := []rune(l + " ")[0]; strings.ContainsRune("ำ้ิ์ู่\u064E\u0651\u064F", first) {
					t.Errorf("the line %q starts with a mark", l)
				}
			}
		}
	}
}

func TestSearchOtherScripts(t *testing.T) {
	d := scriptDoc(t)
	d.AliasNbPages("")
	for _, txt := range []string{"שלום לכולם", "מתוך {nb}", "محمد سلام", "น้ำทิพย์"} {
		d.AddPage()
		d.Cell(0, 10, txt)
	}
	text := strings.NewReplacer("\u202A", "", "\u202B", "", "\u202C", "").Replace(tool(t, output(t, d), "pdftotext"))
	for _, want := range []string{"שלום לכולם", "מתוך 4", "محمد س\uFEFCم", "น้ำทิพย์"} { // the ligature is one character
		if !strings.Contains(text, want) {
			t.Errorf("%q is not in %q", want, text)
		}
	}
}

func TestLinesKeepTabsAndHardSpaces(t *testing.T) {
	d := New("P", "mm", "A4", "testdata")
	d.AddUTF8Font("hebrew", "", "NotoSansHebrew-Light.ttf") // it has no letters, no digits and no hard space
	d.AddUTF8Font("dejavu", "", "DejaVuSans.ttf")
	d.SetFont("dejavu", "", 12)
	for txt, want := range map[string]string{
		"aaaa\tbbbb cc": "aaaa\tbbbb|cc",
		"ก๑๒๓๔๕๖๗":      "ก๑๒๓๔๕๖๗",
		"{nb} אב":       "{nb} אב",
	} {
		if got := strings.Join(d.SplitText(txt, 26), "|"); got != want {
			t.Errorf("%q breaks as %q, want %q", txt, got, want)
		}
	}
	d.SetFont("hebrew", "", 12)
	if got := d.SplitText("אבגד\u00A0אבגד", 14); strings.Join(got, "") != "אבגד\u00A0אבגד" {
		t.Errorf("the hard space is lost: %q", got)
	}
}

func TestTheDirectionIsThatOfTheCell(t *testing.T) {
	d := scriptDoc(t)
	d.AliasNbPages("")
	for txt, want := range map[string]rune{"{nb} אב x": rightToLeft, "12 x אב": leftToRight} {
		if got, mixed := textDirection(d.logical(txt)); got != want || !mixed {
			t.Errorf("%q has the direction %U", txt, got)
		}
	}
}

func TestAMarkStaysOnItsLetter(t *testing.T) {
	d := scriptDoc(t)
	if got := drawn(d, "אב\u200D\u05B8ג"); got != "גב\u05B8א" {
		t.Errorf("drawn as %q", got)
	}
	start := time.Now()
	d.GetStringWidth("a" + strings.Repeat("\u0327", 50_000))
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("many marks take %v", took)
	}
}

func TestDamagedMarkTablesAreNoPanic(t *testing.T) {
	font, err := os.ReadFile("testdata/NotoSansArabic-Light.ttf")
	if err != nil {
		t.Fatal(err)
	}
	ttf, err := parseTrueType(font)
	if err != nil {
		t.Fatal(err)
	}
	gpos := bytes.Index(font, ttf.tables["GPOS"])
	seed := uint32(5)
	next := func(n int) int { seed = seed*1664525 + 1013904223; return int(seed>>8) % n }
	for range 200 {
		data := bytes.Clone(font)
		for range 60 {
			data[gpos+next(min(3000, len(ttf.tables["GPOS"])))] = byte(next(256))
		}
		d := New("", "", "", "")
		d.AddPage()
		d.AddUTF8FontFromBytes("x", "", data)
		d.SetFont("x", "", 10)
		d.MultiCell(50, 5, "مُحَمَّد سلام", "", "", false)
		d.Output(&bytes.Buffer{})
	}
}

// DejaVu Sans has no anchor for the dots of a shin. They are where the font has them in its glyph for the two: a dot at
// 1305 is moved by -95 of 2048, and one at 197 is drawn at 78 with another glyph.
func TestAHebrewMarkWithoutAnAnchorIsOnItsLetter(t *testing.T) {
	d := newTest(t)
	for txt, want := range map[string]int{"\u05E9\u05C1": -46, "\u05E9\u05B8\u05C1": -46, "\u05E9\u05C2": -58, "\u05D0\u05C1": 0} {
		list := d.logical(txt)
		dot := list[len(list)-1]
		if got := list[0].width + dot.dx; !dot.placed || got != want || dot.dy != 0 {
			t.Errorf("%q: the dot is at %d, %d from the start of the letter, want %d", txt, got, dot.dy, want)
		}
	}
	// The dot has the same place after a mark that has a width, as in Courier New.
	list := d.glyphs("\u05E9\u05BC\u05C1")
	list[1].width = 600
	list[1].font = &font{ttf: d.font.ttf} // so that it is not placed
	if placeMarks(list); list[0].width+list[1].width+list[2].dx != -46 {
		t.Errorf("after a wide mark the dot is at %d from the end of it", list[2].dx)
	}
	// A letter that is written from left to right keeps such a mark after it.
	if list := d.logical("a\u05C1"); list[len(list)-1].placed {
		t.Error("the mark after a Latin letter is moved")
	}
}

// Without an anchor the vowels are under the middle of the letter, or its stem, and the holam is over its left edge.
func TestHebrewVowelsWithoutAnAnchor(t *testing.T) {
	d := newTest(t)
	f := d.font.ttf
	for _, c := range []struct {
		letter, mark rune
		edge         bool
		more         int
	}{
		{'ב', 'ָ', false, 0}, {'ד', 'ָ', false, 100}, {'ר', 'ְ', false, 165}, {'ח', 'ּ', false, 0},
		{'ב', 'ֹ', true, 0}, {'ל', 'ֹ', true, -70},
	} {
		letter, mark := d.char(c.letter), d.char(c.mark)
		on, own := f.outline(letter.code), f.outline(mark.code)
		want := on.i16(2) + on.i16(6)
		if c.edge {
			want = 2 * on.i16(2)
		}
		x, y, ok := placeHebrew(letter, mark)
		got := x + f.scale((own.i16(2)+own.i16(6))/2)
		if off := got - f.scale(want/2) - c.more; !ok || y != 0 || off < -1 || off > 1 {
			t.Errorf("%c on %c is at %d, %d, that is %d off", c.mark, c.letter, x, y, off)
		}
	}
	bet := d.logical("ב\u05B9") // the same in a text
	if x, _, _ := placeHebrew(bet[0], d.char('\u05B9')); !bet[1].placed || bet[0].width+bet[1].dx != x {
		t.Errorf("the holam is %d from the end of its letter", bet[1].dx)
	}
	for _, letter := range []rune{'a', 'ب'} {
		if _, _, ok := placeHebrew(d.char(letter), d.char('ָ')); ok {
			t.Errorf("a Hebrew vowel has a place on %c", letter)
		}
	}
}

func TestTheLinesOfAGlyph(t *testing.T) {
	f := newTest(t).font.ttf
	simple, same := 0, 0
	for g := range f.glyphs {
		o := f.outline(g)
		if o.i16(0) <= 0 {
			continue
		}
		simple++
		all := [4]int{math.MaxInt, math.MaxInt, math.MinInt, math.MinInt}
		for _, box := range lines(o) {
			all = [4]int{min(all[0], box[0]), min(all[1], box[1]), max(all[2], box[2]), max(all[3], box[3])}
		}
		want := [4]int{o.i16(2), o.i16(4), o.i16(6), o.i16(8)}
		if all == want {
			same++
		} else if all[0] > want[0]+2 || all[1] > want[1]+2 || all[2] < want[2]-2 || all[3] < want[3]-2 { // the font rounds, and a curve can stay inside its points
			t.Fatalf("glyph %d has the box %v, want %v", g, all, want)
		}
	}
	if simple < 1000 || same < simple*9/10 {
		t.Errorf("%d of %d boxes are right", same, simple)
	}
	// A damaged glyph that claims 65536 points, all with one flag that repeats, is not read.
	if o := append(table{0, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0xFF, 0xFF, 0, 0}, bytes.Repeat([]byte{0x39, 0xFF}, 256)...); lines(o) != nil {
		t.Error("a glyph with too many points is read")
	}
	// The dot of an exclamation mark is a line of the size of a full stop.
	x, y, ok := f.placeIn(f.glyph('!'), 0, f.glyph('.'))
	if stop, mark := f.outline(f.glyph('.')), f.outline(f.glyph('!')); !ok || y != 0 || x != f.scale(mark.i16(2)-stop.i16(2)) {
		t.Errorf("the dot is at %d, %d", x, y)
	}
}

// In a glyph that is one drawing of a vav and its dagesh, the vav can stand further to the right than on its own.
func TestALetterMakesRoomForItsMark(t *testing.T) {
	f := &trueType{tables: map[string]table{}, unitsPer: 1000, glyphs: 4}
	var glyf, loca []byte
	word := func(b []byte, v ...int) []byte {
		for _, v := range v {
			b = append(b, byte(v>>8), byte(v))
		}
		return b
	}
	for _, boxes := range [][][4]int{{}, {{100, 0, 180, 500}}, {{10, 200, 60, 250}}, {{140, 0, 220, 500}, {50, 230, 100, 280}}} {
		loca = word(loca, len(glyf)/2)
		if len(boxes) == 0 {
			continue
		}
		glyf = word(glyf, len(boxes), boxes[0][0], boxes[0][1], boxes[0][2], boxes[0][3])
		var xs, ys []byte
		x, y := 0, 0
		for i, b := range boxes {
			glyf = word(glyf, 4*i+3)
			for _, p := range [][2]int{{b[0], b[1]}, {b[2], b[1]}, {b[2], b[3]}, {b[0], b[3]}} {
				xs, ys = word(xs, p[0]-x), word(ys, p[1]-y)
				x, y = p[0], p[1]
			}
		}
		glyf = append(word(glyf, 0), 9, byte(4*len(boxes)-1)) // one flag for all the points
		glyf = append(append(glyf, xs...), ys...)
	}
	f.tables["glyf"], f.tables["loca"] = glyf, word(loca, len(glyf)/2)
	if x, y, ok := f.placeIn(3, 1, 2); !ok || x != 0 || y != 30 {
		t.Errorf("the mark is at %d, %d, want 0, 30", x, y)
	}
}
