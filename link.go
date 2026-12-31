package pdfkern

type linkTarget struct {
	page int
	y    float64 // points from the bottom of the page
}

type pageLink struct {
	box    array
	target int // a number of AddLink, or 0
	url    string
	file   *Attachment
}

type bookmark struct {
	text  string
	level int
	linkTarget
}

// target is a place of a page. A page of -1 is the current one, and a y of -1 the current one too.
func (d *Document) target(y float64, page int) linkTarget {
	if page == -1 {
		page = d.number
	}
	if y == -1 {
		y = d.y
	}
	height := d.h * d.k
	if page >= 1 && page <= len(d.pages) {
		height = d.pages[page-1].h
	}
	return linkTarget{page, height - y*d.k}
}

// AddLink makes a link to a place in the document. SetLink sets the place.
func (d *Document) AddLink() int {
	d.links = append(d.links, linkTarget{})
	return len(d.links)
}

// SetLink sets where a link of AddLink goes: a y of a page. With -1 it is the current y or the current page.
func (d *Document) SetLink(link int, y float64, page int) {
	if link < 1 || link > len(d.links) {
		d.SetErrorf("pdfkern: the link %d does not exist", link)
		return
	}
	d.links[link-1] = d.target(y, page)
}

// Link makes a rectangle of the page a link of AddLink.
func (d *Document) Link(x, y, w, h float64, link int) { d.addLink(x, y, w, h, link, "") }

// LinkString makes a rectangle of the page a link to a web address.
func (d *Document) LinkString(x, y, w, h float64, url string) { d.addLink(x, y, w, h, 0, url) }

func (d *Document) addLink(x, y, w, h float64, link int, url string) {
	if !d.onPage("a link") {
		return
	}
	if url == "" && (link < 1 || link > len(d.links)) {
		d.SetErrorf("pdfkern: the link %d does not exist", link)
		return
	}
	d.page.links = append(d.page.links, pageLink{box: d.box(x, y, w, h), target: link, url: url})
}

// box is a rectangle of the page in points.
func (d *Document) box(x, y, w, h float64) array {
	return array{x * d.k, (d.h - y - h) * d.k, (x + w) * d.k, (d.h - y) * d.k}
}

// Bookmark adds an entry to the outline of the document. It goes to a y of the current page, or to the current y with
// -1. The level starts at 0, and is at most one more than the one before.
func (d *Document) Bookmark(txt string, level int, y float64) {
	if !d.onPage("a bookmark") {
		return
	}
	if d.inTemplate {
		d.SetErrorf("pdfkern: a template cannot have a bookmark")
		return
	}
	last := -1
	if n := len(d.bookmarks); n > 0 {
		last = d.bookmarks[n-1].level
	}
	if level < 0 || level > last+1 {
		d.SetErrorf("pdfkern: a bookmark of the level %d cannot follow one of the level %d", level, last)
		return
	}
	d.bookmarks = append(d.bookmarks, bookmark{txt, level, d.target(y, -1)})
}

// writeBookmarks writes the outline and returns its root.
func (d *Document) writeBookmarks(w *writer, pages []ref) ref {
	root := w.alloc()
	refs := make([]ref, len(d.bookmarks))
	for i := range refs {
		refs[i] = w.alloc()
	}
	items := make([]dict, len(refs))
	top := dict{"Type": name("Outlines")}
	parents, last := []dict{top}, []int{-1} // by level: the entry above and the last entry in it
	parentRefs := []ref{root}
	for i, b := range d.bookmarks {
		items[i] = dict{"Title": textString(b.text), "Parent": parentRefs[b.level], "Dest": b.destination(pages)}
		parents, last, parentRefs = parents[:b.level+1], last[:b.level+1], parentRefs[:b.level+1]
		if before := last[b.level]; before >= 0 {
			items[i]["Prev"], items[before]["Next"] = refs[before], refs[i]
		} else {
			parents[b.level]["First"] = refs[i]
		}
		parents[b.level]["Last"], last[b.level] = refs[i], i
		count, _ := parents[b.level]["Count"].(int)
		parents[b.level]["Count"] = count - 1 // negative: the entries below are closed
		parents, last, parentRefs = append(parents, items[i]), append(last, -1), append(parentRefs, refs[i])
	}
	if n, ok := top["Count"].(int); ok {
		top["Count"] = -n
	}
	for i, item := range items {
		w.put(refs[i], item)
	}
	w.put(root, top)
	return root
}

func (t linkTarget) destination(pages []ref) array {
	return array{pages[t.page-1], name("XYZ"), 0, t.y, nil}
}
