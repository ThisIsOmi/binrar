package archive

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func makeTree(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "src")
	big := make([]byte, 3<<20)
	rand.Read(big)
	files := map[string][]byte{
		"data/random.bin":      big,
		"data/text.txt":        bytes.Repeat([]byte("binrar streams data\n"), 50000),
		"data/sub/üñíçødé.txt": []byte("unicode name"),
		"data/sub/already.jpg": bytes.Repeat([]byte{1, 2, 3}, 1000),
		"empty.dat":            {},
	}
	for name, data := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	os.MkdirAll(filepath.Join(root, "empty-folder"), 0o755)
	return root
}

func sameTree(t *testing.T, a, b string) {
	t.Helper()
	filepath.Walk(a, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			t.Fatal(err)
		}
		rel, _ := filepath.Rel(a, p)
		q := filepath.Join(b, rel)
		qi, err := os.Stat(q)
		if err != nil {
			t.Errorf("missing %s", rel)
			return nil
		}
		if info.IsDir() != qi.IsDir() {
			t.Errorf("type mismatch %s", rel)
		}
		if !info.IsDir() {
			x, _ := os.ReadFile(p)
			y, _ := os.ReadFile(q)
			if !bytes.Equal(x, y) {
				t.Errorf("content differs: %s", rel)
			}
		}
		return nil
	})
}

func TestRoundTrip(t *testing.T) {
	src := makeTree(t)
	for _, ext := range CompressFormats {
		t.Run(ext, func(t *testing.T) {
			dir := t.TempDir()
			out := filepath.Join(dir, "out", "backup"+ext)
			if err := (&Job{}).Compress([]string{src}, out, 6); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(out + ".part"); !os.IsNotExist(err) {
				t.Error(".part file left behind")
			}
			dest := filepath.Join(dir, "extracted")
			j := &Job{}
			if err := j.Extract(out, dest); err != nil {
				t.Fatal(err)
			}
			sameTree(t, src, filepath.Join(dest, "src"))
		})
	}
}

func TestZipSlipBlocked(t *testing.T) {
	dir := t.TempDir()
	evil := filepath.Join(dir, "evil.zip")
	f, _ := os.Create(evil)
	zw := zip.NewWriter(f)
	for _, name := range []string{"../../escaped.txt", "C:/Windows/escaped.txt", "ok.txt"} {
		w, _ := zw.Create(name)
		w.Write([]byte("x"))
	}
	zw.Close()
	f.Close()
	dest := filepath.Join(dir, "a", "b", "dest")
	if err := (&Job{}).Extract(evil, dest); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "a", "escaped.txt")); err == nil {
		t.Fatal("zip-slip entry escaped the destination")
	}
	if _, err := os.Stat(filepath.Join(dest, "ok.txt")); err != nil {
		t.Fatal("normal entry missing")
	}
}

func TestCancelRemovesPartialOutput(t *testing.T) {
	src := makeTree(t)
	out := filepath.Join(t.TempDir(), "x.zip")
	j := &Job{}
	j.Cancel()
	if err := j.Compress([]string{src}, out, 6); err != ErrCancelled {
		t.Fatalf("want ErrCancelled, got %v", err)
	}
	for _, p := range []string{out, out + ".part"} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s should not exist after cancel", filepath.Base(p))
		}
	}
}

func TestDetectFormat(t *testing.T) {
	cases := map[string]string{
		"a.ZIP": ".zip", "game.part1.rar": ".rar", "x.7z.001": ".7z", "b.tgz": ".tar.gz",
		"c.tar.zst": ".tar.zst", "disc.iso": ".iso", "notes.txt": "",
	}
	for in, want := range cases {
		if got := DetectFormat(in); got != want {
			t.Errorf("DetectFormat(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestListAndSelectiveExtract(t *testing.T) {
	src := makeTree(t)
	dir := t.TempDir()
	for _, ext := range []string{".zip", ".tar.zst"} {
		out := filepath.Join(dir, "b"+ext)
		if err := (&Job{}).Compress([]string{src}, out, 6); err != nil {
			t.Fatal(err)
		}
		entries, err := (&Job{}).List(out)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, e := range entries {
			if e.Name == "src/data/random.bin" && e.Size == 3<<20 {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s: listing missing src/data/random.bin: %v", ext, entries)
		}
		dest := filepath.Join(dir, "sel"+ext)
		j := &Job{Only: []string{"src/data/sub", "src/empty.dat"}}
		if err := j.Extract(out, dest); err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"src/data/sub/üñíçødé.txt", "src/data/sub/already.jpg", "src/empty.dat"} {
			if _, err := os.Stat(filepath.Join(dest, want)); err != nil {
				t.Errorf("%s: selected %s not extracted", ext, want)
			}
		}
		if _, err := os.Stat(filepath.Join(dest, "src/data/random.bin")); err == nil {
			t.Errorf("%s: unselected file was extracted", ext)
		}
	}
}

func TestLevels(t *testing.T) {
	src := makeTree(t)
	dir := t.TempDir()
	var sizes []int64
	for _, lv := range []int{LevelFast, LevelNormal, LevelMaximum} {
		out := filepath.Join(dir, fmt.Sprintf("l%d.tar.zst", lv))
		if err := (&Job{}).Compress([]string{src}, out, lv); err != nil {
			t.Fatal(err)
		}
		dest := filepath.Join(dir, fmt.Sprintf("x%d", lv))
		if err := (&Job{}).Extract(out, dest); err != nil {
			t.Fatal(err)
		}
		sameTree(t, src, filepath.Join(dest, "src"))
		st, _ := os.Stat(out)
		sizes = append(sizes, st.Size())
	}
	if sizes[2] > sizes[0] {
		t.Errorf("maximum (%d bytes) should not be larger than fast (%d bytes)", sizes[2], sizes[0])
	}
}

func TestZstdWindow(t *testing.T) {
	for in, want := range map[int64]int{0: 1 << 20, 3 << 20: 4 << 20, 1 << 40: 128 << 20} {
		if got := zstdWindow(in); got != want {
			t.Errorf("zstdWindow(%d) = %d, want %d", in, got, want)
		}
	}
}
