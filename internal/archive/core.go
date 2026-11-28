// Package archive is the BinRAR engine: streaming (FIFO) compression and extraction.
// BinRAR archive engine: streaming (FIFO) compress / extract.
// Data path is always  source --(4 MB chunks)--> destination.  No temp files anywhere.
package archive

import (
	"archive/tar"
	"archive/zip"
	"compress/bzip2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/andybalholm/brotli"
	"github.com/bodgit/sevenzip"
	kflate "github.com/klauspost/compress/flate"
	kgzip "github.com/klauspost/compress/gzip"
	"github.com/klauspost/compress/zstd"
	"github.com/nwaples/rardecode/v2"
	"github.com/pierrec/lz4/v4"
	"github.com/ulikunitz/xz"
	"github.com/ulikunitz/xz/lzma"
)

const chunk = 4 << 20

var ErrCancelled = errors.New("cancelled")

// Job carries progress reporting and cancellation.
type Job struct {
	Total    int64
	done     atomic.Int64
	Current  atomic.Value // string
	cancel   atomic.Bool
	Log      func(string)
	Password string
	// Only, when non-empty, limits extraction to these entries (and everything inside selected folders).
	Only []string
}

// want reports whether an archive entry is part of the selection.
func (j *Job) want(name string) bool {
	if len(j.Only) == 0 {
		return true
	}
	name = strings.Trim(strings.ReplaceAll(name, "\\", "/"), "/")
	for _, sel := range j.Only {
		sel = strings.Trim(sel, "/")
		if name == sel || strings.HasPrefix(name, sel+"/") {
			return true
		}
	}
	return false
}

func (j *Job) Cancel()     { j.cancel.Store(true) }
func (j *Job) Done() int64 { return j.done.Load() }
func (j *Job) logf(f string, a ...any) {
	if j.Log != nil {
		j.Log(fmt.Sprintf(f, a...))
	}
}

// pump is the FIFO: read a chunk, write a chunk.
func (j *Job) pump(dst io.Writer, src io.Reader, name string, count bool) error {
	j.Current.Store(name)
	buf := make([]byte, chunk)
	for {
		if j.cancel.Load() {
			return ErrCancelled
		}
		n, err := src.Read(buf)
		if n > 0 {
			if _, werr := dst.Write(buf[:n]); werr != nil {
				return werr
			}
			if count {
				j.done.Add(int64(n))
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// countingReader counts bytes read from the (compressed) archive for progress.
type countingReader struct {
	r io.Reader
	j *Job
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.j.done.Add(int64(n))
	return n, err
}

var noRecompress = map[string]bool{}

func init() {
	for _, e := range strings.Fields(".zip .7z .rar .gz .bz2 .xz .zst .tgz .jpg .jpeg .png .gif .webp .heic " +
		".mp4 .mkv .mov .avi .webm .mp3 .aac .m4a .ogg .opus .flac .pdf .docx .xlsx .pptx .apk .iso .cab .pak") {
		noRecompress[e] = true
	}
}

func DetectFormat(name string) string {
	n := strings.ToLower(name)
	alias := map[string]string{".tgz": ".tar.gz", ".tbz2": ".tar.bz2", ".txz": ".tar.xz"}
	for _, e := range []string{".tar.gz", ".tar.bz2", ".tar.xz", ".tar.zst", ".tgz", ".tbz2", ".txz",
		".tar.lz4", ".tar.lzma", ".tar.br", ".zip", ".tar", ".7z", ".rar", ".gz", ".bz2", ".xz", ".zst",
		".lz4", ".lzma", ".br", ".iso", ".img", ".udf"} {
		if strings.HasSuffix(n, e) {
			if a, ok := alias[e]; ok {
				return a
			}
			return e
		}
	}
	// split 7z volumes: game.7z.001
	if strings.HasSuffix(n, ".7z.001") {
		return ".7z"
	}
	return ""
}

// safeJoin blocks "zip-slip" entries like ../../Windows/x.dll or C:\x.
func safeJoin(base, name string) (string, error) {
	name = strings.ReplaceAll(name, "\\", "/")
	if len(name) > 1 && name[1] == ':' {
		name = name[2:]
	}
	name = strings.TrimLeft(name, "/")
	target := filepath.Join(base, filepath.FromSlash(name))
	rel, err := filepath.Rel(base, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("unsafe path in archive, skipped: %s", name)
	}
	return target, nil
}

// writeFile streams src into target via target.part, renamed when complete.
func (j *Job) writeFile(target string, src io.Reader, name string, count bool, mtime time.Time) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	part := target + ".part"
	f, err := os.Create(part)
	if err != nil {
		return err
	}
	err = j.pump(f, src, name, count)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(part)
		return err
	}
	os.Remove(target) // overwrite existing
	if err := os.Rename(part, target); err != nil {
		return err
	}
	if !mtime.IsZero() {
		os.Chtimes(target, mtime, mtime)
	}
	return nil
}

func (j *Job) checkSpace(dir string, need int64) {
	free, err := freeSpace(dir)
	if err != nil {
		return
	}
	if need > 0 {
		j.logf("Destination free space: %s (needs up to %s)", Human(free), Human(need))
		if free < need {
			j.logf("WARNING: destination may not have enough space")
		}
	} else {
		j.logf("Destination free space: %s", Human(free))
	}
}

func Human(n int64) string {
	f := float64(n)
	for _, u := range []string{"B", "KB", "MB", "GB"} {
		if f < 1024 {
			return fmt.Sprintf("%.1f %s", f, u)
		}
		f /= 1024
	}
	return fmt.Sprintf("%.1f TB", f)
}

// ---------------------------------------------------------------- compress

type item struct {
	path, arc string
	dir       bool
	info      fs.FileInfo
}

func collect(sources []string) ([]item, int64, error) {
	var items []item
	var total int64
	for _, s := range sources {
		s, _ = filepath.Abs(s)
		parent := filepath.Dir(strings.TrimRight(s, `\/`))
		err := filepath.WalkDir(s, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(parent, p)
			rel = filepath.ToSlash(rel)
			if d.IsDir() {
				items = append(items, item{p, rel + "/", true, info})
			} else if info.Mode().IsRegular() {
				items = append(items, item{p, rel, false, info})
				total += info.Size()
			}
			return nil
		})
		if err != nil {
			return nil, 0, err
		}
	}
	return items, total, nil
}

var CompressFormats = []string{".tar.zst", ".zip", ".tar.gz", ".tar.xz", ".tar"}

// Compression levels (1-9 scale, as in most archivers).
const (
	LevelFast    = 3
	LevelNormal  = 6
	LevelMaximum = 9
)

// zstdWindow picks the look-back window: up to 128 MB (the largest that standard zstd
// tools, 7-Zip and Windows open without special options), but no bigger than the data.
func zstdWindow(total int64) int {
	w := 1 << 20
	for w < 128<<20 && int64(w) < total {
		w <<= 1
	}
	return w
}

func zstdLevel(level int) zstd.EncoderLevel {
	// Measured on a mixed 300 MB set: "better" is both faster and smaller than "default",
	// so Fast and Normal share it; Maximum is where the large window pays off.
	if level <= LevelNormal {
		return zstd.SpeedBetterCompression
	}
	return zstd.SpeedBestCompression
}

// solidOrder puts folders first, then files grouped by type, then by name. In a solid
// archive similar files end up next to each other, which compresses noticeably better.
func solidOrder(items []item) {
	sort.SliceStable(items, func(a, b int) bool {
		x, y := items[a], items[b]
		if x.dir != y.dir {
			return x.dir
		}
		if x.dir {
			return x.arc < y.arc
		}
		ex, ey := strings.ToLower(filepath.Ext(x.arc)), strings.ToLower(filepath.Ext(y.arc))
		if ex != ey {
			return ex < ey
		}
		bx, by := strings.ToLower(path.Base(x.arc)), strings.ToLower(path.Base(y.arc))
		if bx != by {
			return bx < by
		}
		return x.arc < y.arc
	})
}

func (j *Job) Compress(sources []string, out string, level int) (err error) {
	out, _ = filepath.Abs(out)
	fmtName := DetectFormat(out)
	ok := false
	for _, f := range CompressFormats {
		ok = ok || f == fmtName
	}
	if !ok {
		return fmt.Errorf("output must end in one of %v", CompressFormats)
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	items, total, err := collect(sources)
	if err != nil {
		return err
	}
	j.Total = total
	j.logf("Compressing %d items (%s) -> %s", len(items), Human(total), out)
	j.checkSpace(filepath.Dir(out), total)

	part := out + ".part"
	f, err := os.Create(part)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			os.Remove(part)
			return
		}
		os.Remove(out)
		err = os.Rename(part, out)
	}()

	if fmtName == ".zip" {
		zw := zip.NewWriter(f)
		zw.RegisterCompressor(zip.Deflate, func(w io.Writer) (io.WriteCloser, error) {
			return kflate.NewWriter(w, max(1, min(level, 9)))
		})
		for _, it := range items {
			h, _ := zip.FileInfoHeader(it.info)
			h.Name = it.arc
			if it.dir {
				h.Method = zip.Store
				if _, err := zw.CreateHeader(h); err != nil {
					return err
				}
				continue
			}
			h.Method = zip.Deflate
			if noRecompress[strings.ToLower(filepath.Ext(it.path))] {
				h.Method = zip.Store
			}
			w, err := zw.CreateHeader(h) // streams; ZIP64 handled automatically
			if err != nil {
				return err
			}
			if err := j.copyFile(w, it); err != nil {
				return err
			}
		}
		return zw.Close()
	}

	var cw io.WriteCloser
	switch fmtName {
	case ".tar.gz":
		cw, _ = kgzip.NewWriterLevel(f, max(1, min(level, 9)))
	case ".tar.xz":
		cw, err = xz.WriterConfig{DictCap: min(zstdWindow(total), 64<<20)}.NewWriter(f)
	case ".tar.zst":
		cw, err = zstd.NewWriter(f, zstd.WithEncoderLevel(zstdLevel(level)),
			zstd.WithWindowSize(zstdWindow(total)), zstd.WithEncoderCRC(true))
	}
	if err != nil {
		return err
	}
	var w io.Writer = f
	if cw != nil {
		w = cw
	}
	solidOrder(items)
	tw := tar.NewWriter(w)
	for _, it := range items {
		h, _ := tar.FileInfoHeader(it.info, "")
		h.Name = it.arc
		h.Format = tar.FormatPAX
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		if !it.dir {
			if err := j.copyFile(tw, it); err != nil {
				return err
			}
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	if cw != nil {
		return cw.Close()
	}
	return nil
}

func (j *Job) copyFile(w io.Writer, it item) error {
	src, err := os.Open(it.path)
	if err != nil {
		return err
	}
	defer src.Close()
	return j.pump(w, src, it.arc, true)
}

// ---------------------------------------------------------------- extract

func (j *Job) Extract(archive, dest string) error {
	archive, _ = filepath.Abs(archive)
	dest, _ = filepath.Abs(dest)
	f := DetectFormat(archive)
	if f == "" {
		return errors.New("unrecognised archive type")
	}
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return err
	}
	j.logf("Extracting %s -> %s", filepath.Base(archive), dest)
	switch {
	case f == ".zip":
		return j.extractZip(archive, dest)
	case f == ".rar":
		return j.extractRar(archive, dest)
	case f == ".7z":
		return j.extract7z(archive, dest)
	case f == ".iso" || f == ".img" || f == ".udf":
		return j.extractISO(archive, dest)
	case strings.HasPrefix(f, ".tar"):
		return j.extractTar(archive, f, dest)
	default:
		return j.extractSingle(archive, f, dest)
	}
}

func (j *Job) entry(dest, name string, isDir bool, src func() (io.ReadCloser, error), mtime time.Time) error {
	if !j.want(name) {
		return nil
	}
	target, err := safeJoin(dest, name)
	if err != nil {
		j.logf("%v", err)
		return nil
	}
	if isDir {
		return os.MkdirAll(target, 0o755)
	}
	r, err := src()
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	defer r.Close()
	if err := j.writeFile(target, r, name, true, mtime); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

func (j *Job) extractZip(archive, dest string) error {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer zr.Close()
	zr.RegisterDecompressor(zip.Deflate, func(r io.Reader) io.ReadCloser { return kflate.NewReader(r) })
	for _, f := range zr.File {
		if j.want(f.Name) {
			j.Total += int64(f.UncompressedSize64)
		}
	}
	j.checkSpace(dest, j.Total)
	for _, f := range zr.File {
		if err := j.entry(dest, f.Name, f.FileInfo().IsDir(), f.Open, f.Modified); err != nil {
			return err
		}
	}
	return nil
}

func (j *Job) rarOpts() []rardecode.Option {
	if j.Password != "" {
		return []rardecode.Option{rardecode.Password(j.Password)}
	}
	return nil
}

func (j *Job) extractRar(archive, dest string) error {
	if list, err := rardecode.List(archive, j.rarOpts()...); err == nil {
		for _, f := range list {
			if !f.IsDir && j.want(f.Name) {
				j.Total += f.UnPackedSize
			}
		}
	}
	j.checkSpace(dest, j.Total)
	rc, err := rardecode.OpenReader(archive, j.rarOpts()...) // follows .part2.rar etc. automatically
	if err != nil {
		return passwordHint(err)
	}
	defer rc.Close()
	for { // sequential pass - fast even for solid archives
		h, err := rc.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return passwordHint(err)
		}
		if !j.want(h.Name) {
			continue // rardecode skips the unread data on the next call
		}
		if h.IsDir {
			if t, e := safeJoin(dest, h.Name); e == nil {
				os.MkdirAll(t, 0o755)
			}
			continue
		}
		target, e := safeJoin(dest, h.Name)
		if e != nil {
			j.logf("%v", e)
			continue
		}
		if h.LinkType != 0 { // RAR5 links: 4 = hard link, 5 = file copy -> copy the already-extracted file
			src, e2 := safeJoin(dest, h.LinkTarget)
			if f, e3 := os.Open(src); e2 == nil && e3 == nil && (h.LinkType == 4 || h.LinkType == 5) {
				err = j.writeFile(target, f, h.Name, false, h.ModificationTime)
				f.Close()
				if err != nil {
					return err
				}
			} else {
				j.logf("skipped link: %s -> %s", h.Name, h.LinkTarget)
			}
			continue
		}
		if err := j.writeFile(target, rc, h.Name, true, h.ModificationTime); err != nil {
			return passwordHint(fmt.Errorf("%s: %w", h.Name, err))
		}
	}
}

func (j *Job) extract7z(archive, dest string) error {
	var rc *sevenzip.ReadCloser
	var err error
	if j.Password != "" {
		rc, err = sevenzip.OpenReaderWithPassword(archive, j.Password)
	} else {
		rc, err = sevenzip.OpenReader(archive)
	}
	if err != nil {
		return passwordHint(err)
	}
	defer rc.Close()
	for _, f := range rc.File {
		if j.want(f.Name) {
			j.Total += int64(f.UncompressedSize)
		}
	}
	j.checkSpace(dest, j.Total)
	for _, f := range rc.File { // in-order access keeps solid blocks streaming
		if err := j.entry(dest, f.Name, f.FileInfo().IsDir(), f.Open, f.Modified); err != nil {
			return passwordHint(err)
		}
	}
	return nil
}

func decompressor(r io.Reader, f string) (io.Reader, func(), error) {
	switch strings.TrimPrefix(f, ".tar") {
	case ".gz":
		g, err := kgzip.NewReader(r)
		return g, func() {}, err
	case ".bz2":
		return bzip2.NewReader(r), func() {}, nil
	case ".xz":
		x, err := xz.NewReader(r)
		return x, func() {}, err
	case ".lz4":
		return lz4.NewReader(r), func() {}, nil
	case ".lzma":
		l, err := lzma.NewReader(r)
		return l, func() {}, err
	case ".br":
		return brotli.NewReader(r), func() {}, nil
	case ".zst":
		z, err := zstd.NewReader(r, zstd.WithDecoderLowmem(true))
		if err != nil {
			return nil, nil, err
		}
		return z, z.Close, nil
	}
	return r, func() {}, nil
}

func (j *Job) extractTar(archive, f, dest string) error {
	file, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer file.Close()
	st, _ := file.Stat()
	j.Total = st.Size() // progress = compressed bytes consumed
	j.checkSpace(dest, 0)
	r, closer, err := decompressor(&countingReader{file, j}, f)
	if err != nil {
		return err
	}
	defer closer()
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if !j.want(h.Name) {
			continue
		}
		target, e := safeJoin(dest, h.Name)
		if e != nil {
			j.logf("%v", e)
			continue
		}
		switch h.Typeflag {
		case tar.TypeDir:
			os.MkdirAll(target, 0o755)
		case tar.TypeReg:
			if err := j.writeFile(target, tr, h.Name, false, h.ModTime); err != nil {
				return err
			}
		default:
			j.logf("skipped link/special entry: %s", h.Name)
		}
	}
}

func (j *Job) extractSingle(archive, f, dest string) error {
	file, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer file.Close()
	st, _ := file.Stat()
	j.Total = st.Size()
	j.checkSpace(dest, 0)
	r, closer, err := decompressor(&countingReader{file, j}, f)
	if err != nil {
		return err
	}
	defer closer()
	name := strings.TrimSuffix(filepath.Base(archive), filepath.Ext(archive))
	return j.writeFile(filepath.Join(dest, name), r, name, false, time.Time{})
}

func passwordHint(err error) error {
	if err == nil {
		return nil
	}
	s := strings.ToLower(err.Error())
	if strings.Contains(s, "password") || strings.Contains(s, "checksum") || strings.Contains(s, "crc") {
		return fmt.Errorf("%w\n\n(If the archive is password-protected, enter the password and try again.)", err)
	}
	return err
}
