package pdfkern

import (
	"bytes"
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
