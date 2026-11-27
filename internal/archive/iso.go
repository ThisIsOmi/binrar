// ISO disc image reader: UDF (Windows / DVD / Blu-ray images) and ISO 9660 (+ Joliet, Rock Ridge).
// Files are streamed straight out of the image by sector ranges - nothing is buffered to disk.
package archive

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
	"time"
	"unicode/utf16"
)

const sector = 2048

type isoExtent struct {
	off, n int64
	zero   bool
}

type isoFile struct {
	name    string
	dir     bool
	size    int64
	extents []isoExtent
	mtime   time.Time
	inline  []byte // tiny files stored inside the UDF entry itself
}

func (f *isoFile) reader(img io.ReaderAt) io.Reader {
	if f.inline != nil {
		return bytes.NewReader(f.inline)
	}
	rs := make([]io.Reader, 0, len(f.extents))
	left := f.size
	for _, e := range f.extents {
		n := min(e.n, left)
		if n <= 0 {
			break
		}
		if e.zero {
			rs = append(rs, io.LimitReader(zeroReader{}, n))
		} else {
			rs = append(rs, io.NewSectionReader(img, e.off, n))
		}
		left -= n
	}
	return io.MultiReader(rs...)
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) { clear(p); return len(p), nil }

func readAt(img io.ReaderAt, off int64, n int) ([]byte, error) {
	b := make([]byte, n)
	_, err := img.ReadAt(b, off)
	if err == io.EOF {
		err = nil
	}
	return b, err
}

// listISO returns every file and folder in the image, preferring UDF, then Joliet, then ISO 9660.
func listISO(img io.ReaderAt) ([]*isoFile, error) {
	if files, err := listUDF(img); err == nil && len(files) > 0 {
		return files, nil
	}
	return list9660(img)
}

// ---------------------------------------------------------------- ISO 9660 / Joliet / Rock Ridge

func list9660(img io.ReaderAt) ([]*isoFile, error) {
	var pvd, joliet []byte
	for s := int64(16); s < 64; s++ {
		vd, err := readAt(img, s*sector, sector)
		if err != nil {
			return nil, err
		}
		if string(vd[1:6]) != "CD001" {
			break
		}
		switch vd[0] {
		case 1:
			if pvd == nil {
				pvd = vd
			}
		case 2:
			esc := string(vd[88:91])
			if esc == "%/@" || esc == "%/C" || esc == "%/E" {
				joliet = vd
			}
		}
		if vd[0] == 255 {
			break
		}
	}
	if pvd == nil {
		return nil, errors.New("not a recognised ISO image (no ISO 9660 or UDF file system found)")
	}
	vd, isJoliet := pvd, false
	if joliet != nil {
		vd, isJoliet = joliet, true
	}
	root := vd[156 : 156+34]
	var out []*isoFile
	seen := map[int64]bool{}
	var walk func(lba, size int64, prefix string, depth int) error
	walk = func(lba, size int64, prefix string, depth int) error {
		if depth > 64 || seen[lba] {
			return nil
		}
		seen[lba] = true
		data, err := readAt(img, lba*sector, int(size))
		if err != nil {
			return err
		}
		var last *isoFile
		for i := 0; i < len(data); {
			l := int(data[i])
			if l == 0 { // records never span sectors: jump to next one
				i = (i/sector + 1) * sector
				continue
			}
			if i+l > len(data) || l < 34 {
				break
			}
			r := data[i : i+l]
			i += l
			nl := int(r[32])
			if 33+nl > len(r) {
				continue
			}
			raw := r[33 : 33+nl]
			if nl == 1 && (raw[0] == 0 || raw[0] == 1) {
				continue // . and ..
			}
			name := ""
			if isJoliet {
				name = ucs2(raw)
			} else if rr := rockRidgeName(r[33+nl+(1-nl%2):]); rr != "" {
				name = rr
			} else {
				name = strings.ToLower(string(raw))
			}
			if j := strings.LastIndex(name, ";"); j > 0 {
				name = name[:j]
			}
			name = strings.TrimSuffix(name, ".")
			ext := int64(binary.LittleEndian.Uint32(r[2:]))
			dlen := int64(binary.LittleEndian.Uint32(r[10:]))
			flags := r[25]
			full := path.Join(prefix, name)
			if flags&2 != 0 {
				out = append(out, &isoFile{name: full, dir: true})
				if err := walk(ext, dlen, full, depth+1); err != nil {
					return err
				}
				last = nil
				continue
			}
			// multi-extent files (>4 GB) repeat the same name; join the pieces
			if last != nil && last.name == full {
				last.extents = append(last.extents, isoExtent{off: ext * sector, n: dlen})
				last.size += dlen
			} else {
				last = &isoFile{name: full, size: dlen, extents: []isoExtent{{off: ext * sector, n: dlen}},
					mtime: isoTime(r[18:25])}
				out = append(out, last)
			}
		}
		return nil
	}
	err := walk(int64(binary.LittleEndian.Uint32(root[2:])), int64(binary.LittleEndian.Uint32(root[10:])), "", 0)
	return out, err
}

func rockRidgeName(su []byte) string {
	var name []byte
	for len(su) >= 4 {
		l := int(su[2])
		if l < 4 || l > len(su) {
			break
		}
		if su[0] == 'N' && su[1] == 'M' && l >= 5 {
			if su[4]&0x6 == 0 {
				name = append(name, su[5:l]...)
			}
		}
		su = su[l:]
	}
	return string(name)
}

func ucs2(b []byte) string {
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		u = append(u, binary.BigEndian.Uint16(b[i:]))
	}
	return string(utf16.Decode(u))
}

func isoTime(b []byte) time.Time {
	if len(b) < 7 || b[0] == 0 {
		return time.Time{}
	}
	return time.Date(1900+int(b[0]), time.Month(b[1]), int(b[2]), int(b[3]), int(b[4]), int(b[5]), 0,
		time.FixedZone("", int(int8(b[6]))*15*60))
}

// ---------------------------------------------------------------- UDF

type udfVol struct {
	img       io.ReaderAt
	bs        int64
	partStart map[uint16]int64 // partition number -> start sector
	partRefs  []uint16         // partition reference -> partition number
	meta      []isoExtent      // metadata partition mapping (UDF 2.50+), in bytes on disc
	metaRef   int              // partition reference that is the metadata partition, or -1
}

func listUDF(img io.ReaderAt) ([]*isoFile, error) {
	// Volume recognition: NSR02 / NSR03 must be present
	found := false
	for s := int64(16); s < 40; s++ {
		b, err := readAt(img, s*sector, 8)
		if err != nil {
			return nil, err
		}
		id := string(b[1:6])
		if id == "NSR02" || id == "NSR03" {
			found = true
			break
		}
		if id != "BEA01" && id != "CD001" && id != "TEA01" && id != "BOOT2" {
			break
		}
	}
	if !found {
		return nil, errors.New("no UDF")
	}
	avdp, err := readAt(img, 256*sector, sector)
	if err != nil || binary.LittleEndian.Uint16(avdp) != 2 {
		return nil, errors.New("UDF anchor not found")
	}
	vdsLen := int64(binary.LittleEndian.Uint32(avdp[16:]))
	vdsLoc := int64(binary.LittleEndian.Uint32(avdp[20:]))
	v := &udfVol{img: img, bs: sector, partStart: map[uint16]int64{}, metaRef: -1}
	var lvd []byte
	for s := int64(0); s < vdsLen/sector && s < 64; s++ {
		d, err := readAt(img, (vdsLoc+s)*sector, sector)
		if err != nil {
			return nil, err
		}
		switch binary.LittleEndian.Uint16(d) {
		case 5: // partition descriptor
			v.partStart[binary.LittleEndian.Uint16(d[22:])] = int64(binary.LittleEndian.Uint32(d[188:]))
		case 6: // logical volume descriptor
			lvd = d
		}
		if binary.LittleEndian.Uint16(d) == 8 {
			break
		}
	}
	if lvd == nil {
		return nil, errors.New("UDF volume descriptor missing")
	}
	v.bs = int64(binary.LittleEndian.Uint32(lvd[212:]))
	if v.bs == 0 {
		v.bs = sector
	}
	nMaps := int(binary.LittleEndian.Uint32(lvd[268:]))
	maps := lvd[440:]
	var metaFileLoc uint32
	for i, p := 0, 0; i < nMaps && p+2 <= len(maps); i++ {
		typ, l := maps[p], int(maps[p+1])
		if l == 0 || p+l > len(maps) {
			break
		}
		m := maps[p : p+l]
		switch typ {
		case 1:
			v.partRefs = append(v.partRefs, binary.LittleEndian.Uint16(m[4:]))
		case 2:
			pn := binary.LittleEndian.Uint16(m[38:])
			v.partRefs = append(v.partRefs, pn)
			if strings.Contains(string(m[5:28]), "Metadata") {
				v.metaRef = i
				metaFileLoc = binary.LittleEndian.Uint32(m[40:])
			}
		}
		p += l
	}
	if v.metaRef >= 0 { // UDF 2.50+: metadata lives in a file inside the physical partition
		pn := v.partRefs[v.metaRef]
		fe, err := readAt(img, (v.partStart[pn]+int64(metaFileLoc))*v.bs, int(v.bs))
		if err != nil {
			return nil, err
		}
		f, err := v.parseFE(fe, pn)
		if err != nil {
			return nil, fmt.Errorf("UDF metadata: %w", err)
		}
		v.meta = f.extents
	}
	fsdAD := lvd[248:264]
	fsdOff, err := v.longAD(fsdAD)
	if err != nil {
		return nil, err
	}
	fsd, err := readAt(img, fsdOff, int(v.bs))
	if err != nil || binary.LittleEndian.Uint16(fsd) != 256 {
		return nil, errors.New("UDF file set descriptor not found")
	}
	var out []*isoFile
	seen := map[int64]bool{}
	var walk func(icb []byte, prefix string, depth int) error
	walk = func(icb []byte, prefix string, depth int) error {
		off, err := v.longAD(icb)
		if err != nil || depth > 64 || seen[off] {
			return err
		}
		seen[off] = true
		fe, err := readAt(img, off, int(v.bs))
		if err != nil {
			return err
		}
		dir, err := v.parseFE(fe, v.partRefs[binary.LittleEndian.Uint16(icb[8:])])
		if err != nil {
			return err
		}
		data, err := io.ReadAll(dir.reader(img))
		if err != nil {
			return err
		}
		for i := 0; i+38 <= len(data); {
			if binary.LittleEndian.Uint16(data[i:]) != 257 {
				break
			}
			chars := data[i+18]
			lfi := int(data[i+19])
			liu := int(binary.LittleEndian.Uint16(data[i+36:]))
			total := (38 + liu + lfi + 3) &^ 3
			if i+38+liu+lfi > len(data) {
				break
			}
			ficb := data[i+20 : i+36]
			name := udfName(data[i+38+liu : i+38+liu+lfi])
			i += total
			if chars&0x8 != 0 || chars&0x4 != 0 || name == "" { // parent / deleted
				continue
			}
			full := path.Join(prefix, name)
			if chars&0x2 != 0 {
				out = append(out, &isoFile{name: full, dir: true})
				if err := walk(ficb, full, depth+1); err != nil {
					return err
				}
				continue
			}
			foff, err := v.longAD(ficb)
			if err != nil {
				return err
			}
			b, err := readAt(img, foff, int(v.bs))
			if err != nil {
				return err
			}
			f, err := v.parseFE(b, v.partRefs[binary.LittleEndian.Uint16(ficb[8:])])
			if err != nil {
				return fmt.Errorf("%s: %w", full, err)
			}
			f.name = full
			out = append(out, f)
		}
		return nil
	}
	return out, walk(fsd[400:416], "", 0)
}

// longAD converts a long allocation descriptor into a byte offset in the image.
func (v *udfVol) longAD(ad []byte) (int64, error) {
	lbn := int64(binary.LittleEndian.Uint32(ad[4:]))
	ref := int(binary.LittleEndian.Uint16(ad[8:]))
	return v.blockOffset(ref, lbn)
}

func (v *udfVol) blockOffset(ref int, lbn int64) (int64, error) {
	if ref >= len(v.partRefs) {
		return 0, fmt.Errorf("bad UDF partition reference %d", ref)
	}
	if ref == v.metaRef {
		pos := lbn * v.bs
		for _, e := range v.meta {
			if pos < e.n {
				return e.off + pos, nil
			}
			pos -= e.n
		}
		return 0, errors.New("UDF metadata block out of range")
	}
	start, ok := v.partStart[v.partRefs[ref]]
	if !ok {
		return 0, errors.New("UDF partition missing")
	}
	return (start + lbn) * v.bs, nil
}

// parseFE reads a (Extended) File Entry; partNum is the physical partition short_ads refer to.
func (v *udfVol) parseFE(fe []byte, partNum uint16) (*isoFile, error) {
	tag := binary.LittleEndian.Uint16(fe)
	var lea, lad, adStart int
	switch tag {
	case 261:
		lea, lad, adStart = int(binary.LittleEndian.Uint32(fe[168:])), int(binary.LittleEndian.Uint32(fe[172:])), 176
	case 266:
		lea, lad, adStart = int(binary.LittleEndian.Uint32(fe[208:])), int(binary.LittleEndian.Uint32(fe[212:])), 216
	default:
		return nil, fmt.Errorf("unexpected UDF descriptor %d", tag)
	}
	f := &isoFile{size: int64(binary.LittleEndian.Uint64(fe[56:])), dir: fe[16+11] == 4}
	if tag == 261 {
		f.mtime = udfTime(fe[84:96])
	} else {
		f.mtime = udfTime(fe[108:120])
	}
	adType := binary.LittleEndian.Uint16(fe[16+18:]) & 7
	start := adStart + lea
	if start+lad > len(fe) {
		return nil, errors.New("UDF entry too large")
	}
	ads := fe[start : start+lad]
	// physical partition reference for short_ads
	ref := 0
	for i, pn := range v.partRefs {
		if pn == partNum && i != v.metaRef {
			ref = i
		}
	}
	for depth := 0; depth < 32; depth++ {
		var next []byte
		switch adType {
		case 3: // data embedded in the entry itself
			f.inline = append([]byte{}, ads...)
			f.size = min(f.size, int64(len(ads)))
			return f, nil
		case 0, 1:
			step := 8
			if adType == 1 {
				step = 16
			}
			for i := 0; i+step <= len(ads); i += step {
				raw := binary.LittleEndian.Uint32(ads[i:])
				n, typ := int64(raw&0x3FFFFFFF), raw>>30
				if n == 0 {
					break
				}
				lbn := int64(binary.LittleEndian.Uint32(ads[i+4:]))
				r := ref
				if adType == 1 {
					r = int(binary.LittleEndian.Uint16(ads[i+8:]))
				}
				off, err := v.blockOffset(r, lbn)
				if err != nil {
					return nil, err
				}
				if typ == 3 { // continuation: more descriptors stored elsewhere
					aed, err := readAt(v.img, off, int(v.bs))
					if err != nil {
						return nil, err
					}
					l := int(binary.LittleEndian.Uint32(aed[20:]))
					if 24+l <= len(aed) {
						next = aed[24 : 24+l]
					}
					break
				}
				f.extents = append(f.extents, isoExtent{off: off, n: n, zero: typ != 0})
			}
		default:
			return nil, errors.New("unsupported UDF allocation type")
		}
		if next == nil {
			break
		}
		ads = next
	}
	return f, nil
}

func udfName(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	switch b[0] {
	case 8:
		r := make([]rune, 0, len(b)-1)
		for _, c := range b[1:] {
			r = append(r, rune(c))
		}
		return string(r)
	case 16:
		return ucs2(b[1:])
	}
	return string(b[1:])
}

func udfTime(b []byte) time.Time {
	y := int(binary.LittleEndian.Uint16(b[2:]))
	if y == 0 {
		return time.Time{}
	}
	return time.Date(y, time.Month(b[4]), int(b[5]), int(b[6]), int(b[7]), int(b[8]), 0, time.UTC)
}

// ---------------------------------------------------------------- extraction

func (j *Job) extractISO(archive, dest string) error {
	img, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer img.Close()
	files, err := listISO(img)
	if err != nil {
		return err
	}
	for _, f := range files {
		if !f.dir && j.want(f.name) {
			j.Total += f.size
		}
	}
	j.checkSpace(dest, j.Total)
	for _, f := range files {
		f := f
		open := func() (io.ReadCloser, error) { return io.NopCloser(f.reader(img)), nil }
		if err := j.entry(dest, f.name, f.dir, open, f.mtime); err != nil {
			return err
		}
	}
	return nil
}
