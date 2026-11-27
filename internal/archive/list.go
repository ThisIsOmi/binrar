package archive

import (
	"archive/tar"
	"archive/zip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/bodgit/sevenzip"
	"github.com/nwaples/rardecode/v2"
)

// Entry is one item inside an archive.
type Entry struct {
	Name     string // path inside the archive, '/'-separated
	Size     int64  // unpacked size, -1 if unknown
	Dir      bool
	Modified time.Time
}

// List reads an archive's table of contents without extracting anything.
// ZIP, RAR, 7Z and ISO only read their headers; TAR-based formats are read through once.
func (j *Job) List(archive string) ([]Entry, error) {
	f := DetectFormat(archive)
	var out []Entry
	add := func(name string, size int64, dir bool, mod time.Time) {
		name = strings.Trim(strings.ReplaceAll(name, "\\", "/"), "/")
		if name != "" {
			out = append(out, Entry{name, size, dir, mod})
		}
	}
	switch {
	case f == "":
		return nil, errors.New("unrecognised archive type")
	case f == ".zip":
		zr, err := zip.OpenReader(archive)
		if err != nil {
			return nil, err
		}
		defer zr.Close()
		for _, e := range zr.File {
			add(e.Name, int64(e.UncompressedSize64), e.FileInfo().IsDir(), e.Modified)
		}
	case f == ".rar":
		files, err := rardecode.List(archive, j.rarOpts()...)
		if err != nil {
			return nil, passwordHint(err)
		}
		for _, e := range files {
			add(e.Name, e.UnPackedSize, e.IsDir, e.ModificationTime)
		}
	case f == ".7z":
		var rc *sevenzip.ReadCloser
		var err error
		if j.Password != "" {
			rc, err = sevenzip.OpenReaderWithPassword(archive, j.Password)
		} else {
			rc, err = sevenzip.OpenReader(archive)
		}
		if err != nil {
			return nil, passwordHint(err)
		}
		defer rc.Close()
		for _, e := range rc.File {
			add(e.Name, int64(e.UncompressedSize), e.FileInfo().IsDir(), e.Modified)
		}
	case f == ".iso" || f == ".img" || f == ".udf":
		img, err := os.Open(archive)
		if err != nil {
			return nil, err
		}
		defer img.Close()
		files, err := listISO(img)
		if err != nil {
			return nil, err
		}
		for _, e := range files {
			add(e.name, e.size, e.dir, e.mtime)
		}
	case strings.HasPrefix(f, ".tar"):
		file, err := os.Open(archive)
		if err != nil {
			return nil, err
		}
		defer file.Close()
		st, _ := file.Stat()
		j.Total = st.Size()
		r, closer, err := decompressor(&countingReader{file, j}, f)
		if err != nil {
			return nil, err
		}
		defer closer()
		tr := tar.NewReader(r)
		for {
			if j.cancel.Load() {
				return nil, ErrCancelled
			}
			h, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, err
			}
			add(h.Name, h.Size, h.Typeflag == tar.TypeDir, h.ModTime)
		}
	default: // single compressed file such as .gz or .xz
		st, err := os.Stat(archive)
		if err != nil {
			return nil, err
		}
		base := filepath.Base(archive)
		add(strings.TrimSuffix(base, filepath.Ext(base)), -1, false, st.ModTime())
	}
	return out, nil
}
