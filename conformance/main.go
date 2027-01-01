// Command conformance writes test documents for the ports of pdfkern to other languages.
//
//	go run . ../../pdfkern-rs/tests/conformance
//
// The folder gets "in" (fonts, images and PDF files), "cases.json" (what to draw) and "golden" (what this library makes of
// it, see normal). A port runs the steps of each case and must have the same result.
//
// With font files after the folder, there are only cases for these fonts. Most fonts must not be published: keep that
// folder out of the repositories.
//
// SEED=1000 makes other random documents, and ten times as many, to test a port with what it has not seen.
package main

import (
	"bytes"
	"compress/zlib"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pdfkern/pdfkern-go"
)

// testCase is a document. The steps are:
//
//	["Cell", 0, 10, "text"]                      a method of the document
//	{"call": [...], "set": "x"}                  keeps the first result; {"var": "x"} is then an argument
//	{"call": [...], "check": true, "want": [..]} compares the results; numbers may differ by 1e-6
//	{"on": "x", "call": [...]}                   a method of a kept value
//	{"on": "x", "fields": {...}}                 sets fields of a table
//
// A list of steps in {"do": [...]} is a function, {"file": "x"} the content of a file of "in", and {"path": "x"} its
// path. "Open" is the function of the package.
type testCase struct {
	Name  string `json:"name"`
	New   []any  `json:"new"` // orientation, unit, size; the font folder is "in"
	Steps []any  `json:"steps"`
	Error string `json:"error,omitempty"` // the document must fail; the words may be others
}

type runner struct {
	in   string
	vars map[string]any
}

var (
	firstSeed int64
	rounds    = 1
)

func main() {
	log.SetFlags(0)
	if s := os.Getenv("SEED"); s != "" {
		n, err := strconv.ParseInt(s, 10, 64)
		check(err)
		firstSeed, rounds = n, 10
	}
	if len(os.Args) < 2 {
		log.Fatal("usage: conformance <folder> [font file]...")
	}
	out := os.Args[1]
	in, golden := filepath.Join(out, "in"), filepath.Join(out, "golden")
	for _, dir := range []string{in, golden} {
		check(os.MkdirAll(dir, 0o755))
	}
	var all []testCase
	if fonts := os.Args[2:]; len(fonts) > 0 {
		for _, font := range fonts {
			b, err := os.ReadFile(font)
			check(err)
			check(os.WriteFile(filepath.Join(in, filepath.Base(font)), b, 0o644))
			all = append(all, fontCase(filepath.Base(font)))
		}
	} else {
		writeInput(in)
		all = cases()
	}
	slices.SortFunc(all, func(a, b testCase) int { return strings.Compare(a.Name, b.Name) })
	var list []testCase
	for _, c := range all {
		b, err := json.Marshal(c)
		check(err)
		c = testCase{} // as a port reads it
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.UseNumber()
		check(dec.Decode(&c))
		pdf, err := run(in, &c)
		if err != nil {
			c.Error = strings.ReplaceAll(err.Error(), in+string(filepath.Separator), "")
		} else {
			check(os.WriteFile(filepath.Join(golden, c.Name+".z"), pack(normal(pdf)), 0o644))
		}
		list = append(list, c)
	}
	var b bytes.Buffer
	b.WriteString("[\n")
	for i, c := range list {
		if i > 0 {
			b.WriteString(",\n")
		}
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		check(enc.Encode(c))
	}
	b.WriteString("]\n")
	check(os.WriteFile(filepath.Join(out, "cases.json"), b.Bytes(), 0o644))
	for _, c := range list {
		if c.Error != "" {
			fmt.Printf("%s: %s\n", c.Name, c.Error)
		}
	}
	fmt.Println(len(list), "cases")
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func run(in string, c *testCase) ([]byte, error) {
	d := pdfkern.New(c.New[0].(string), c.New[1].(string), c.New[2].(string), in)
	d.SetCreationDate(time.Unix(0, 0))
	r := &runner{in, map[string]any{}}
	if err := r.steps(d, c.Steps); err != nil {
		return nil, err
	}
	var b bytes.Buffer
	err := d.Output(&b)
	return b.Bytes(), err
}

func (r *runner) steps(d *pdfkern.Document, steps []any) error {
	for _, step := range steps {
		if err := r.step(d, step); err != nil {
			return err
		}
	}
	return nil
}

func (r *runner) step(d *pdfkern.Document, step any) error {
	m, ok := step.(map[string]any)
	if !ok {
		m = map[string]any{"call": step}
	}
	target := reflect.ValueOf(d)
	if on, ok := m["on"]; ok {
		target = reflect.ValueOf(r.vars[on.(string)])
	}
	if fields, ok := m["fields"].(map[string]any); ok {
		for k, v := range fields {
			f := target.Elem().FieldByName(k)
			f.Set(r.value(d, v, f.Type()))
		}
		return nil
	}
	call := m["call"].([]any)
	method := reflect.ValueOf(pdfkern.Open)
	if call[0] != "Open" {
		method = target.MethodByName(call[0].(string))
	}
	if !method.IsValid() {
		log.Fatalf("no method %v", call[0])
	}
	t := method.Type()
	var args []reflect.Value
	for i, a := range call[1:] {
		kind := t.In(min(i, t.NumIn()-1))
		if t.IsVariadic() && i >= t.NumIn()-1 {
			kind = kind.Elem()
		}
		args = append(args, r.value(d, a, kind))
	}
	results := method.Call(args)
	if n := len(results); n > 0 {
		if err, ok := results[n-1].Interface().(error); ok && err != nil {
			return err
		}
	}
	if name, ok := m["set"]; ok {
		r.vars[name.(string)] = results[0].Interface()
	}
	if m["check"] == true {
		var want []any
		for _, v := range results {
			want = append(want, v.Interface())
		}
		m["want"] = want
	}
	return nil
}

// value is a value of JSON as an argument.
func (r *runner) value(d *pdfkern.Document, v any, t reflect.Type) reflect.Value {
	if m, ok := v.(map[string]any); ok {
		if name, ok := m["var"]; ok {
			return reflect.ValueOf(r.vars[name.(string)])
		}
		if name, ok := m["path"]; ok {
			return reflect.ValueOf(filepath.Join(r.in, name.(string)))
		}
		if name, ok := m["file"]; ok {
			b, err := os.ReadFile(filepath.Join(r.in, name.(string)))
			check(err)
			if t.Kind() == reflect.Interface {
				return reflect.ValueOf(bytes.NewReader(b))
			}
			return reflect.ValueOf(b)
		}
		if steps, ok := m["do"]; ok {
			return reflect.MakeFunc(t, func(args []reflect.Value) []reflect.Value {
				to := d
				if len(args) > 0 {
					if tpl, ok := args[0].Interface().(*pdfkern.Tpl); ok {
						to = tpl.Document
					}
				}
				check(r.steps(to, steps.([]any)))
				if t.NumOut() == 1 { // SetAcceptPageBreakFunc
					return []reflect.Value{reflect.ValueOf(m["returns"])}
				}
				return nil
			})
		}
	}
	out := reflect.New(t).Elem()
	switch t {
	case reflect.TypeFor[any](): // the cells of a table
		if v == nil {
			return out
		}
		switch v := v.(type) {
		case json.Number:
			if n, err := strconv.Atoi(string(v)); err == nil {
				return reflect.ValueOf(n)
			}
			f, err := v.Float64()
			check(err)
			return reflect.ValueOf(f)
		case []any: // texts, or parts of a text
			if _, ok := v[0].(string); ok {
				return r.value(d, v, reflect.TypeFor[[]string]())
			}
			return r.value(d, v, reflect.TypeFor[[]pdfkern.Run]())
		case map[string]any:
			return r.value(d, v, reflect.TypeFor[pdfkern.TableCell]())
		}
		return reflect.ValueOf(v)
	case reflect.TypeFor[time.Time]():
		n, err := v.(json.Number).Int64()
		check(err)
		return reflect.ValueOf(time.Unix(n, 0))
	}
	switch list, isList := v.([]any); {
	case t.Kind() == reflect.Pointer:
		if v == nil {
			return out
		}
		p := reflect.New(t.Elem())
		p.Elem().Set(r.value(d, v, t.Elem()))
		return p
	case t.Kind() == reflect.Struct && isList: // points, sizes, colours and matrices
		for i, item := range list {
			out.Field(i).Set(r.value(d, item, t.Field(i).Type))
		}
	case t.Kind() == reflect.Struct:
		for k, item := range v.(map[string]any) {
			f := out.FieldByName(k)
			f.Set(r.value(d, item, f.Type()))
		}
	case t.Kind() == reflect.Slice && isList:
		for _, item := range list {
			out = reflect.Append(out, r.value(d, item, t.Elem()))
		}
	default:
		b, err := json.Marshal(v)
		check(err)
		if s, ok := v.(string); ok && t.Kind() == reflect.Slice {
			return reflect.ValueOf([]byte(s))
		}
		check(json.Unmarshal(b, out.Addr().Interface()))
	}
	return out
}

func pack(data []byte) []byte {
	var b bytes.Buffer
	z, _ := zlib.NewWriterLevel(&b, zlib.BestCompression)
	z.Write(data)
	check(z.Close())
	return b.Bytes()
}

var (
	head   = regexp.MustCompile(`^\d+ 0 obj\n`)
	length = regexp.MustCompile(`/Length (\d+)\n`)
)

// normal is a PDF without what depends on the compressor: the packed streams are unpacked, "/Length n" is "/Length 0" in
// the dictionary of a stream, and the table with the places of the objects and its place at the end are left out.
func normal(pdf []byte) []byte {
	var out []byte
	at := bytes.Index(pdf, []byte("1 0 obj\n"))
	for i := bytes.Index(pdf, []byte("\n")) + 1; i < at; i++ { // the second line of the header can have no object
		if head.Match(pdf[i:]) {
			at = i
			break
		}
	}
	out = append(out, pdf[:at]...)
	pdf = pdf[at:]
	for head.Match(pdf) {
		end := bytes.Index(pdf, []byte("\nendobj\n")) + len("\nendobj\n")
		start := bytes.Index(pdf, []byte("\nstream\n"))
		if start < 0 || start > end {
			out = append(out, pdf[:end]...)
			pdf = pdf[end:]
			continue
		}
		d := pdf[:start]
		start += len("\nstream\n")
		n, err := strconv.Atoi(string(length.FindSubmatch(d)[1]))
		check(err)
		data := pdf[start : start+n]
		if bytes.Contains(d, []byte("/Filter /FlateDecode\n")) {
			z, err := zlib.NewReader(bytes.NewReader(data))
			check(err)
			data, err = io.ReadAll(z)
			check(err)
		}
		out = append(append(out, length.ReplaceAll(d, []byte("/Length 0\n"))...), "\nstream\n"...)
		out = append(append(out, data...), "\nendstream\nendobj\n"...)
		pdf = pdf[start+n+len("\nendstream\nendobj\n"):]
	}
	if !bytes.HasPrefix(pdf, []byte("xref\n")) {
		check(errors.New("the document has something else between its objects"))
	}
	from, to := bytes.Index(pdf, []byte("trailer\n")), bytes.LastIndex(pdf, []byte("\nstartxref\n"))
	return append(out, pdf[from:to+1]...)
}
