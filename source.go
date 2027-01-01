package pdfkern

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"sync"
)

// Source is an existing PDF file whose pages can be drawn in a new document. See Document.ImportPage.
//
// A Source does not change, so many documents may use it at the same time.
type Source struct {
	data  []byte
	xref  map[int]place
	root  any
	pages []sourcePage

	mu       sync.Mutex
	groups   map[int]*group // the object streams that were read
	unpacked int            // the size of their contents
}

// reading is one use of a Source: to open it, or to copy from it in one document. A small file can name or contain its
// objects so that they are read again and again, so there is a limit for the work.
type reading struct {
	*Source
	scanned  int          // the bytes that were read, again or not, without the data of streams
	groups   map[int]bool // the object streams that were used
	grouped  int          // their unpacked size
	ends     map[int]int  // the sizes of the streams that were searched for their end
	unpacked int          // the size of the streams that were unpacked; each page starts at 0
	wasted   int          // the output of filters that was only the input of another one
}

func newReading(s *Source) *reading {
	return &reading{Source: s, groups: map[int]bool{}, ends: map[int]int{}}
}

// scan counts bytes that were read.
func (s *reading) scan(n int) error {
	if s.scanned += n; s.scanned > 10*(len(s.data)+s.grouped)+8<<20 {
		return errors.New("the objects of the file repeat or overlap too much")
	}
	return nil
}

// group is an unpacked object stream.
type group struct {
	data  []byte
	parts map[int][2]int // where each object starts and ends
}

// place is where an object is: at a byte of the file, or in an object stream.
type place struct {
	offset int
	in     int // the object stream, or 0
	free   bool
}

type sourcePage struct {
	contents, resources, group any
	box                        [4]float64 // left, bottom, right, top
	rotate                     int
}

// OpenFile reads a PDF file for ImportPage.
func OpenFile(path string) (*Source, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("pdfkern: %w", err)
	}
	s, err := Open(data)
	if err != nil {
		return nil, fmt.Errorf("%w (%s)", err, path)
	}
	return s, nil
}

// Open reads a PDF for ImportPage. The Source keeps data, which must not change afterwards.
//
// An encrypted or a damaged file is an error.
func Open(data []byte) (*Source, error) {
	s := &Source{xref: map[int]place{}, groups: map[int]*group{}}
	start := bytes.Index(data[:min(len(data), 1024)], []byte("%PDF-"))
	if start < 0 {
		return nil, errors.New("pdfkern: not a PDF file")
	}
	s.data = data[start:]
	r := newReading(s)
	if err := r.readXref(); err != nil {
		return nil, fmt.Errorf("pdfkern: read the PDF: %w", err)
	}
	if err := r.readPages(); err != nil {
		return nil, fmt.Errorf("pdfkern: read the pages: %w", err)
	}
	return s, nil
}

// PageCount is the number of pages.
func (s *Source) PageCount() int { return len(s.pages) }

// readXref reads the tables of all revisions, the newest first.
func (s *reading) readXref() error {
	const marker = "startxref"
	at := bytes.LastIndex(s.data, []byte(marker))
	if at < 0 {
		return errors.New("startxref is missing")
	}
	l := &lexer{data: s.data, pos: at + len(marker)}
	v, err := l.value(0)
	if err != nil {
		return err
	}
	next, seen := []any{v}, map[int]bool{}
	for len(next) > 0 {
		offset, ok := next[0].(int)
		next = next[1:]
		if !ok || offset < 0 || offset >= len(s.data) {
			return errors.New("the cross-reference table is not where the file says")
		}
		if seen[offset] {
			continue
		}
		seen[offset] = true
		trailer, err := s.readSection(offset)
		if err != nil {
			return err
		}
		if trailer["Encrypt"] != nil {
			return errors.New("the file is encrypted")
		}
		if s.root == nil {
			s.root = trailer["Root"]
		}
		if v := trailer["Prev"]; v != nil {
			next = append(next, v)
		}
	}
	return nil
}

// add keeps the newest place of an object. A file cannot have many more objects than bytes: a small one that says so
// would fill the memory.
func (s *Source) add(n int, p place) error {
	if _, newer := s.xref[n]; !newer {
		if len(s.xref) > len(s.data)+100_000 {
			return errors.New("the cross-reference table is too large")
		}
		s.xref[n] = p
	}
	return nil
}

// readSection reads one cross-reference table or stream and returns its trailer.
func (s *reading) readSection(offset int) (trailer dict, err error) {
	l := &lexer{data: s.data, pos: offset}
	defer func() {
		if e := s.scan(l.read(offset)); err == nil {
			err = e
		}
	}()
	l.skipSpace()
	if !l.has("xref") {
		return s.readXrefStream(l.pos)
	}
	var free []int
	for {
		first, err := l.value(0)
		if err != nil {
			return nil, err
		}
		if first == keyword("trailer") {
			break
		}
		count, err := l.value(0)
		if err != nil {
			return nil, err
		}
		from, ok1 := first.(int)
		n, ok2 := count.(int)
		if !ok1 || !ok2 || from < 0 || n < 0 {
			return nil, fmt.Errorf("%w in the cross-reference table", errSyntax)
		}
		for i := range n {
			l.skipSpace()
			at, err := strconv.Atoi(l.word())
			l.skipSpace()
			l.word()
			l.skipSpace()
			kind := l.word()
			if err != nil || kind != "n" && kind != "f" {
				return nil, fmt.Errorf("%w in the cross-reference table", errSyntax)
			}
			if kind == "f" {
				free = append(free, from+i)
			} else if err := s.add(from+i, place{offset: at}); err != nil {
				return nil, err
			}
		}
	}
	v, err := l.value(0)
	if err != nil {
		return nil, err
	}
	trailer, ok := v.(dict)
	if !ok {
		return nil, errors.New("the trailer is missing")
	}
	// A file for old and new programs marks what the old ones cannot read as free, and gives its place in a stream.
	if at, ok := trailer["XRefStm"].(int); ok {
		if _, err := s.readXrefStream(at); err != nil {
			return nil, err
		}
	}
	for _, n := range free {
		if err := s.add(n, place{free: true}); err != nil {
			return nil, err
		}
	}
	return trailer, nil
}

func (s *reading) readXrefStream(offset int) (dict, error) {
	v, _, err := s.objectAt(offset)
	if err != nil {
		return nil, err
	}
	st, ok := v.(stream)
	if !ok || st.dict["Type"] != name("XRef") {
		return nil, errors.New("the cross-reference table is not where the file says")
	}
	data, err := s.unpackDirect(st)
	if err != nil {
		return nil, err
	}
	var widths [3]int
	w, _ := st.dict["W"].(array)
	if len(w) != 3 {
		return nil, errors.New("the cross-reference stream has no widths")
	}
	size := 0
	for i := range widths {
		n, ok := w[i].(int)
		if !ok || n < 0 || n > 7 {
			return nil, errors.New("the cross-reference stream has wrong widths")
		}
		widths[i] = n
		size += n
	}
	if size == 0 {
		return nil, errors.New("the cross-reference stream has wrong widths")
	}
	index, ok := st.dict["Index"].(array)
	if !ok {
		index = array{0, st.dict["Size"]}
	}
	for i := 0; i+1 < len(index); i += 2 {
		from, ok1 := index[i].(int)
		n, ok2 := index[i+1].(int)
		if !ok1 || !ok2 {
			return nil, errors.New("the cross-reference stream has a wrong index")
		}
		for ; n > 0 && len(data) >= size; n-- {
			field := [3]int{1, 0, 0} // the type is 1 when it has no width
			for k, width := range widths {
				if width > 0 {
					field[k] = 0
				}
				for _, c := range data[:width] {
					field[k] = field[k]<<8 | int(c)
				}
				data = data[width:]
			}
			var err error
			switch field[0] {
			case 0:
				err = s.add(from, place{free: true})
			case 1:
				err = s.add(from, place{offset: field[1]})
			case 2:
				err = s.add(from, place{in: field[1]})
			}
			if err != nil {
				return nil, err
			}
			from++
		}
	}
	return st.dict, nil
}

// objectAt reads "12 0 obj ..." at a byte of the file and returns the value and its number.
func (s *reading) objectAt(offset int) (v any, n int, err error) {
	if offset < 0 || offset >= len(s.data) {
		return nil, 0, errors.New("an object is outside the file")
	}
	l := &lexer{data: s.data, pos: offset}
	data := 0 // the size of a stream that was not searched
	defer func() {
		if e := s.scan(l.read(offset) - data); err == nil {
			err = e
		}
	}()
	l.skipSpace()
	n, err = strconv.Atoi(l.word())
	l.skipSpace()
	l.word()
	l.skipSpace()
	if err != nil || !l.has("obj") {
		return nil, 0, fmt.Errorf("no object at byte %d", offset)
	}
	v, err = l.value(0)
	if err != nil {
		return nil, 0, err
	}
	if v == keyword("endobj") {
		return nil, n, nil
	}
	if word, bad := v.(keyword); bad {
		return nil, 0, fmt.Errorf("%w: object %d is %q", errSyntax, n, word)
	}
	d, ok := v.(dict)
	if !ok {
		return v, n, nil
	}
	l.skipSpace()
	if !l.has("stream") {
		return d, n, nil
	}
	if !l.has("\r\n") && !l.has("\n") {
		l.has("\r")
	}
	begin := l.pos
	if size, ok := s.length(d["Length"]); ok && size >= 0 && size <= len(s.data)-begin {
		l.pos += size
		l.skipSpace()
		if l.has("endstream") {
			data = size
			return stream{d, s.data[begin : begin+size]}, n, nil
		}
		l.far = max(l.far, l.pos) // perhaps a long comment
		l.pos = begin
	}
	size, found := s.ends[begin] // the length is wrong, or in an object stream
	if found {
		data = size
	} else {
		if size = bytes.Index(s.data[begin:], []byte("endstream")); size < 0 {
			return nil, 0, errors.New("a stream does not end")
		}
		s.ends[begin] = size
	}
	l.pos = begin + size
	return stream{d, s.data[begin : begin+size]}, n, nil
}

// length is the length of a stream. It does not use resolve, because the length may refer to the stream itself.
func (s *reading) length(v any) (int, bool) {
	if r, ok := v.(srcRef); ok {
		p, ok := s.xref[r.n]
		if !ok || p.free || p.in != 0 || p.offset < 0 || p.offset >= len(s.data) {
			return 0, false
		}
		l := &lexer{data: s.data[:min(len(s.data), p.offset+100)], pos: p.offset} // an object with a number is short
		for range 2 {                                                             // the number and the generation
			l.skipSpace()
			l.word()
		}
		l.skipSpace()
		if !l.has("obj") {
			return 0, false
		}
		l.skipSpace()
		n, err := strconv.Atoi(l.word())
		return n, err == nil
	}
	n, ok := v.(int)
	return n, ok
}

// unpackDirect is unpack for the streams that tell where the objects are. Their filters must not refer to objects.
func (s *reading) unpackDirect(st stream) ([]byte, error) {
	var refers func(v any) bool
	refers = func(v any) bool {
		switch v := v.(type) {
		case srcRef:
			return true
		case array:
			return slices.ContainsFunc(v, refers)
		case dict:
			for _, item := range v {
				if refers(item) {
					return true
				}
			}
		}
		return false
	}
	if refers(st.dict["Filter"]) || refers(st.dict["DecodeParms"]) {
		return nil, errors.New("the filter of an object stream is a reference")
	}
	return s.unpack(st)
}

// object reads an object by its number. An object that is not in the file is null.
func (s *reading) object(n int) (any, error) {
	p, ok := s.xref[n]
	if !ok || p.free {
		return nil, nil
	}
	if p.in == 0 {
		v, found, err := s.objectAt(p.offset)
		if err != nil {
			return nil, err
		}
		if found != n {
			return nil, fmt.Errorf("object %d is not where the file says", n)
		}
		return v, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.Source.groups[p.in]
	if g == nil {
		var err error
		if g, err = s.readGroup(p.in); err != nil {
			return nil, err
		}
		s.Source.groups[p.in] = g
		s.Source.unpacked += len(g.data)
	}
	if !s.groups[p.in] {
		s.groups[p.in] = true
		s.grouped += len(g.data)
	}
	part, ok := g.parts[n]
	if !ok {
		return nil, nil
	}
	if err := s.scan(part[1] - part[0]); err != nil {
		return nil, err
	}
	v, err := (&lexer{data: g.data[:part[1]], pos: part[0]}).value(0)
	if err != nil {
		return nil, fmt.Errorf("object %d: %w", n, err)
	}
	if word, bad := v.(keyword); bad {
		return nil, fmt.Errorf("%w: object %d is %q", errSyntax, n, word)
	}
	return v, nil
}

// readGroup reads an object stream.
func (s *reading) readGroup(n int) (*group, error) {
	p, ok := s.xref[n]
	if !ok || p.free || p.in != 0 {
		return nil, fmt.Errorf("object %d is no object stream", n)
	}
	v, _, err := s.objectAt(p.offset)
	if err != nil {
		return nil, err
	}
	st, ok := v.(stream)
	if !ok {
		return nil, fmt.Errorf("object %d is no object stream", n)
	}
	g := &group{parts: map[int][2]int{}}
	if g.data, err = s.unpackDirect(st); err != nil {
		return nil, err
	}
	if s.Source.unpacked+len(g.data) > maxUnpacked {
		return nil, errors.New("the object streams are too large")
	}
	first, _ := st.dict["First"].(int)
	count, _ := st.dict["N"].(int)
	if first < 0 || first > len(g.data) {
		return nil, fmt.Errorf("%w in object stream %d", errSyntax, n)
	}
	head := &lexer{data: g.data[:first]}
	starts := []int{len(g.data)}
	for range count {
		a, err1 := head.value(0)
		b, err2 := head.value(0)
		num, ok1 := a.(int)
		at, ok2 := b.(int)
		if err1 != nil || err2 != nil || !ok1 || !ok2 || at < 0 || at > len(g.data)-first {
			return nil, fmt.Errorf("%w in object stream %d", errSyntax, n)
		}
		g.parts[num] = [2]int{first + at}
		starts = append(starts, first+at)
	}
	// Each object ends where the next one starts. Two at the same place would let a small file repeat a large object.
	slices.Sort(starts)
	for num, part := range g.parts {
		i, _ := slices.BinarySearch(starts, part[0])
		if i+1 < len(starts) && starts[i+1] == part[0] {
			return nil, fmt.Errorf("%w: two objects of object stream %d are at the same place", errSyntax, n)
		}
		g.parts[num] = [2]int{part[0], starts[min(i+1, len(starts)-1)]}
	}
	return g, nil
}

// resolve follows references to the value.
func (s *reading) resolve(v any) (any, error) {
	for range 32 {
		r, ok := v.(srcRef)
		if !ok {
			return v, nil
		}
		var err error
		if v, err = s.object(r.n); err != nil {
			return nil, err
		}
	}
	return nil, errors.New("references go in a circle")
}

// dict is the dictionary v; null is an empty one.
func (s *reading) dict(v any) (dict, error) {
	v, err := s.resolve(v)
	if err != nil || v == nil {
		return nil, err
	}
	d, ok := v.(dict)
	if !ok {
		return nil, fmt.Errorf("%w: want a dictionary", errSyntax)
	}
	return d, nil
}

// list is the array v, or a list of the one value v.
func (s *reading) list(v any) (array, error) {
	v, err := s.resolve(v)
	if err != nil || v == nil {
		return nil, err
	}
	if a, ok := v.(array); ok {
		return a, nil
	}
	return array{v}, nil
}

// readPages collects the pages with what they inherit.
func (s *reading) readPages() error {
	root, err := s.dict(s.root)
	if err != nil {
		return err
	}
	seen, known := map[int]bool{}, map[srcRef]any{}
	var walk func(v any, inherited dict, depth int) error
	walk = func(v any, inherited dict, depth int) error {
		if r, ok := v.(srcRef); ok {
			if seen[r.n] {
				return errors.New("the page tree goes in a circle")
			}
			seen[r.n] = true
		}
		node, err := s.dict(v)
		if err != nil {
			return err
		}
		if depth > maxDepth {
			return errors.New("the page tree is too deep")
		}
		attrs := dict{}
		for _, key := range []name{"Resources", "MediaBox", "CropBox", "Rotate"} {
			if attrs[key] = node[key]; attrs[key] == nil {
				attrs[key] = inherited[key]
			}
			// Many pages may refer to one object: read it once.
			if r, ok := attrs[key].(srcRef); ok && key != "Resources" {
				if _, ok := known[r]; !ok {
					if known[r], err = s.resolve(r); err != nil {
						return err
					}
				}
				attrs[key] = known[r]
			}
		}
		if node["Kids"] == nil {
			if node == nil {
				return nil
			}
			page, err := s.readPage(node, attrs)
			if err != nil {
				return fmt.Errorf("page %d: %w", len(s.pages)+1, err)
			}
			s.pages = append(s.pages, page)
			return nil
		}
		kids, err := s.list(node["Kids"])
		if err != nil {
			return err
		}
		for _, kid := range kids {
			if _, ok := kid.(srcRef); !ok {
				return errors.New("the page tree has a page that is no reference")
			}
			if err := walk(kid, attrs, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(root["Pages"], nil, 0); err != nil {
		return err
	}
	if len(s.pages) == 0 {
		return errors.New("the file has no pages")
	}
	return nil
}

func (s *reading) readPage(node, attrs dict) (sourcePage, error) {
	page := sourcePage{contents: node["Contents"], resources: attrs["Resources"], group: node["Group"]}
	media, err := s.box(attrs["MediaBox"])
	if err != nil {
		return page, err
	}
	if media == nil {
		media = &[4]float64{0, 0, 612, 792}
	}
	page.box = *media
	crop, err := s.box(attrs["CropBox"])
	if err != nil {
		return page, err
	}
	if crop != nil { // the part of the page that a viewer shows
		b := [4]float64{max(crop[0], media[0]), max(crop[1], media[1]), min(crop[2], media[2]), min(crop[3], media[3])}
		if b[0] < b[2] && b[1] < b[3] {
			page.box = b
		}
	}
	rotate, err := s.resolve(attrs["Rotate"])
	if err != nil {
		return page, err
	}
	if n, ok := rotate.(int); ok {
		page.rotate = (n%360 + 360) % 360
	}
	return page, nil
}

func (s *reading) box(v any) (*[4]float64, error) {
	list, err := s.list(v)
	if err != nil || list == nil {
		return nil, err
	}
	if len(list) != 4 {
		return nil, errors.New("a page box has no four numbers")
	}
	var b [4]float64
	for i := range b {
		n, err := s.resolve(list[i])
		if err != nil {
			return nil, err
		}
		switch n := n.(type) {
		case int:
			b[i] = float64(n)
		case float64:
			b[i] = n
		default:
			return nil, errors.New("a page box has no four numbers")
		}
	}
	x, y := []float64{b[0], b[2]}, []float64{b[1], b[3]}
	slices.Sort(x)
	slices.Sort(y)
	if x[0] == x[1] || y[0] == y[1] {
		return nil, errors.New("a page has no size")
	}
	return &[4]float64{x[0], y[0], x[1], y[1]}, nil
}
