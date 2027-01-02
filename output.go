package pdfkern

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// writer writes the objects of a file.
type writer struct {
	out     *bufio.Writer
	at      int64
	offsets []int64 // of the object with the number of the index plus 1
	seal    *sealer
	plain   bool
	done    map[any]ref // the fonts, images, ... and objects of a Source that have a number
	todo    []copyJob
	reads   map[*Source]*reading
	err     error
}

type copyKey struct {
	source *Source
	n      int
}

type copyJob struct {
	copyKey
	to ref
}

func (w *writer) write(b []byte) {
	n, err := w.out.Write(b)
	w.at += int64(n)
	if w.err == nil {
		w.err = err
	}
}

// alloc is the number of an object that put writes later.
func (w *writer) alloc() ref {
	w.offsets = append(w.offsets, 0)
	return ref(len(w.offsets))
}

func (w *writer) put(r ref, v any) {
	w.offsets[r-1] = w.at
	var seal func([]byte) []byte
	if w.seal != nil {
		seal = func(b []byte) []byte { return w.seal.seal(int(r), b) }
	}
	b := fmt.Appendf(nil, "%d 0 obj\n", r)
	if s, ok := v.(stream); ok {
		if seal != nil {
			s.data = seal(s.data)
		}
		s.dict["Length"] = len(s.data)
		w.write(append(appendValue(b, s.dict, seal), "\nstream\n"...))
		w.write(s.data)
		b = []byte("\nendstream")
	} else {
		b = appendValue(b, v, seal)
	}
	w.write(append(b, "\nendobj\n"...))
}

func (w *writer) add(v any) ref {
	r := w.alloc()
	w.put(r, v)
	return r
}

// addPacked adds a stream that is packed as d says.
func (w *writer) addPacked(d dict, data []byte) ref { return w.add(stream{d, data}) }

// addStream packs data and adds it.
func (w *writer) addStream(d dict, data []byte) ref {
	if !w.plain {
		d["Filter"] = name("FlateDecode")
		data = pack(data)
	}
	return w.addPacked(d, data)
}

// copy is a value of a Source for this file. The objects that it refers to are written by copyRest.
func (w *writer) copy(s *Source, v any) any {
	switch v := v.(type) {
	case srcRef:
		key := copyKey{s, v.n}
		r, ok := w.done[key]
		if !ok {
			r = w.alloc()
			w.done[key] = r
			w.todo = append(w.todo, copyJob{key, r})
		}
		return r
	case dict:
		out := make(dict, len(v))
		for _, k := range slices.Sorted(maps.Keys(v)) { // the order gives the numbers of the objects
			out[k] = w.copy(s, v[k])
		}
		return out
	case array:
		out := make(array, len(v))
		for i, item := range v {
			out[i] = w.copy(s, item)
		}
		return out
	case float64:
		return exact(v)
	}
	return v
}

func (w *writer) reading(s *Source) *reading {
	if w.reads[s] == nil {
		w.reads[s] = newReading(s)
	}
	return w.reads[s]
}

func (w *writer) copyRest() error {
	for len(w.todo) > 0 && w.err == nil {
		job := w.todo[len(w.todo)-1]
		w.todo = w.todo[:len(w.todo)-1]
		v, err := w.reading(job.source).object(job.n)
		if err != nil {
			return fmt.Errorf("object %d of the imported file: %w", job.n, err)
		}
		switch o := v.(type) {
		case dict:
			if t := o["Type"]; t == name("Page") || t == name("Pages") || t == name("Catalog") {
				v = nil // a way back to the whole file
			}
		case stream:
			if err := w.reading(job.source).scan(len(o.data)); err != nil { // streams can lie in each other
				return err
			}
			d := w.copy(job.source, o.dict).(dict)
			w.put(job.to, stream{d, o.data})
			continue
		}
		w.put(job.to, w.copy(job.source, v))
	}
	return nil
}

// resource writes a font, an image, ... once.
func (w *writer) resource(v any) (ref, error) {
	if r, ok := w.done[v]; ok {
		return r, nil
	}
	var r ref
	var err error
	switch v := v.(type) {
	case *font:
		r = v.write(w)
	case *picture:
		r = v.write(w)
	case *Template:
		if r, err = v.write(w); err != nil {
			return 0, fmt.Errorf("pdfkern: import a page: %w", err)
		}
	case gradient:
		r = v.write(w)
	case *spotColor:
		r = v.write(w)
	case *layer:
		r = v.write(w)
	case alphaState:
		r = w.add(dict{"Type": name("ExtGState"), "ca": v.value, "CA": v.value, "BM": name(v.blend)})
	}
	w.done[v] = r
	return r, nil
}

// Close draws the last footer. Output calls it.
func (d *Document) Close() {
	if d.closed || d.err != nil {
		return
	}
	if d.inTemplate {
		d.SetErrorf("pdfkern: a template cannot finish the document")
		return
	}
	if len(d.pages) == 0 {
		d.AddPage()
	}
	d.last = true
	d.endPage()
	d.closed = true
}

// OutputAndClose writes the document and closes out.
func (d *Document) OutputAndClose(out io.WriteCloser) error {
	return errors.Join(d.Output(out), out.Close())
}

// OutputFileAndClose writes the document to a file. The document goes into a temporary file in the same folder, which
// then takes the name, so that after an error a file that was there before stays as it is. The new file has the
// permissions of the old one, but not its owner and group, and other hard links keep the old content. A target that is
// not a regular file, and a file in a folder where no file can be made, is written directly. Saving fails, and keeps the
// old file, for a file of another user in a sticky folder and for a file that is a mount point of its own.
func (d *Document) OutputFileAndClose(path string) error {
	if d.Close(); d.err != nil {
		return d.err
	}
	f, to, err := createOutput(path)
	if err != nil {
		return fmt.Errorf("pdfkern: %w", err)
	}
	if to == "" {
		return errors.Join(d.Output(f), f.Close())
	}
	defer os.Remove(f.Name()) // nothing to remove after the rename
	err = d.Output(f)
	if err == nil {
		// Without this a power cut after the rename can leave an empty file.
		if serr := ignoreUnsupported(f.Sync()); serr != nil {
			err = fmt.Errorf("pdfkern: %w", serr)
		}
	}
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), to); err != nil {
		return fmt.Errorf("pdfkern: %w", err)
	}
	return nil
}

// ignoreUnsupported drops the error of a file system that cannot do what was asked, such as a sync on some network shares.
func ignoreUnsupported(err error) error {
	if errors.Is(err, errors.ErrUnsupported) {
		return nil
	}
	return err
}

// createOutput opens the file that OutputFileAndClose writes. When that is a temporary file, to is the name that it
// gets at the end; else to is empty and path itself is open.
func createOutput(path string) (f *os.File, to string, err error) {
	mode, exists := os.FileMode(0o666), false
	old, err := os.Stat(path)
	switch {
	case err == nil && old.Mode().IsRegular():
		probe, err := os.OpenFile(path, os.O_WRONLY, 0) // a file that may not be written is not replaced
		if err != nil {
			return nil, "", err
		}
		probe.Close()
		mode, exists = old.Mode().Perm(), true
		if to, err = filepath.EvalSymlinks(path); err != nil {
			to = ""
		}
	case errors.Is(err, fs.ErrNotExist) && path != "":
		if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) { // not a link to a file that is not there
			to = path
		}
	}
	if to != "" {
		dir, _ := filepath.Split(to) // filepath.Dir would change the meaning of "link/.."
		f, err = os.OpenFile(dir+".pdfkern-"+rand.Text(), os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
		if err == nil {
			if exists {
				_ = f.Chmod(mode) // the umask took bits away; a file system without permissions refuses
			}
			return f, to, nil
		}
		// Only these errors allow to write the old file itself: after another one, such as a full disk, it must stay.
		// /dev/fd on macOS gives "not exist".
		if !exists || !(errors.Is(err, fs.ErrPermission) || errors.Is(err, fs.ErrNotExist) ||
			readOnlyFS(err)) {
			if pe := (*fs.PathError)(nil); errors.As(err, &pe) {
				pe.Path = path
			}
			return nil, "", err
		}
	}
	f, err = os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o666) // os.Create also asks to read
	return f, "", err
}

// Output writes the document and returns its first error. No page can be added afterwards.
func (d *Document) Output(out io.Writer) error {
	if d.Close(); d.err != nil {
		return d.err
	}
	w := &writer{out: bufio.NewWriterSize(out, 64<<10), plain: d.plain, done: map[any]ref{}, reads: map[*Source]*reading{}}
	info := dict{"CreationDate": str(pdfDate(d.created))}
	if !d.modified.IsZero() {
		info["ModDate"] = str(pdfDate(d.modified))
	}
	for k, v := range d.info {
		info[k] = v
	}
	sum := sha256.New()
	sum.Write(appendValue(nil, info, nil))
	for _, p := range d.pages {
		sum.Write(p.content)
	}
	id := str(sum.Sum(nil)[:16])
	version := "1.7"
	if d.protection != nil {
		w.seal = newSealer(*d.protection, id)
		if !w.seal.rc4 {
			version = "2.0"
		}
	}
	w.write([]byte("%PDF-" + version + "\n%\xE2\xE3\xCF\xD3\n"))
	root, err := d.writePages(w)
	if err == nil {
		err = w.copyRest()
	}
	if err != nil {
		d.SetError(err)
		return err
	}
	trailer := dict{"Root": root, "Info": w.add(info), "ID": array{id, id}}
	if w.seal != nil {
		seal := w.seal
		w.seal = nil // the dictionary itself is not encrypted
		trailer["Encrypt"] = w.add(seal.dict)
	}
	trailer["Size"] = len(w.offsets) + 1
	start := w.at
	b := fmt.Appendf(nil, "xref\n0 %d\n0000000000 65535 f \n", len(w.offsets)+1)
	for _, at := range w.offsets {
		b = fmt.Appendf(b, "%010d 00000 n \n", at)
	}
	b = appendValue(append(b, "trailer\n"...), trailer, nil)
	w.write(fmt.Appendf(b, "\nstartxref\n%d\n%%%%EOF\n", start))
	if err := errors.Join(w.err, w.out.Flush()); err != nil {
		return fmt.Errorf("pdfkern: write the document: %w", err)
	}
	return nil
}

func pdfDate(t time.Time) string {
	return "D:" + t.UTC().Format("20060102150405") + "Z"
}

// finish is the content of a page with the number of pages in its place.
func (d *Document) finish(p *page) []byte {
	content := p.content
	if d.alias != "" {
		for _, f := range d.allFonts {
			content = bytes.ReplaceAll(content, []byte(aliasMark(f)), []byte(f.digits(len(d.pages))))
		}
	}
	return content
}

// resources writes what a page draws with.
func (w *writer) resources(p *page) (dict, error) {
	resources := dict{}
	for _, id := range slices.Sorted(maps.Keys(p.resources)) {
		r, err := w.resource(p.resources[id])
		if err != nil {
			return nil, err
		}
		kind := map[byte]name{'F': "Font", 'X': "XObject", 'G': "ExtGState", 'S': "Shading", 'C': "ColorSpace",
			'L': "Properties"}[id[0]]
		if resources[kind] == nil {
			resources[kind] = dict{}
		}
		resources[kind].(dict)[name(id)] = r
	}
	return resources, nil
}

// writePages writes the pages and all that they use, and returns the catalog.
func (d *Document) writePages(w *writer) (ref, error) {
	parent := w.alloc()
	pages := make([]ref, len(d.pages))
	kids := make(array, len(d.pages))
	for i := range pages {
		pages[i] = w.alloc()
		kids[i] = pages[i]
	}
	for i, p := range d.pages {
		resources, err := w.resources(p)
		if err != nil {
			return 0, err
		}
		o := dict{"Type": name("Page"), "Parent": parent, "MediaBox": array{0, 0, p.w, p.h}, "Resources": resources,
			"Contents": w.addStream(dict{}, d.finish(p))}
		for box, v := range p.boxes {
			o[box] = v
		}
		if links := d.writeLinks(w, p, pages); links != nil {
			o["Annots"] = links
		}
		w.put(pages[i], o)
	}
	if d.err != nil {
		return 0, d.err
	}
	w.put(parent, dict{"Type": name("Pages"), "Kids": kids, "Count": len(pages)})
	catalog := dict{"Type": name("Catalog"), "Pages": parent}
	if len(d.bookmarks) > 0 {
		catalog["Outlines"], catalog["PageMode"] = d.writeBookmarks(w, pages), name("UseOutlines")
	}
	if err := d.writeExtras(w, catalog, pages[0]); err != nil {
		return 0, err
	}
	return w.add(catalog), nil
}

func (d *Document) writeLinks(w *writer, p *page, pages []ref) array {
	var list array
	for _, l := range p.links {
		if l.file != nil {
			look := w.addStream(dict{"Type": name("XObject"), "Subtype": name("Form"), "BBox": l.box}, nil) // nothing
			list = append(list, dict{"Type": name("Annot"), "Subtype": name("FileAttachment"), "Rect": l.box,
				"Border": array{0, 0, 0}, "F": 4, "Contents": textString(l.file.Description),
				"T": textString(l.file.Filename), "AP": dict{"N": look}, "FS": l.file.write(w)})
			continue
		}
		a := dict{"Type": name("Annot"), "Subtype": name("Link"), "Rect": l.box, "Border": array{0, 0, 0}, "F": 4}
		if l.url != "" {
			a["A"] = dict{"S": name("URI"), "URI": str(l.url)}
		} else {
			t := d.links[l.target-1]
			if t.page < 1 || t.page > len(pages) {
				d.SetErrorf("pdfkern: the link %d goes to page %d, which does not exist", l.target, t.page)
				return nil
			}
			a["Dest"] = t.destination(pages)
		}
		list = append(list, a)
	}
	return list
}
