package pdfkern

import (
	"encoding/hex"
	"fmt"
	"image/color"
	"math"
	"math/rand"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type placed struct {
	x, y float64
	text string
}

var drawnText = regexp.MustCompile(`BT ([-\d.]+) ([-\d.]+) Td(.*) ET`)

var glyphs = regexp.MustCompile(`<([0-9A-Fa-f]*)`)

// texts are the texts of a page in a standard font.
func texts(p *page) (list []placed) {
	for _, m := range drawnText.FindAllStringSubmatch(string(p.content), -1) {
		x, _ := strconv.ParseFloat(m[1], 64)
		y, _ := strconv.ParseFloat(m[2], 64)
		var text []byte
		for _, part := range glyphs.FindAllStringSubmatch(m[3], -1) {
			codes, _ := hex.DecodeString(part[1])
			text = append(text, codes...)
		}
		list = append(list, placed{x, y, string(text)})
	}
	return list
}

func count(p *page, text string) (n int) {
	for _, t := range texts(p) {
		if t.text == text {
			n++
		}
	}
	return n
}

func tableTest() *Document {
	d := New("P", "mm", "A4", "")
	d.SetFont("Helvetica", "", 12)
	d.AddPage()
	return d
}

func TestTableRepeatsItsHeader(t *testing.T) {
	d := tableTest()
	table := d.NewTable(30, 0)
	table.AddHeader("Head", "Other")
	for i := range 100 {
		table.AddRow(i, "text")
	}
	table.Draw()
	if d.err != nil || len(d.pages) < 3 {
		t.Fatalf("%d pages, error %v", len(d.pages), d.err)
	}
	for i, p := range d.pages {
		if n := count(p, "Head"); n != 1 {
			t.Errorf("page %d has %d headers", i+1, n)
		}
	}
	if d.x != d.left {
		t.Errorf("x is %v after the table", d.x)
	}
}

// Every word is drawn once, inside the margins, whatever the table is.
func TestRandomTables(t *testing.T) {
	for seed := range int64(150) {
		r := rand.New(rand.NewSource(seed))
		d := New("P", "pt", "A5", "")
		d.SetFont("Helvetica", "", 9)
		d.AddPage()
		d.SetY(d.top + float64(r.Intn(400)))
		columns := 1 + r.Intn(5)
		table := d.NewTable(make([]float64, columns)...)
		if r.Intn(2) == 0 {
			table.AddHeader("HEAD")
		}
		words := 0
		taken := make([]int, columns)
		for range 1 + r.Intn(40) {
			var cells []any
			for col := 0; col < columns; {
				if taken[col] > 0 {
					col++
					continue
				}
				c := TableCell{ColSpan: 1, RowSpan: 1, Style: CellStyle{Align: []string{"", "C", "R", "J", "M", "RB"}[r.Intn(6)]}}
				for col+c.ColSpan < columns && taken[col+c.ColSpan] <= 0 && r.Intn(4) == 0 {
					c.ColSpan++
				}
				if r.Intn(6) == 0 {
					c.RowSpan = 1 + r.Intn(5)
				}
				n := r.Intn(6)
				if r.Intn(30) == 0 {
					n = 400
				}
				for range n {
					c.Runs = append(c.Runs, Run{
						Text: fmt.Sprintf("w%d", words), Size: float64(6 + r.Intn(8)), Style: []string{"", "B"}[r.Intn(2)],
					}, Run{Text: " "})
					words++
				}
				for k := range c.ColSpan {
					taken[col+k] = c.RowSpan
				}
				col += c.ColSpan
				cells = append(cells, c)
			}
			for k := range taken {
				taken[k]--
			}
			table.AddRow(cells...)
		}
		table.Draw()
		if d.err != nil {
			t.Fatalf("seed %d: %v", seed, d.err)
		}
		seen := map[string]int{}
		for i, p := range d.pages {
			for _, s := range texts(p) {
				if s.x < d.left-0.01 || s.x > d.w-d.right || s.y < d.breakMargin-0.01 || s.y > d.h-d.top {
					t.Errorf("seed %d: %q is at %v, %v of page %d", seed, s.text, s.x, s.y, i+1)
				}
				seen[s.text]++
			}
		}
		for i := range words {
			if n := seen[fmt.Sprintf("w%d", i)]; n != 1 {
				t.Fatalf("seed %d: word %d of %d is drawn %d times", seed, i, words, n)
			}
		}
	}
}

func TestTableLooks(t *testing.T) {
	d := New("P", "pt", "A4", "")
	d.SetMargins(0, 0, 0)
	d.SetFont("Helvetica", "", 10)
	d.AddPage()
	d.SetFillColor(1, 2, 3)
	table := d.NewTable(100, 100)
	table.Style.Border = "0"
	table.Stripe = RGB(0, 255, 0)
	table.Columns = []CellStyle{{Fill: RGB(255, 0, 0)}}
	table.AddRow("", TableCell{RowSpan: 2, Text: "\n\n\n\n\n\n\n", Style: CellStyle{Fill: RGB(0, 0, 255)}})
	table.AddRow("\n\n")
	table.AddStyledRow(CellStyle{Fill: RGB(9, 9, 9)}, "")
	table.Draw()
	if r, g, b := d.GetFillColor(); r != 1 || g != 2 || b != 3 {
		t.Errorf("the fill colour is %d %d %d after the table", r, g, b)
	}
	img := render(t, output(t, d))
	wantColor(t, img, 50, 5, color.RGBA{R: 255})
	wantColor(t, img, 50, 80, color.RGBA{G: 255})
	wantColor(t, img, 150, 5, color.RGBA{B: 255})
	wantColor(t, img, 150, 80, color.RGBA{B: 255})
	wantColor(t, img, 150, int(d.y)-5, color.RGBA{R: 9, G: 9, B: 9})
}

func TestTableColumnWidths(t *testing.T) {
	d := tableTest()
	table := d.NewTable(20, 0, 0)
	table.Width = 100
	table.AddRow("a", "short", strings.Repeat("a long text ", 30))
	widths := table.columnWidths(3, table.place(table.rows, 3, false))
	if total := sum(widths); total < 99.99 || total > 100.01 || widths[0] != 20 || widths[1] >= widths[2] {
		t.Errorf("the widths are %v", widths)
	}
	if need := d.GetStringWidth("short") + 2*table.Padding; widths[1] < need-1e-6 {
		t.Errorf("a word needs %v and has %v", need, widths[1])
	}
}

func TestTableMistakes(t *testing.T) {
	for name, table := range map[string]func(*Document) *Table{
		"too many cells":  func(d *Document) *Table { t := d.NewTable(10); t.AddRow(1, 2); return t },
		"too wide":        func(d *Document) *Table { t := d.NewTable(10, 10); t.AddRow(TableCell{ColSpan: 3}); return t },
		"negative":        func(d *Document) *Table { t := d.NewTable(-10); t.AddRow(1); return t },
		"no room":         func(d *Document) *Table { t := d.NewTable(5000, 0); t.AddRow(1); return t },
		"padding":         func(d *Document) *Table { t := d.NewTable(10); t.Padding = -1; return t },
		"endless padding": func(d *Document) *Table { t := d.NewTable(10); t.Padding = math.Inf(1); return t },
		"endless size":    func(d *Document) *Table { t := d.NewTable(10); t.Style.Size = math.Inf(1); t.AddRow(1); return t },
		"negative size":   func(d *Document) *Table { t := d.NewTable(10); t.AddRow(Run{Text: "x", Size: -1}); return t },
		"many columns":    func(d *Document) *Table { t := d.NewTable(); t.AddRow(TableCell{ColSpan: 1 << 50}); return t },
		"high header": func(d *Document) *Table {
			t := d.NewTable(10)
			t.AddHeader(strings.Repeat("\n", 200))
			t.AddRow(1)
			return t
		},
		"over a cell from above": func(d *Document) *Table {
			t := d.NewTable(10, 10)
			t.AddRow(1, TableCell{RowSpan: 2})
			t.AddRow(TableCell{ColSpan: 2})
			return t
		},
	} {
		d := tableTest()
		if table(d).Draw(); d.err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestTableWithoutPageBreaks(t *testing.T) {
	d := tableTest()
	table := d.NewTable(0)
	for range 200 {
		table.AddRow("x")
	}
	d.CreateTemplate(func(p *Tpl) { table.Draw() })
	d.SetHeaderFunc(table.Draw)
	d.SetAutoPageBreak(false, 0)
	d.AddPage()
	table.Draw()
	if d.err != nil || len(d.pages) != 2 {
		t.Errorf("%d pages, error %v", len(d.pages), d.err)
	}
}

// The function of SetAcceptPageBreakFunc can go on in the next column of a page.
func TestTableInPageColumns(t *testing.T) {
	d := tableTest()
	column, top := 0, d.y
	d.SetAcceptPageBreakFunc(func() bool {
		if column == 1 {
			return true
		}
		column++
		d.SetXY(110, top)
		return false
	})
	table := d.NewTable(80)
	table.AddHeader("Head")
	for i := range 60 {
		table.AddRow(i)
	}
	table.Draw()
	if n := count(d.pages[0], "Head"); d.err != nil || len(d.pages) != 1 || n != 2 {
		t.Errorf("%d pages, %d headers, error %v", len(d.pages), n, d.err)
	}
}

// A text in several runs is drawn as in one, whatever its directions are.
func TestRunsKeepTheOrderOfTheText(t *testing.T) {
	for _, runs := range [][]string{
		{"שלום ", "עולם"},
		{"שלום 12", "34"},
		{"שלום ", "hello ", "world", " עולם"},
		{"abc ", "שלום ", "עולם", " def"},
		{"مح", "مد (", "a)"},
	} {
		draw := func(parts []string) (codes string, x []float64) {
			d := newTest(t)
			d.AddPage()
			var list []Run
			for _, p := range parts {
				list = append(list, Run{Text: p})
			}
			d.NewTable(80).drawRow(list)
			if d.err != nil {
				t.Fatal(d.err)
			}
			for _, m := range drawnText.FindAllStringSubmatch(string(d.page.content), -1) {
				at, _ := strconv.ParseFloat(m[1], 64)
				x = append(x, at)
				for _, part := range glyphs.FindAllStringSubmatch(m[3], -1) {
					codes += part[1]
				}
			}
			return codes, x
		}
		want, one := draw([]string{strings.Join(runs, "")})
		got, x := draw(runs)
		if got != want || len(want) == 0 || !slices.IsSorted(x) || math.Abs(x[0]-one[0]) > 3 {
			t.Errorf("%q: the glyphs are %s from %v, want %s from %v", runs, got, x, want, one)
		}
	}
}

func (t *Table) drawRow(cell ...any) {
	t.AddRow(cell...)
	t.Draw()
}

func TestTableLineHeights(t *testing.T) {
	d := New("P", "pt", "A4", "")
	d.SetFont("Helvetica", "", 10)
	d.AddPage()
	table := d.NewTable(100)
	table.Padding = 0
	y := d.y
	table.drawRow([]Run{{Size: 60}, {Text: "Big ", Size: 40}, {Text: "small text that goes on over some lines of the cell"}})
	lines := texts(d.page)
	if h := d.y - y; math.Mod(h-50, 12.5) > 0.01 || h < 75 || h > 120 {
		t.Errorf("the cell is %v high: %v", h, lines)
	}
}

func TestTableCellValues(t *testing.T) {
	d := tableTest()
	table := d.NewTable() // the columns come from the rows
	table.Style = CellStyle{Align: "r"}
	table.AddRow(TableCell{Text: "a", RowSpan: 2}, "b")
	table.AddRow("c", TableCell{Text: "d", Runs: []Run{}})
	table.AddRow([]string{"e", "f"}, Run{Text: "g", Style: "B"})
	table.Draw()
	var all string
	for _, s := range texts(d.page) {
		if all += s.text; s.text == "a" && s.x < d.left*d.k+100 {
			t.Error("the lower-case alignment is ignored")
		}
	}
	if d.err != nil || all != "abcdefg" {
		t.Errorf("the texts are %q, error %v", all, d.err)
	}
	if n := strings.Count(string(d.page.content), " re S"); n != 8 {
		t.Errorf("%d cells have a border: %s", n, d.page.content)
	}
}

func TestAFillingDoesNotCoverTheBorderAbove(t *testing.T) {
	d := New("P", "pt", "A4", "")
	d.SetMargins(0, 0, 0)
	d.SetFont("Helvetica", "", 10)
	d.AddPage()
	table := d.NewTable(100)
	table.Style.Border = "B"
	table.BorderWidth = 8
	table.Stripe = RGB(0, 255, 0)
	table.AddRow("")
	h := 12.5 + 2*table.Padding
	table.AddRow("")
	table.Draw()
	wantColor(t, render(t, output(t, d)), 50, int(h)+2, color.RGBA{})
}

func TestBordersWithoutAPageBreak(t *testing.T) {
	for _, refuse := range []bool{false, true} {
		d := New("P", "pt", "A4", "")
		d.SetMargins(0, 0, 0)
		d.SetFont("Helvetica", "", 10)
		d.AddPage()
		d.SetAutoPageBreak(false, d.h-30)
		if refuse {
			d.SetAcceptPageBreakFunc(func() bool { return false })
		}
		table := d.NewTable(100)
		table.Padding = 0
		table.Style = CellStyle{Border: "B", Fill: RGB(0, 255, 0)}
		table.BorderWidth = 6
		for range 6 {
			table.AddRow("")
		}
		table.Draw()
		img := render(t, output(t, d))
		for i := range 5 {
			wantColor(t, img, 50, int(12.5*float64(i+1))+1, color.RGBA{})
		}
	}
}

func TestTallTablesUseThePages(t *testing.T) {
	pages := func(d *Document, table *Table) (n []int) {
		if table.Draw(); d.err != nil {
			t.Fatal(d.err)
		}
		for _, p := range d.pages {
			n = append(n, len(texts(p)))
		}
		return n
	}
	d := New("P", "mm", "A4", "")
	d.SetFont("Helvetica", "", 11)
	d.SetHeaderFunc(func() { d.SetY(45) })
	d.AddPage()
	table := d.NewTable(0, 0)
	table.AddRow(strings.Repeat("x\n", 49)+"x", "y")
	if n := pages(d, table); len(n) != 2 || n[0] < 30 {
		t.Errorf("a long row below a header: %v texts on the pages", n)
	}
	d = tableTest()
	table = d.NewTable(0)
	table.Padding = 137
	table.AddRow("x\ny\nz\nz\nz")
	if n := pages(d, table); n[0] == 0 {
		t.Errorf("the first page is empty: %v texts on the pages", n)
	}
	d = tableTest()
	table = d.NewTable(0, 0)
	table.AddRow(TableCell{Text: strings.Repeat("x\n", 99) + "x", RowSpan: 4}, "1")
	for i := range 3 {
		table.AddRow(i)
	}
	if n := pages(d, table); len(n) != 2 || n[0] < 40 {
		t.Errorf("a high cell over four rows: %v texts on the pages", n)
	}
}

func BenchmarkTable(b *testing.B) {
	for _, rows := range []int{1000, 10000} {
		b.Run(strconv.Itoa(rows), func(b *testing.B) {
			for range b.N {
				d := tableTest()
				table := d.NewTable(0, 0, 0, 0)
				for i := range rows {
					table.AddRow(i, "some text of a cell", "more", 3.5)
				}
				if table.Draw(); d.err != nil {
					b.Fatal(d.err)
				}
			}
		})
	}
}
