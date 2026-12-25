package plan

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

var update = flag.Bool("update", false, "rewrite testdata/write/*.golden")

var day = time.Date(2026, 12, 8, 9, 5, 0, 0, time.UTC)

// Each fixture gets SetStatus, AddPR (twice, the second a no-op) and AppendLog;
// the golden file is the result, so any byte changed outside those lines shows in its diff.
func TestWriteGolden(t *testing.T) {
	ins, _ := filepath.Glob("../../testdata/write/*.md")
	for _, in := range ins {
		if refused[filepath.Base(in)] {
			continue
		}
		t.Run(filepath.Base(in), func(t *testing.T) {
			f := copyTo(t, in)
			for _, err := range []error{SetStatus(f, "done"), AddPR(f, "3"), AddPR(f, "3"), AppendLog(f, day, "added\nthree")} {
				if err != nil {
					t.Fatal(err)
				}
			}
			got, _ := os.ReadFile(f)
			golden := strings.TrimSuffix(in, ".md") + ".golden"
			if *update {
				os.WriteFile(golden, got, 0o644)
			}
			want, _ := os.ReadFile(golden)
			if string(got) != string(want) {
				t.Errorf("got:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}

// refused holds front matter the writers must refuse without touching the file.
var refused = map[string]bool{"broken.md": true, "flowmap.md": true}

func TestWriteRefusedUntouched(t *testing.T) {
	for name := range refused {
		in := "../../testdata/write/" + name
		f := copyTo(t, in)
		if SetStatus(f, "done") == nil || AddPR(f, "3") == nil {
			t.Errorf("%s: want an error", name)
		}
		got, _ := os.ReadFile(f)
		want, _ := os.ReadFile(in)
		if string(got) != string(want) {
			t.Errorf("%s changed:\n%s", name, got)
		}
	}
}

func TestWriteKeepsSymlink(t *testing.T) {
	dir := t.TempDir()
	target := copyTo(t, "../../testdata/write/missing.md")
	link := filepath.Join(dir, "link.md")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := SetStatus(link, "done"); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Lstat(link); fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("link replaced by a regular file")
	}
	if b, _ := os.ReadFile(target); !strings.Contains(string(b), "status: done") {
		t.Fatalf("target not updated:\n%s", b)
	}
}

func TestCreate(t *testing.T) {
	root := t.TempDir()
	f, err := Create(root, "proj", "my-slug", "My title", "", "o/r", day)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(f)
	want := "---\nstatus: draft\nrepo: o/r\nprs: []\nblocked_by: []\n---\n# My title\n\n## Why\n\n## Log\n- 2026-12-08 09:05 Captured.\n"
	if string(b) != want {
		t.Fatalf("got %q", b)
	}
	f, err = Create(root, "proj", "idea", "Idea", "  line one\nline two \n", "o/r", day)
	if err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(f)
	if want := "# Idea\n\n## Why\n\nline one\nline two\n\n## Log\n- 2026-12-08 09:05 Captured.\n"; !strings.HasSuffix(string(b), want) {
		t.Fatalf("with why: got %q", b)
	}
	if _, err := Create(root, "proj", "my-slug", "x", "", "", day); err == nil {
		t.Fatal("want error when the file exists")
	}
	if _, err := Create(root, "proj", "Bad Slug", "x", "", "", day); err == nil {
		t.Fatal("want error on a bad slug")
	}
	if _, err := Create(root, "..", "ok", "x", "", "", day); err == nil {
		t.Fatal("want error on a bad project")
	}
}

func copyTo(t *testing.T, src string) string {
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(t.TempDir(), filepath.Base(src))
	if err := os.WriteFile(f, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return f
}

// TestWriteConcurrent: writers of one plan at the same time must not drop each other's change.
func TestWriteConcurrent(t *testing.T) {
	f, err := Create(t.TempDir(), "proj", "s", "S", "", "o/r", day)
	if err != nil {
		t.Fatal(err)
	}
	const n = 30
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			if err := AppendLog(f, day, fmt.Sprintf("entry %d.", i)); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Go(func() {
		if err := SetStatus(f, "active"); err != nil {
			t.Error(err)
		}
	})
	wg.Wait()
	b, _ := os.ReadFile(f)
	for i := range n {
		if !strings.Contains(string(b), fmt.Sprintf("entry %d.\n", i)) {
			t.Errorf("entry %d lost", i)
		}
	}
	if !strings.Contains(string(b), "status: active\n") {
		t.Error("status lost")
	}
}
