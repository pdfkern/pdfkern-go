package pdfkern

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
)

// lateError is a document whose error only Output finds: a link without SetLink.
func lateError() *Document {
	d := New("", "", "", "")
	d.AddPage()
	d.Link(0, 0, 10, 10, d.AddLink())
	return d
}

func wantFiles(t *testing.T, dir string, n int) {
	t.Helper()
	if list, err := os.ReadDir(dir); err != nil || len(list) != n {
		t.Errorf("the folder has %v, %v", list, err)
	}
}

func TestAnErrorKeepsTheOldFile(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "x.pdf")
	if err := os.WriteFile(file, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{file, filepath.Join(dir, "new.pdf")} {
		if err := lateError().OutputFileAndClose(path); err == nil {
			t.Fatal("no error")
		}
	}
	if b, err := os.ReadFile(file); err != nil || string(b) != "old" {
		t.Errorf("%q, %v", b, err)
	}
	wantFiles(t, dir, 1)
}

func TestOnlyAnUnsupportedSyncIsIgnored(t *testing.T) {
	if err := ignoreUnsupported(&os.PathError{Op: "sync", Path: "x", Err: errors.ErrUnsupported}); err != nil {
		t.Error(err)
	}
	if ignoreUnsupported(io.ErrShortWrite) == nil {
		t.Error("an error of the disk is lost")
	}
}

func TestSaveOverAFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("permissions and links of Unix")
	}
	dir := t.TempDir()
	file, link, dangling := filepath.Join(dir, "x.pdf"), filepath.Join(dir, "link"), filepath.Join(dir, "dangling")
	save := func(path string) {
		t.Helper()
		if err := New("", "", "", "").OutputFileAndClose(path); err != nil {
			t.Fatal(err)
		}
		if b, err := os.ReadFile(path); err != nil || !bytes.HasPrefix(b, []byte("%PDF-")) {
			t.Fatalf("%q, %v", b, err)
		}
	}
	mode := func(path string) os.FileMode {
		t.Helper()
		fi, err := os.Lstat(path)
		if err != nil {
			t.Fatal(err)
		}
		return fi.Mode()
	}

	// A new file has the permissions that the umask gives.
	save(file)
	plain := filepath.Join(dir, "plain")
	if f, err := os.Create(plain); err != nil || f.Close() != nil {
		t.Fatal(err)
	}
	if mode(file) != mode(plain) {
		t.Errorf("a new file has %v, not %v", mode(file), mode(plain))
	}

	// An old file keeps its permissions, also through a link.
	if err := os.Chmod(file, 0o604); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("x.pdf", link); err != nil {
		t.Fatal(err)
	}
	save(link)
	if mode(file) != 0o604 || mode(link)&os.ModeSymlink == 0 {
		t.Errorf("the file has %v, the link %v", mode(file), mode(link))
	}
	if err := os.Symlink("target.pdf", dangling); err != nil {
		t.Fatal(err)
	}
	save(dangling)
	if mode(dangling)&os.ModeSymlink == 0 {
		t.Error("the link is gone")
	}
	wantFiles(t, dir, 5)

	if err := New("", "", "", "").OutputFileAndClose(os.DevNull); err != nil {
		t.Error(err)
	}
	// /dev/fd/n of a regular file, as /dev/stdout that a shell redirects.
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, "fd"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, out := range []*os.File{w, f} {
		done := make(chan []byte)
		if out == w {
			go func() { b, _ := io.ReadAll(r); done <- b }()
		}
		path := "/dev/fd/" + strconv.Itoa(int(out.Fd()))
		if err := New("", "", "", "").OutputFileAndClose(path); err != nil {
			t.Error(err)
		}
		if out == w {
			w.Close()
			if b := <-done; !bytes.HasPrefix(b, []byte("%PDF-")) {
				t.Errorf("the pipe got %q", b)
			}
		}
	}

	if os.Geteuid() == 0 {
		return // root may write all
	}
	// A folder that takes no new file: the file itself is written.
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o700)
	save(file)
	if err := New("", "", "", "").OutputFileAndClose(filepath.Join(dir, "new.pdf")); err == nil {
		t.Error("a new file in a folder that is not writable")
	}
	// A file that may not be written stays.
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(file, 0o400); err != nil {
		t.Fatal(err)
	}
	if err := New("", "", "", "").OutputFileAndClose(file); err == nil {
		t.Error("a read-only file was replaced")
	}
}
