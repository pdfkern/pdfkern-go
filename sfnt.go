package pdfkern

import (
	"encoding/binary"
	"errors"
	"fmt"
	"maps"
	"math"
	"math/bits"
	"slices"
	"sort"
)

// table is a table of a font file. A read outside of it gives 0, so that a damaged font cannot stop the program.
type table []byte

func (t table) u16(at int) int {
	if at < 0 || at+2 > len(t) {
		return 0
	}
	return int(binary.BigEndian.Uint16(t[at:]))
}

func (t table) i16(at int) int { return int(int16(t.u16(at))) }

func (t table) u32(at int) int { return t.u16(at)<<16 | t.u16(at+2) }

// part is t[from:to], or nothing when that is outside the table.
func (t table) part(from, to int) table {
	if from < 0 || to < from || to > len(t) {
		return nil
	}
	return t[from:to]
}

// trueType is a parsed TrueType font.
type trueType struct {
	tables    map[string]table
	chars     table // the subtable of cmap that is used
	wide      bool  // chars has format 12, else format 4
	unitsPer  int
	glyphs    int
	metrics   int // the number of entries of hmtx that have a width
	longLoca  bool
	ascent    int // in 1/1000 of the size, as are the next ones
	descent   int
	capHeight int
	box       [4]int
	angle     float64
	fixed     bool
	bold      bool
	underAt   int
	underSize int
	psName    string
	onLetters []table        // the subtables of GPOS that put a mark on a letter
	onMarks   []table        // and on another mark
	pairs     [][]table      // the subtables of GPOS that kern, by lookup
	oldPairs  []table        // the subtables of the older table kern, for a font without them
	kerned    map[[2]int]int // the results of kern
}

func parseTrueType(data []byte) (*trueType, error) {
	file := table(data)
	base := 0
	if string(file.part(0, 4)) == "ttcf" { // a collection: take its first font
		base = file.u32(12)
	}
	switch string(file.part(base, base+4)) {
	case "\x00\x01\x00\x00", "true":
	case "OTTO":
		return nil, errors.New("OpenType fonts with PostScript outlines (CFF) are not supported, use a TrueType font")
	default:
		return nil, errors.New("not a TrueType font")
	}
	f := &trueType{tables: map[string]table{}}
	for i := range file.u16(base + 4) {
		entry := base + 12 + 16*i
		at, size := file.u32(entry+8), file.u32(entry+12)
		f.tables[string(file.part(entry, entry+4))] = file.part(at, at+size)
	}
	for _, tag := range []string{"cmap", "glyf", "head", "hhea", "hmtx", "loca", "maxp"} {
		if len(f.tables[tag]) == 0 {
			return nil, fmt.Errorf("the font has no table %s", tag)
		}
	}
	if f.tables["OS/2"].u16(8)&0xF == 2 {
		return nil, errors.New("the font does not allow to embed it in a document")
	}
	head, hhea := f.tables["head"], f.tables["hhea"]
	f.unitsPer = head.u16(18)
	f.glyphs, f.metrics = f.tables["maxp"].u16(4), hhea.u16(34)
	f.longLoca = head.u16(50) == 1
	entry := 2
	if f.longLoca {
		entry = 4
	}
	if len(head) < 54 || f.unitsPer == 0 || f.glyphs == 0 || f.metrics == 0 || f.metrics > f.glyphs ||
		len(f.tables["hmtx"]) < 4*f.metrics || len(f.tables["loca"]) < entry*(f.glyphs+1) {
		return nil, errors.New("the font is damaged")
	}
	for g, end := 0, 0; g <= f.glyphs; g++ { // else a small font could repeat a large outline
		start := end
		if end = 2 * f.tables["loca"].u16(2*g); f.longLoca {
			end = f.tables["loca"].u32(4 * g)
		}
		if end < start {
			return nil, errors.New("the font is damaged")
		}
	}
	for i := range f.box {
		f.box[i] = f.scale(head.i16(36 + 2*i))
	}
	f.ascent, f.descent = f.scale(hhea.i16(4)), f.scale(hhea.i16(6))
	f.bold = head.u16(44)&1 != 0
	f.capHeight = f.ascent
	if os2 := f.tables["OS/2"]; os2.u16(0) >= 2 && os2.i16(88) > 0 {
		f.capHeight = f.scale(os2.i16(88))
	}
	post := f.tables["post"]
	f.angle = float64(int32(uint32(post.u32(4)))) / 65536
	f.fixed = post.u32(12) != 0
	f.underAt, f.underSize = f.scale(post.i16(8)), f.scale(post.i16(10))
	if f.underSize <= 0 {
		f.underAt, f.underSize = -100, 50
	}
	f.psName = f.readName()
	f.findPositions()
	return f, f.findChars()
}

// scale is v in 1/1000 of the font size.
func (f *trueType) scale(v int) int { return int(math.Round(float64(v) * 1000 / float64(f.unitsPer))) }

// findChars picks the Unicode table of the font, the one with all planes when there is one.
func (f *trueType) findChars() error {
	cmap := f.tables["cmap"]
	for i := range cmap.u16(2) {
		platform, encoding, at := cmap.u16(4+8*i), cmap.u16(6+8*i), cmap.u32(8+8*i)
		if platform != 0 && (platform != 3 || encoding != 1 && encoding != 10) || platform == 0 && encoding == 5 {
			continue
		}
		switch cmap.u16(at) {
		case 12:
			f.chars, f.wide = cmap.part(at, len(cmap)), true
			return nil
		case 4:
			f.chars = cmap.part(at, len(cmap))
		}
	}
	if f.chars == nil {
		return errors.New("the font has no Unicode character table")
	}
	return nil
}

// glyph is the number of the glyph of r, or 0 when the font has none.
func (f *trueType) glyph(r rune) int {
	c, t, g := int(r), f.chars, 0
	if f.wide {
		n := min(t.u32(12), len(t)/12)
		i := sort.Search(n, func(i int) bool { return t.u32(16+12*i+4) >= c })
		if at := 16 + 12*i; i < n && c >= t.u32(at) {
			g = t.u32(at+8) + c - t.u32(at)
		}
	} else if c <= 0xFFFF {
		n := t.u16(6) / 2
		i := sort.Search(n, func(i int) bool { return t.u16(14+2*i) >= c })
		start := t.u16(16 + 2*n + 2*i)
		if i < n && c >= start {
			delta, at := t.u16(16+4*n+2*i), 16+6*n+2*i
			if offset := t.u16(at); offset == 0 {
				g = (c + delta) & 0xFFFF
			} else if g = t.u16(at + offset + 2*(c-start)); g != 0 {
				g = (g + delta) & 0xFFFF
			}
		}
	}
	if g >= f.glyphs {
		return 0
	}
	return g
}

// width is the width of a glyph in 1/1000 of the size.
func (f *trueType) width(glyph int) int {
	return f.scale(f.tables["hmtx"].u16(4 * min(glyph, f.metrics-1)))
}

// outline is the drawing of a glyph.
func (f *trueType) outline(glyph int) table {
	loca := f.tables["loca"]
	if f.longLoca {
		return f.tables["glyf"].part(loca.u32(4*glyph), loca.u32(4*glyph+4))
	}
	return f.tables["glyf"].part(2*loca.u16(2*glyph), 2*loca.u16(2*glyph+2))
}

// part is a glyph in a composite one.
type part struct {
	glyph, x, y int
	moved       bool // x and y are all that changes it
}

// parts are the glyphs that an outline is made of, when it is a composite one.
func parts(outline table) []part {
	if outline.i16(0) >= 0 {
		return nil
	}
	var list []part
	for at := 10; at+4 <= len(outline); {
		flags := outline.u16(at)
		p := part{glyph: outline.u16(at + 2), moved: flags&2 != 0 && flags&0xC8 == 0}
		if flags&1 != 0 { // two words instead of two bytes
			p.x, p.y = outline.i16(at+4), outline.i16(at+6)
			at += 2
		} else {
			both := outline.u16(at + 4)
			p.x, p.y = int(int8(both>>8)), int(int8(both))
		}
		list = append(list, p)
		at += 6
		switch {
		case flags&8 != 0: // one scale
			at += 2
		case flags&0x40 != 0: // x and y scale
			at += 4
		case flags&0x80 != 0: // a matrix
			at += 8
		}
		if flags&0x20 == 0 { // no more parts
			break
		}
	}
	return list
}

// subset is a font file with only the glyphs of used. The glyphs keep their numbers.
func (f *trueType) subset(used []int) []byte {
	keep := map[int]bool{0: true}
	todo := append([]int{0}, used...)
	last := 0
	for len(todo) > 0 {
		g := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		keep[g] = true
		last = max(last, g)
		for _, part := range parts(f.outline(g)) {
			if part.glyph < f.glyphs && !keep[part.glyph] {
				keep[part.glyph] = true
				todo = append(todo, part.glyph)
			}
		}
	}
	count := last + 1
	var glyf, hmtx []byte
	loca := make([]byte, 0, 4*count+4)
	for g := range count {
		loca = binary.BigEndian.AppendUint32(loca, uint32(len(glyf)))
		advance, side := 0, 0
		if keep[g] {
			glyf = append(glyf, f.outline(g)...)
			for len(glyf)%4 != 0 {
				glyf = append(glyf, 0)
			}
			table := f.tables["hmtx"]
			advance, side = table.u16(4*min(g, f.metrics-1)), table.u16(4*g+2)
			if g >= f.metrics {
				side = table.u16(4*f.metrics + 2*(g-f.metrics))
			}
		}
		hmtx = binary.BigEndian.AppendUint16(hmtx, uint16(advance))
		hmtx = binary.BigEndian.AppendUint16(hmtx, uint16(side))
	}
	loca = binary.BigEndian.AppendUint32(loca, uint32(len(glyf)))
	head, hhea, maxp := slices.Clone(f.tables["head"]), slices.Clone(f.tables["hhea"]), slices.Clone(f.tables["maxp"])
	binary.BigEndian.PutUint32(head[8:], 0)  // the checksum, set below
	binary.BigEndian.PutUint16(head[50:], 1) // loca has 4 bytes for each glyph
	binary.BigEndian.PutUint16(hhea[34:], uint16(count))
	binary.BigEndian.PutUint16(maxp[4:], uint16(count))
	tables := map[string][]byte{"glyf": glyf, "head": head, "hhea": hhea, "hmtx": hmtx, "loca": loca, "maxp": maxp}
	for _, tag := range []string{"cvt ", "fpgm", "prep"} { // the hinting
		if t := f.tables[tag]; len(t) > 0 {
			tables[tag] = t
		}
	}
	return joinTables(tables)
}

func checksum(data []byte) uint32 {
	var sum uint32
	for len(data) >= 4 {
		sum += binary.BigEndian.Uint32(data)
		data = data[4:]
	}
	var rest [4]byte
	copy(rest[:], data)
	return sum + binary.BigEndian.Uint32(rest[:])
}

func joinTables(tables map[string][]byte) []byte {
	tags := make([]string, 0, len(tables))
	for tag := range tables {
		tags = append(tags, tag)
	}
	slices.Sort(tags)
	n := len(tags)
	power := 0
	for 2<<power <= n {
		power++
	}
	out := []byte{0, 1, 0, 0}
	for _, v := range []int{n, 16 << power, power, 16*n - 16<<power} {
		out = binary.BigEndian.AppendUint16(out, uint16(v))
	}
	at, headAt := 12+16*n, 0
	for _, tag := range tags {
		t := tables[tag]
		if tag == "head" {
			headAt = at
		}
		out = append(out, tag...)
		for _, v := range []uint32{checksum(t), uint32(at), uint32(len(t))} {
			out = binary.BigEndian.AppendUint32(out, v)
		}
		at += (len(t) + 3) &^ 3
	}
	for _, tag := range tags {
		out = append(out, tables[tag]...)
		for len(out)%4 != 0 {
			out = append(out, 0)
		}
	}
	binary.BigEndian.PutUint32(out[headAt+8:], 0xB1B0AFBA-checksum(out))
	return out
}

// readName is the PostScript name of the font, or "Font".
func (f *trueType) readName() string {
	t := f.tables["name"]
	for i := range t.u16(2) {
		at := 6 + 12*i
		if t.u16(at+6) != 6 {
			continue
		}
		from := t.u16(4) + t.u16(at+10)
		var out []byte
		for _, c := range t.part(from, from+t.u16(at+8)) {
			if c > ' ' && c < 0x7F && !isDelimiter(c) { // also drops the zero bytes of UTF-16
				out = append(out, c)
			}
		}
		if len(out) > 0 {
			return string(out)
		}
	}
	return "Font"
}

// findPositions reads from GPOS where the marks go and which letters move closer together.
func (f *trueType) findPositions() {
	kerning := map[int][]table{} // by the number of the lookup
	defer func() {
		for _, index := range slices.Sorted(maps.Keys(kerning)) {
			f.pairs = append(f.pairs, kerning[index])
		}
		if f.pairs == nil {
			f.findOldPairs()
		}
	}()
	gpos := f.tables["GPOS"]
	features, lookups := gpos.u16(6), gpos.u16(8)
	seen := map[int]bool{}
	steps, subtables := 0, 0 // a damaged font could repeat its lists
	for i := range gpos.u16(features) {
		record := features + 2 + 6*i
		if tag := string(gpos.part(record, record+4)); tag != "mark" && tag != "mkmk" && tag != "kern" {
			continue
		}
		feature := features + gpos.u16(record+4)
		for k := range gpos.u16(feature + 2) {
			if steps++; steps > 100_000 {
				return
			}
			index := gpos.u16(feature + 4 + 2*k)
			if seen[index] || index >= gpos.u16(lookups) {
				continue
			}
			seen[index] = true
			lookup := lookups + gpos.u16(lookups+2+2*index)
			for n := range gpos.u16(lookup + 4) {
				if steps++; steps > 100_000 {
					return
				}
				kind, at := gpos.u16(lookup), lookup+gpos.u16(lookup+6+2*n)
				if kind == 9 { // the subtable is far away
					kind, at = gpos.u16(at+2), at+gpos.u32(at+4)
				}
				sub := gpos.part(at, len(gpos))
				if subtables++; subtables > 1000 { // more than any font has: it is damaged
					return
				}
				switch {
				case sub == nil:
				case kind == 2:
					kerning[index] = append(kerning[index], sub)
				case kind == 4:
					f.onLetters = append(f.onLetters, sub)
				case kind == 6:
					f.onMarks = append(f.onMarks, sub)
				}
			}
		}
	}
}

// covered is the index of a glyph in a coverage table, or -1.
func covered(t table, glyph int) int {
	n := t.u16(2)
	switch t.u16(0) {
	case 1:
		i := sort.Search(n, func(i int) bool { return t.u16(4+2*i) >= glyph })
		if i < n && t.u16(4+2*i) == glyph {
			return i
		}
	case 2:
		i := sort.Search(n, func(i int) bool { return t.u16(4+6*i+2) >= glyph })
		if start := t.u16(4 + 6*i); i < n && glyph >= start {
			return t.u16(4+6*i+4) + glyph - start
		}
	}
	return -1
}

// attach is how far the origin of a mark is from that of the glyph that it is on.
func (f *trueType) attach(list []table, on, mark int) (x, y int, ok bool) {
	for _, t := range list {
		m := covered(t.part(t.u16(2), len(t)), mark)
		if m < 0 {
			continue
		}
		b := covered(t.part(t.u16(4), len(t)), on)
		marks, classes, anchors := t.u16(8), t.u16(6), t.u16(10)
		class := t.u16(marks + 2 + 4*m)
		if b < 0 || class >= classes {
			continue
		}
		anchor := t.u16(anchors + 2 + 2*(b*classes+class))
		if anchor == 0 {
			continue
		}
		from, to := marks+t.u16(marks+4+4*m), anchors+anchor
		return f.scale(t.i16(to+2) - t.i16(from+2)), f.scale(t.i16(to+4) - t.i16(from+4)), true
	}
	return 0, 0, false
}

// lines are the boxes (left, bottom, right, top) of the closed lines of a glyph that is not a composite one.
func lines(outline table) [][4]int {
	count := max(0, outline.i16(0))
	points := outline.u16(10+2*count-2) + 1
	at := 10 + 2*count + 2 + outline.u16(10+2*count)      // after the hinting
	if count == 0 || points > 4000 || at > len(outline) { // so many are not a letter, and take long
		return nil
	}
	flags := make([]int, 0, points)
	for len(flags) < points && at < len(outline) {
		flag, times := int(outline[at]), 1
		if at++; flag&8 != 0 && at < len(outline) {
			times += int(outline[at])
			at++
		}
		for range times {
			flags = append(flags, flag)
		}
	}
	if len(flags) != points {
		return nil
	}
	read := func(short, same int) []int { // the numbers of one direction
		list, v := make([]int, points), 0
		for i, flag := range flags {
			switch {
			case flag&short != 0 && at < len(outline):
				if flag&same != 0 {
					v += int(outline[at])
				} else {
					v -= int(outline[at])
				}
				at++
			case flag&(short|same) == 0:
				v += outline.i16(at)
				at += 2
			}
			list[i] = v
		}
		return list
	}
	xs := read(2, 16)
	ys := read(4, 32)
	var boxes [][4]int
	for i, from := 0, 0; i < count; i++ {
		to := outline.u16(10+2*i) + 1
		if to <= from || to > points {
			return nil
		}
		x, y := xs[from:to], ys[from:to]
		boxes = append(boxes, [4]int{slices.Min(x), slices.Min(y), slices.Max(x), slices.Max(y)})
		from = to
	}
	return boxes
}

// moved is how far box is from the one of list with the same size, give or take less than limit.
func moved(box [4]int, list [][4]int, limit int) (x, y int, ok bool) {
	for _, b := range list {
		wide, high := b[2]-b[0]-box[2]+box[0], b[3]-b[1]-box[3]+box[1]
		if off := max(wide, -wide, high, -high); off < limit {
			limit, x, y, ok = off, b[0]-box[0], b[1]-box[1], true
		}
	}
	return x, y, ok
}

// placeIn is how far the origin of a mark is from that of the letter it is on, as in the glyph both that draws the two.
func (f *trueType) placeIn(both, letter, mark int) (x, y int, ok bool) {
	list, own := parts(f.outline(both)), f.outline(mark)
	if both == 0 || len(own) == 0 {
		return 0, 0, false
	}
	if list == nil { // one drawing: the mark and the letter are the lines in it that have their size
		drawing, limit := lines(f.outline(both)), (own.i16(6)-own.i16(2))/4
		x, y, ok = moved([4]int{own.i16(2), own.i16(4), own.i16(6), own.i16(8)}, drawing, limit)
		var body [4]int
		for _, box := range lines(f.outline(letter)) {
			if (box[2]-box[0])*(box[3]-box[1]) > (body[2]-body[0])*(body[3]-body[1]) {
				body = box
			}
		}
		dx, dy, _ := moved(body, drawing, limit) // a narrow letter makes room for the mark
		return f.scale(x - dx), f.scale(y - dy), ok
	}
	if len(list) == 2 && list[1].glyph == letter {
		slices.Reverse(list)
	}
	if len(list) != 2 || list[0].glyph != letter || !list[0].moved || !list[1].moved {
		return 0, 0, false
	}
	drawn := f.outline(list[1].glyph) // often another glyph that looks the same
	if len(drawn) == 0 {
		return 0, 0, false
	}
	x = list[1].x - list[0].x + drawn.i16(2) - own.i16(2)
	y = list[1].y - list[0].y + drawn.i16(4) - own.i16(4)
	return f.scale(x), f.scale(y), true
}

// findOldPairs reads the table kern.
func (f *trueType) findOldPairs() {
	t := f.tables["kern"]
	if t.u16(0) != 0 {
		return
	}
	for at, n := 4, min(t.u16(2), 100); n > 0; n-- {
		size, coverage := t.u16(at+2), t.u16(at+4)
		if coverage == 1 { // format 0: horizontal distances of pairs
			f.oldPairs = append(f.oldPairs, t.part(at+6, len(t))) // the size overflows in fonts with many pairs
		}
		at += size
	}
}

// kern is how much further apart than their widths two glyphs stand, in 1/1000 of the size. It is mostly negative.
func (f *trueType) kern(first, second int) int {
	if f.pairs == nil && f.oldPairs == nil {
		return 0
	}
	key := [2]int{first, second}
	v, ok := f.kerned[key]
	if !ok {
		if f.kerned == nil {
			f.kerned = map[[2]int]int{}
		}
		v = f.scale(f.findKern(first, second))
		f.kerned[key] = v
	}
	return v
}

func (f *trueType) findKern(first, second int) int {
	for _, lookup := range f.pairs {
		for _, t := range lookup { // the first subtable that knows the pair decides
			v, ok := pairDistance(t, first, second)
			if v != 0 {
				return v
			}
			if ok {
				break
			}
		}
	}
	for _, t := range f.oldPairs {
		n := min(t.u16(0), (len(t)-8)/6)
		key := first<<16 | second
		if i := sort.Search(n, func(i int) bool { return t.u32(8+6*i) >= key }); i < n && t.u32(8+6*i) == key {
			return t.i16(8 + 6*i + 4)
		}
	}
	return 0
}

// pairDistance is the distance of a pair in a subtable of GPOS, and whether the subtable knows the pair.
func pairDistance(t table, first, second int) (int, bool) {
	index := covered(t.part(t.u16(2), len(t)), first)
	if index < 0 {
		return 0, false
	}
	size := func(format int) int { return 2 * bits.OnesCount(uint(format&0xFF)) }
	format := t.u16(4) // which values a pair has: the distance is the bit 4, after the two of a shift
	values, all := size(format&3), size(format)+size(t.u16(6))
	distance := func(at int) int {
		if format&4 == 0 {
			return 0
		}
		return t.i16(at + values)
	}
	switch t.u16(0) {
	case 1: // a list for each first glyph
		set := t.part(t.u16(10+2*index), len(t))
		n, record := set.u16(0), 2+all
		i := sort.Search(n, func(i int) bool { return set.u16(2+record*i) >= second })
		if i < n && set.u16(2+record*i) == second {
			return distance(t.u16(10+2*index) + 2 + record*i + 2), true
		}
	case 2: // classes of glyphs
		a, b := classOf(t.part(t.u16(8), len(t)), first), classOf(t.part(t.u16(10), len(t)), second)
		if a < t.u16(12) && b < t.u16(14) {
			return distance(16 + all*(a*t.u16(14)+b)), true
		}
	}
	return 0, false
}

// classOf is the class of a glyph in a class definition table.
func classOf(t table, glyph int) int {
	switch t.u16(0) {
	case 1:
		if i := glyph - t.u16(2); i >= 0 && i < t.u16(4) {
			return t.u16(6 + 2*i)
		}
	case 2:
		n := t.u16(2)
		i := sort.Search(n, func(i int) bool { return t.u16(4+6*i+2) >= glyph })
		if i < n && glyph >= t.u16(4+6*i) {
			return t.u16(4 + 6*i + 4)
		}
	}
	return 0
}
