package pdfkern

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

// Color is a colour with values from 0 to 255. Make it with RGB, as it can get more fields.
type Color struct{ R, G, B uint8 }

// RGB is a colour for the fields that take one.
func RGB(r, g, b uint8) *Color { return &Color{r, g, b} }

func (c *Color) ink() ink { return colorOf(int(c.R), int(c.G), int(c.B)) }

// Run is a part of the text of a cell with a look of its own. What is empty is that of the cell.
type Run struct {
	Text   string
	Family string
	Style  string // as in SetFont, and "R" for a regular part of a bold cell
	Size   float64
	Color  *Color
	Link   string // a web address
}

// CellStyle is the look of cells. What is empty is that of the wider one: a cell has the style of its row, then that of
// its column, that of the table, and the font and the text colour of the document.
type CellStyle struct {
	Family string
	Style  string // as in SetFont, and "R" for a regular cell in a bold row
	Size   float64
	Color  *Color
	Fill   *Color
	// Align joins "L", "C", "R" or "J" with "T", "M" or "B". Without one of the first, a text goes to the side where it
	// starts: left, or right for Hebrew and Arabic. Without one of the others it is at the top.
	Align string
	// Border is "1" for all sides, some of "L", "T", "R" and "B", or "0" for none. A table without one has all.
	Border string
}

// TableCell is a cell with more than a plain text.
type TableCell struct {
	Text    string
	Runs    []Run // the text in parts with their own look, in place of Text
	ColSpan int   // how many columns it takes, 1 when 0
	RowSpan int   // how many rows it takes, 1 when 0
	Style   CellStyle
}

// Table is a table of a document. NewTable makes one. Set its fields before Draw.
type Table struct {
	// Style is the look of all cells.
	Style CellStyle
	// Columns has the look of the columns, from the first on.
	Columns []CellStyle
	// HeaderStyle is the look of the header.
	HeaderStyle CellStyle
	// Stripe fills every second row, except the header.
	Stripe *Color
	// BorderColor and BorderWidth are those of the borders. Without them, those of the document.
	BorderColor *Color
	BorderWidth float64
	// Width is that of the table when it has columns without a width. 0 goes to the right margin.
	Width float64
	// Padding is the space around the text of a cell. NewTable sets the cell margin of the document.
	Padding float64
	// LineHeight is the height of a line as a multiple of the font size. NewTable sets 1.25.
	LineHeight float64

	d      *Document
	widths []float64
	header []tableRow
	rows   []tableRow
}

type tableRow struct {
	style CellStyle
	cells []TableCell
}

// NewTable makes a table with columns of these widths. Columns with a width of 0 share what is left, by how much text
// they have, and without widths all columns do. In a column that is too narrow for a word, the word breaks.
func (d *Document) NewTable(widths ...float64) *Table {
	return &Table{d: d, widths: widths, Padding: d.cellMargin, LineHeight: 1.25}
}

// AddHeader adds a row to the header, which every page of the table repeats. See AddRow for the cells.
func (t *Table) AddHeader(cells ...any) {
	t.header = append(t.header, tableRow{cells: tableCells(cells)})
}

// AddRow adds a row. A cell is a TableCell, a Run, a []Run, or a value that is printed as fmt.Sprint does; a
// []string is a cell for each. Columns that a cell of a row above takes with its RowSpan are left out. Missing cells at the
// end are empty.
func (t *Table) AddRow(cells ...any) { t.AddStyledRow(CellStyle{}, cells...) }

// AddStyledRow is AddRow with a look for the row, for example for a bold sum.
func (t *Table) AddStyledRow(style CellStyle, cells ...any) {
	t.rows = append(t.rows, tableRow{style, tableCells(cells)})
}

func tableCells(values []any) []TableCell {
	cells := make([]TableCell, 0, len(values))
	for _, v := range values {
		var c TableCell
		switch v := v.(type) {
		case TableCell:
			c = v
		case *TableCell:
			if v != nil {
				c = *v
			}
		case Run:
			c.Runs = []Run{v}
		case []Run:
			c.Runs = v
		case []string:
			for _, text := range v {
				cells = append(cells, TableCell{Text: text})
			}
			continue
		case nil:
		default:
			c.Text = fmt.Sprint(v)
		}
		cells = append(cells, c)
	}
	return cells
}

const (
	horizontal = "LCRJ"
	vertical   = "TMB"
)

// over is the style s where it says something, and else base.
func (s CellStyle) over(base CellStyle) CellStyle {
	if s.Family != "" {
		base.Family = s.Family
	}
	if s.Style != "" {
		base.Style = s.Style
	}
	if s.Size != 0 {
		base.Size = s.Size
	}
	if s.Color != nil {
		base.Color = s.Color
	}
	if s.Fill != nil {
		base.Fill = s.Fill
	}
	if s.Border != "" {
		base.Border = strings.ToUpper(s.Border)
	}
	for _, kind := range []string{horizontal, vertical} { // each of the two directions on its own
		if s := strings.ToUpper(s.Align); strings.ContainsAny(s, kind) {
			base.Align = strings.Map(func(r rune) rune {
				if strings.ContainsRune(kind, r) {
					return -1
				}
				return r
			}, base.Align) + s[strings.IndexAny(s, kind):][:1]
		}
	}
	return base
}

// tableText is a paragraph of a cell: its runs one after another.
type tableText struct {
	text   string
	list   []char
	scales []float64
	runs   []Run // with nothing empty; the characters have their numbers
	starts []int // where each run starts in the text
}

// tableLine is a line of a cell.
type tableLine struct {
	line
	from   *tableText
	height float64
	size   float64 // of its largest font, in points
}

// tableBox is a cell in its place, or the part of it that is on a page.
type tableBox struct {
	col, cols, row, rows int
	style                CellStyle
	text                 []*tableText
	lines                []tableLine
}

// tableBlock are rows that belong together, because cells go over several of them.
type tableBlock struct {
	boxes   []*tableBox
	heights []float64 // of the rows
}

func sum(list []float64) (total float64) {
	for _, v := range list {
		total += v
	}
	return total
}

// Draw draws the table from the current position on, over as many pages as it needs. Then the position is below it, at
// the left margin.
//
// A row stays on one page when a page has room for it, and so do rows that a RowSpan joins. A table can be drawn again.
func (t *Table) Draw() {
	d := t.d
	if !d.onPage("a table") || !d.hasFont() {
		return
	}
	for name, v := range map[string]float64{
		"padding": t.Padding, "line height": t.LineHeight, "width": t.Width, "border width": t.BorderWidth,
	} {
		if !(v >= 0) || math.IsInf(v, 0) || v == 0 && name == "line height" {
			d.SetErrorf("pdfkern: a table with the %s %v is not possible", name, v)
			return
		}
	}
	saved := d.state
	columns := len(t.widths)
	if columns == 0 {
		columns = max(columnCount(t.header), columnCount(t.rows))
	}
	if columns > maxColumns {
		d.SetErrorf("pdfkern: a table has at most %d columns", maxColumns)
		return
	}
	header := t.place(t.header, columns, true)
	rows := t.place(t.rows, columns, false)
	widths := t.columnWidths(columns, slices.Concat(header, rows))
	for _, b := range slices.Concat(header, rows) {
		for _, box := range b.boxes {
			t.breakBox(box, sum(widths[box.col:box.col+box.cols]))
		}
		t.measure(b)
	}
	d.state = saved
	if d.err != nil {
		return
	}
	p := &tablePrinter{Table: t, widths: widths, header: header, pending: true, top: d.home, fresh: d.y <= d.home,
		canBreak: d.canBreak() && (d.autoBreak || d.acceptBreak != nil)}
	for _, b := range header {
		p.headerHeight += sum(b.heights)
	}
	for _, b := range rows {
		p.print(b)
	}
	if len(rows) == 0 {
		p.print(&tableBlock{})
	}
	p.drawBorders()
	d.x = d.left
}

const maxColumns = 10000

// columnCount is how many columns the rows need.
func columnCount(rows []tableRow) (columns int) {
	below := map[int]int{} // how many columns the cells take that end above a row
	open := 0              // columns that cells from above take
	for i, row := range rows {
		open -= below[i]
		n := open
		for _, c := range row.cells {
			span := max(c.ColSpan, 1)
			if n += span; n > maxColumns || span > maxColumns {
				return maxColumns + 1
			}
			if c.RowSpan > 1 && c.RowSpan < len(rows)-i {
				below[i+c.RowSpan] += span
			}
			if c.RowSpan > 1 {
				open += span
			}
		}
		columns = max(columns, n)
	}
	return columns
}

// place gives each cell its rows and columns, and puts rows that belong together in a block.
func (t *Table) place(rows []tableRow, columns int, header bool) []*tableBlock {
	kind := "row"
	if header {
		kind = "header row"
	}
	var blocks []*tableBlock
	taken := make([]int, columns) // how many rows from this one on a cell from above takes
	left := 0                     // how many more rows the block has
	for i, row := range rows {
		if left == 0 {
			blocks = append(blocks, &tableBlock{})
		}
		block := blocks[len(blocks)-1]
		at := len(block.heights)
		block.heights = append(block.heights, 0)
		cells := row.cells
		for col := 0; col < columns; {
			if taken[col] > 0 {
				col++
				continue
			}
			var c TableCell
			if len(cells) > 0 {
				c, cells = cells[0], cells[1:]
			}
			box := &tableBox{col: col, cols: max(c.ColSpan, 1), row: at, rows: min(max(c.RowSpan, 1), len(rows)-i)}
			for k := range box.cols {
				if col+k >= columns || taken[col+k] > 0 {
					t.d.SetErrorf("pdfkern: %s %d of the table has no room for a cell of %d columns", kind, i+1, box.cols)
					return nil
				}
				taken[col+k] = box.rows
			}
			left = max(left, box.rows)
			box.style = t.Style.over(CellStyle{Border: "1"})
			if col < len(t.Columns) {
				box.style = t.Columns[col].over(box.style)
			}
			if header {
				box.style = t.HeaderStyle.over(box.style)
			} else if i%2 == 1 && t.Stripe != nil {
				box.style.Fill = t.Stripe
			}
			box.style = c.Style.over(row.style.over(box.style))
			box.text = t.d.tableTexts(c, box.style)
			block.boxes = append(block.boxes, box)
			col += box.cols
		}
		if len(cells) > 0 {
			t.d.SetErrorf("pdfkern: %s %d of the table has %d cells too many", kind, i+1, len(cells))
			return nil
		}
		left--
		for k := range taken {
			taken[k] = max(taken[k]-1, 0)
		}
	}
	return blocks
}

// tableTexts finds the glyphs of the text of a cell.
func (d *Document) tableTexts(c TableCell, style CellStyle) []*tableText {
	runs := c.Runs
	if len(runs) == 0 {
		runs = []Run{{Text: c.Text}}
	}
	base := CellStyle{Family: d.family, Style: d.style, Size: d.fontSize}
	base = style.over(base)
	saved := d.state
	defer func() { d.state = saved }()
	list := []*tableText{{}}
	for _, r := range runs {
		look := CellStyle{Family: r.Family, Style: r.Style, Size: r.Size, Color: r.Color}.over(base)
		r.Family, r.Style, r.Size, r.Color = look.Family, strings.ReplaceAll(strings.ToUpper(look.Style), "R", ""), look.Size, look.Color
		if !(r.Size > 0) || math.IsInf(r.Size, 0) {
			d.SetErrorf("pdfkern: the font size %v is not possible", r.Size)
			return nil
		}
		if d.SetFont(r.Family, r.Style, r.Size); d.err != nil {
			return nil
		}
		for i, part := range strings.Split(strings.ReplaceAll(r.Text, "\r", ""), "\n") {
			if i > 0 {
				list = append(list, &tableText{})
			}
			t := list[len(list)-1]
			r.Text = part
			for _, c := range d.glyphs(part) {
				c.at, c.run = c.at+len(t.text), len(t.runs)
				t.list = append(t.list, c)
			}
			t.starts, t.runs, t.text = append(t.starts, len(t.text)), append(t.runs, r), t.text+part
		}
	}
	for _, t := range list { // all runs together: letters join, and mixed directions have one order
		t.list = d.shape(t.list)
		t.scales = make([]float64, len(t.list))
		for i, c := range t.list {
			t.scales[i] = t.runs[c.run].Size / saved.fontSize
		}
	}
	return list
}

// extent is the width of the longest word of a text, and that of the whole text.
func (d *Document) extent(t *tableText) (word, all float64) {
	width, before := 0.0, rune(0)
	for i, c := range t.list {
		more := d.units(c.count+c.kern) * t.scales[i]
		all += more
		r := []rune(t.text[c.at:min(len(t.text), c.at+4)])[0]
		if r == ' ' || i > 0 && d.breaks(before, r) {
			width = 0
		}
		if r != ' ' {
			width += more
		}
		word, before = max(word, width), r
	}
	return word, all
}

// columnWidths shares the width of the table between the columns without one.
func (t *Table) columnWidths(columns int, blocks []*tableBlock) []float64 {
	d := t.d
	widths := make([]float64, columns)
	copy(widths, t.widths)
	auto := 0
	for _, w := range widths {
		if !(w >= 0) || math.IsInf(w, 0) {
			d.SetErrorf("pdfkern: a column of the width %v is not possible", w)
			return widths
		}
		if w == 0 {
			auto++
		}
	}
	if auto == 0 || d.err != nil {
		return widths
	}
	free := t.Width
	if free == 0 {
		free = d.w - d.right - d.x
	}
	if free -= sum(widths); !(free > 0) {
		d.SetErrorf("pdfkern: the table has no room for its columns without a width")
		return widths
	}
	least, most := make([]float64, columns), make([]float64, columns) // for the longest word, and for the whole text
	for i, w := range widths {
		if w == 0 {
			least[i], most[i] = 2*t.Padding, 2*t.Padding
		}
	}
	for _, wide := range []bool{false, true} { // cells of one column first
		for _, b := range blocks {
			for _, box := range b.boxes {
				if (box.cols > 1) != wide {
					continue
				}
				share := 0.0 // of a wide cell between its columns without a width
				for _, w := range widths[box.col : box.col+box.cols] {
					if w == 0 {
						share++
					}
				}
				if share == 0 {
					continue
				}
				word, all := 0.0, 0.0
				for _, text := range box.text {
					w, a := d.extent(text)
					word, all = max(word, w), max(all, a)
				}
				grow := func(list []float64, need float64) {
					has := 0.0
					for i := box.col; i < box.col+box.cols; i++ {
						has += max(widths[i], list[i])
					}
					if need += 2 * t.Padding; need <= has {
						return
					}
					for i := box.col; i < box.col+box.cols; i++ {
						if widths[i] == 0 {
							list[i] += (need - has) / share
						}
					}
				}
				grow(least, word)
				grow(most, all)
			}
		}
	}
	low, high := sum(least), sum(most)
	for i, w := range widths {
		switch {
		case w > 0:
		case high <= free: // all texts fit in one line
			widths[i] = most[i] + (free-high)*share(most[i], high, auto)
		case low <= free:
			widths[i] = least[i] + (free-low)*(most[i]-least[i])/(high-low)
		default: // some words must break
			widths[i] = free * share(least[i], low, auto)
		}
	}
	return widths
}

// share is a part of a whole, or an equal one of n parts when the whole is nothing.
func share(part, whole float64, n int) float64 {
	if whole > 0 {
		return part / whole
	}
	return 1 / float64(n)
}

func (t *Table) breakBox(box *tableBox, width float64) {
	d := t.d
	limit := (width-2*t.Padding)*d.k*1000/d.fontSize + 1e-6
	for _, text := range box.text {
		for _, l := range d.breakLines(text.text, text.list, text.scales, limit, limit) {
			out := tableLine{line: l, from: text}
			for _, c := range l.list {
				out.size = max(out.size, text.runs[c.run].Size)
			}
			if out.size == 0 { // an empty line
				k := len(text.runs) - 1
				for k > 0 && text.starts[k] > l.at {
					k--
				}
				out.size = text.runs[k].Size
			}
			out.height = out.size / d.k * t.LineHeight
			box.lines = append(box.lines, out)
		}
	}
}

func (t *Table) height(lines []tableLine) float64 {
	h := 2 * t.Padding
	for _, l := range lines {
		h += l.height
	}
	return h
}

// measure finds the heights of the rows of a block.
func (t *Table) measure(b *tableBlock) {
	clear(b.heights)
	boxes := slices.Clone(b.boxes)
	slices.SortStableFunc(boxes, func(x, y *tableBox) int { return x.rows - y.rows })
	for _, box := range boxes {
		rows := b.heights[box.row : box.row+box.rows]
		if more := t.height(box.lines) - sum(rows); more > 0 {
			rows[len(rows)-1] += more
		}
	}
}

// split cuts a block so that the first part is not higher than room. It cuts between two rows, or through a row that is
// the first one or higher than a page. With force, each cell of a first row gives at least a line to it. It is not ok
// when that would leave a cell with a text empty on the first page.
func (t *Table) split(b *tableBlock, room, page float64, force bool) (first, rest *tableBlock, ok bool) {
	k, height := 0, 0.0 // the rows that fit
	for k < len(b.heights) && height+b.heights[k] <= room+1e-6 {
		height += b.heights[k]
		k++
	}
	rows := k
	through := k == 0
	if k > 0 && k < len(b.heights) && b.heights[k] > page {
		through = !slices.ContainsFunc(b.boxes, func(box *tableBox) bool { // each cell of the row has room for a line
			return box.row == k && len(box.lines) > 0 && t.height(box.lines[:1]) > room-height
		})
	}
	if through {
		rows, height = k+1, room
	}
	first = &tableBlock{heights: make([]float64, rows)}
	rest = &tableBlock{heights: make([]float64, len(b.heights)-k)}
	moved := k > 0
	for _, box := range b.boxes {
		switch {
		case box.row+box.rows <= k:
			first.boxes = append(first.boxes, box)
			continue
		case box.row >= rows:
			below := *box
			below.row -= k
			rest.boxes = append(rest.boxes, &below)
			continue
		}
		space := height - sum(b.heights[:box.row]) + 1e-6
		n := 0
		for n < len(box.lines) && t.height(box.lines[:n+1]) <= space {
			n++
		}
		if n == 0 && len(box.lines) > 0 && k == 0 {
			if !force {
				return nil, nil, false
			}
			n = 1
		}
		moved = moved || n > 0
		above, below := *box, *box
		above.lines, above.rows = box.lines[:n], rows-box.row
		below.lines, below.row, below.rows = box.lines[n:], 0, box.row+box.rows-k
		for _, part := range []*tableBox{&above, &below} {
			part.style = CellStyle{Align: "T"}.over(part.style)
		}
		first.boxes, rest.boxes = append(first.boxes, &above), append(rest.boxes, &below)
	}
	t.measure(first)
	t.measure(rest)
	return first, rest, moved
}

// tablePrinter draws the blocks of a table on the pages.
type tablePrinter struct {
	*Table
	widths       []float64
	header       []*tableBlock
	headerHeight float64
	pending      bool // the header is not drawn yet on this page
	canBreak     bool
	fresh        bool    // nothing of the table is on this page, and nothing else can make room
	top          float64 // where the table starts on a new page
	borders      []tableBorder
}

type tableBorder struct {
	x, y, w, h float64
	sides      string
}

func (p *tablePrinter) print(b *tableBlock) {
	d := p.d
	for d.err == nil {
		head := 0.0
		if p.pending {
			head = p.headerHeight
		}
		room, height := d.PageBreakTrigger()-d.y-head, sum(b.heights)
		if !p.canBreak || height <= room+1e-6 {
			p.draw(b)
			return
		}
		page := d.PageBreakTrigger() - p.top - p.headerHeight
		if !p.fresh && height <= page { // it fits on the next page
			p.nextPage()
			continue
		}
		if p.fresh && room <= 0 {
			d.SetErrorf("pdfkern: the page has no room for the table below the headers")
			return
		}
		first, rest, ok := p.split(b, room, page, p.fresh)
		switch {
		case ok && p.fresh && len(rest.heights) == 1 && !slices.ContainsFunc(rest.boxes, func(box *tableBox) bool { return len(box.lines) > 0 }):
			p.draw(first) // only padding is left
			return
		case ok:
			p.draw(first)
			b = rest
			p.nextPage()
		case p.fresh: // not even the padding fits
			p.draw(b)
			return
		default:
			p.nextPage()
		}
	}
}

func (p *tablePrinter) nextPage() {
	d := p.d
	borders := p.borders
	p.drawBorders()
	page, x, y := d.page, d.x, d.y
	d.nextPart()
	if d.page == page && d.x == x && d.y == y { // the program does not want a page break
		p.canBreak, p.borders = false, borders // the next row can cover them
		return
	}
	p.pending, p.fresh, p.top = true, true, d.y
}

// draw draws a block, and the header before it when the page has none.
func (p *tablePrinter) draw(b *tableBlock) {
	if p.pending {
		p.pending = false
		for _, h := range p.header {
			p.drawBlock(h)
		}
	}
	p.drawBlock(b)
	p.fresh = false
}

func (p *tablePrinter) drawBlock(b *tableBlock) {
	d := p.d
	saved := d.state
	place := func(box *tableBox) (x, y, w, h float64) {
		return d.x + sum(p.widths[:box.col]), d.y + sum(b.heights[:box.row]),
			sum(p.widths[box.col : box.col+box.cols]), sum(b.heights[box.row : box.row+box.rows])
	}
	for _, box := range b.boxes {
		if box.style.Fill != nil {
			x, y, w, h := place(box)
			d.fill = box.style.Fill.ink()
			d.putColor(d.fill, "rg")
			d.Rect(x, y, w, h, "F")
		}
	}
	for _, box := range b.boxes {
		x, y, w, h := place(box)
		p.drawText(box, x, y, w, h)
	}
	d.state = saved
	d.putState()
	for _, box := range b.boxes {
		x, y, w, h := place(box)
		p.borders = append(p.borders, tableBorder{x, y, w, h, box.style.Border})
	}
	d.y += sum(b.heights)
	if n := len(b.heights); n > 0 {
		d.lastHeight = b.heights[n-1]
	}
}

// drawBorders draws the borders of the cells on this page, above the fillings of their neighbours.
func (p *tablePrinter) drawBorders() {
	d := p.d
	saved := d.state
	if p.BorderColor != nil {
		d.draw = p.BorderColor.ink()
	}
	if p.BorderWidth > 0 {
		d.lineWidth = p.BorderWidth
	}
	if len(d.dash) == 0 {
		d.lineCap = 2 // the corners are closed
	}
	d.putState()
	for _, b := range p.borders {
		if b.sides == "1" {
			d.Rect(b.x, b.y, b.w, b.h, "D")
			continue
		}
		for _, side := range b.sides {
			switch side {
			case 'L':
				d.Line(b.x, b.y, b.x, b.y+b.h)
			case 'T':
				d.Line(b.x, b.y, b.x+b.w, b.y)
			case 'R':
				d.Line(b.x+b.w, b.y, b.x+b.w, b.y+b.h)
			case 'B':
				d.Line(b.x, b.y+b.h, b.x+b.w, b.y+b.h)
			}
		}
	}
	p.borders = nil
	d.state = saved
	d.putState()
}

func (p *tablePrinter) drawText(box *tableBox, x, y, w, h float64) {
	d := p.d
	free := h - p.height(box.lines)
	y += p.Padding
	switch {
	case strings.Contains(box.style.Align, "M"):
		y += free / 2
	case strings.Contains(box.style.Align, "B"):
		y += free
	}
	base := d.state
	defer func() { d.state = base }()
	for _, l := range box.lines {
		// The whole line has one order from left to right, and each piece of it is of one run.
		list := make([]char, 0, len(l.list)+1)
		if l.mark != "" {
			list = append(list, char{r: []rune(l.mark)[0], font: d.font, hidden: true})
		}
		start := len(list)
		if list = append(list, l.list...); len(list) > start {
			list[start].kern = 0
		}
		list = d.visual(list)
		width, spaces := 0.0, 0
		for _, c := range list {
			width += float64(c.count+c.kern) * l.from.runs[c.run].Size / 1000 / d.k
			if c.r == ' ' {
				spaces++
			}
		}
		backwards := l.mark == string(rightToLeft)
		at, gap, room := x+p.Padding, 0.0, w-2*p.Padding
		switch align := box.style.Align; {
		case strings.Contains(align, "C"):
			at += (room - width) / 2
		case strings.Contains(align, "R"), backwards && !strings.Contains(align, "L") && !(strings.Contains(align, "J") && l.full):
			at += room - width
		case strings.Contains(align, "J") && l.full && spaces > 0:
			gap = (room - width) / float64(spaces)
		}
		for len(list) > 0 {
			n, spaces := 0, 0
			for ; n < len(list) && list[n].run == list[0].run; n++ {
				if list[n].r == ' ' {
					spaces++
				}
			}
			r := l.from.runs[list[0].run]
			d.SetFont(r.Family, r.Style, r.Size)
			if d.text = base.text; r.Color != nil {
				d.text = r.Color.ink()
			}
			d.showChars(at, y+0.5*l.height+0.3*l.size/d.k, list[:n], gap*d.k*1000/r.Size)
			wide := d.units(widthOf(list[:n])) + gap*float64(spaces)
			if r.Link != "" {
				d.addLink(at, y, wide, l.height, 0, r.Link)
			}
			at += wide
			list = list[n:]
		}
		y += l.height
	}
}
