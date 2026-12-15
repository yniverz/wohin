package store

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	_ "image/gif" // decoders
	"image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// Photo sizes (long edge).
const (
	photoMax = 1600
	thumbMax = 480
)

func thumbName(file string) string { return strings.TrimSuffix(file, ".jpg") + "_t.jpg" }

// Photos of an entry in display order.
func (s *Store) Photos(id int64) ([]Photo, error) {
	rows, err := s.db.Query(`SELECT id, file, width, height FROM photos WHERE entry_id = ? ORDER BY pos, id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Photo{}
	for rows.Next() {
		var p Photo
		if err := rows.Scan(&p.ID, &p.File, &p.Width, &p.Height); err != nil {
			return nil, err
		}
		p.Thumb = thumbName(p.File)
		out = append(out, p)
	}
	return out, rows.Err()
}

// AddPhoto stores an uploaded image downscaled (and turned upright, using the camera's EXIF orientation).
func (s *Store) AddPhoto(id int64, data []byte, actor string) (Photo, error) {
	e, err := s.Get(id)
	if err != nil {
		return Photo{}, err
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return Photo{}, userErr("not an image wohin can read (JPEG, PNG, GIF or WebP): %v", err)
	}
	orient := jpegOrientation(data)
	full := orient2(scale(img, photoMax), orient)
	thumb := orient2(scale(img, thumbMax), orient)
	var rb [12]byte
	if _, err := rand.Read(rb[:]); err != nil {
		return Photo{}, err
	}
	file := hex.EncodeToString(rb[:]) + ".jpg"
	if err := writeJPEG(filepath.Join(s.PhotoDir(), file), full, 82); err != nil {
		return Photo{}, err
	}
	if err := writeJPEG(filepath.Join(s.PhotoDir(), thumbName(file)), thumb, 78); err != nil {
		_ = os.Remove(filepath.Join(s.PhotoDir(), file))
		return Photo{}, err
	}
	b := full.Bounds()
	p := Photo{File: file, Thumb: thumbName(file), Width: b.Dx(), Height: b.Dy()}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.unix()
	res, err := s.db.Exec(`INSERT INTO photos(entry_id, file, width, height, pos, created)
		VALUES (?,?,?,?, COALESCE((SELECT MAX(pos)+1 FROM photos WHERE entry_id = ?), 0), ?)`, id, file, p.Width, p.Height, id, now)
	if err != nil {
		s.removeFiles([]string{file})
		return p, err
	}
	p.ID, _ = res.LastInsertId()
	_ = addEvent(s.db, now, id, e.Name, "photo", "photo added", actor)
	return p, nil
}

// DeletePhoto removes one photo of an entry.
func (s *Store) DeletePhoto(entryID, photoID int64, actor string) error {
	var file string
	if err := s.db.QueryRow(`SELECT file FROM photos WHERE id = ? AND entry_id = ?`, photoID, entryID).Scan(&file); err != nil {
		return ErrNotFound
	}
	if _, err := s.db.Exec(`DELETE FROM photos WHERE id = ?`, photoID); err != nil {
		return err
	}
	s.removeFiles([]string{file})
	if e, err := s.Get(entryID); err == nil {
		_ = addEvent(s.db, s.unix(), entryID, e.Name, "photo", "photo removed", actor)
	}
	return nil
}

// MakeCover moves a photo to the front.
func (s *Store) MakeCover(entryID, photoID int64) error {
	res, err := s.db.Exec(`UPDATE photos SET pos = (SELECT MIN(pos)-1 FROM photos WHERE entry_id = ?) WHERE id = ? AND entry_id = ?`, entryID, photoID, entryID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// PhotoFile returns the path of a stored photo file (or its thumbnail), if it exists.
func (s *Store) PhotoFile(name string) (string, error) {
	if name == "" || strings.ContainsAny(name, `/\`) || strings.HasPrefix(name, ".") || !strings.HasSuffix(name, ".jpg") {
		return "", ErrNotFound
	}
	p := filepath.Join(s.PhotoDir(), name)
	if _, err := os.Stat(p); err != nil {
		return "", ErrNotFound
	}
	return p, nil
}

// RemoveFiles deletes photo files (and their thumbnails) after their entry was deleted.
func (s *Store) removeFiles(files []string) {
	for _, f := range files {
		_ = os.Remove(filepath.Join(s.PhotoDir(), f))
		_ = os.Remove(filepath.Join(s.PhotoDir(), thumbName(f)))
	}
}

// RemoveFiles is the exported form for callers of Delete.
func (s *Store) RemoveFiles(files []string) { s.removeFiles(files) }

func writeJPEG(path string, img image.Image, q int) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o640)
	if err != nil {
		return err
	}
	if err := jpeg.Encode(f, img, &jpeg.Options{Quality: q}); err != nil {
		f.Close()
		_ = os.Remove(path)
		return err
	}
	return f.Close()
}

// scale fits img into max×max (never enlarges), on white (for transparent PNGs).
func scale(img image.Image, max int) *image.RGBA {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w > max || h > max {
		if w >= h {
			h = h * max / w
			w = max
		} else {
			w = w * max / h
			h = max
		}
	}
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), &image.Uniform{color.White}, image.Point{}, draw.Src)
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Over, nil)
	return dst
}

// orient2 applies an EXIF orientation (1–8) so the picture is upright.
func orient2(src *image.RGBA, o int) *image.RGBA {
	if o < 2 || o > 8 {
		return src
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dw, dh := w, h
	if o >= 5 {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var nx, ny int
			switch o {
			case 2: // mirror horizontal
				nx, ny = w-1-x, y
			case 3: // rotate 180
				nx, ny = w-1-x, h-1-y
			case 4: // mirror vertical
				nx, ny = x, h-1-y
			case 5: // transpose
				nx, ny = y, x
			case 6: // rotate 90 CW
				nx, ny = h-1-y, x
			case 7: // transverse
				nx, ny = h-1-y, w-1-x
			case 8: // rotate 90 CCW
				nx, ny = y, w-1-x
			}
			dst.SetRGBA(nx, ny, src.RGBAAt(b.Min.X+x, b.Min.Y+y))
		}
	}
	return dst
}

// jpegOrientation reads the EXIF orientation tag of a JPEG (1 = normal, 0 = none/unknown).
func jpegOrientation(d []byte) int {
	if len(d) < 4 || d[0] != 0xFF || d[1] != 0xD8 {
		return 0
	}
	i := 2
	for i+4 <= len(d) {
		if d[i] != 0xFF {
			return 0
		}
		marker := d[i+1]
		if marker == 0xDA || marker == 0xD9 { // start of scan / end: no EXIF before the image data
			return 0
		}
		size := int(binary.BigEndian.Uint16(d[i+2:]))
		if size < 2 || i+2+size > len(d) {
			return 0
		}
		seg := d[i+4 : i+2+size]
		if marker == 0xE1 && len(seg) > 14 && string(seg[:6]) == "Exif\x00\x00" {
			o, _ := tiffOrientation(seg[6:])
			return o
		}
		i += 2 + size
	}
	return 0
}

func tiffOrientation(t []byte) (int, error) {
	if len(t) < 8 {
		return 0, errors.New("short")
	}
	var bo binary.ByteOrder
	switch string(t[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 0, errors.New("bad byte order")
	}
	off := int(bo.Uint32(t[4:]))
	if off < 8 || off+2 > len(t) {
		return 0, errors.New("bad offset")
	}
	n := int(bo.Uint16(t[off:]))
	for k := 0; k < n; k++ {
		e := off + 2 + k*12
		if e+12 > len(t) {
			break
		}
		if bo.Uint16(t[e:]) == 0x0112 {
			return int(bo.Uint16(t[e+8:])), nil
		}
	}
	return 0, nil
}

// SmallJPEG turns an uploaded image into an upright JPEG of at most max pixels on the long edge (for a language model).
func SmallJPEG(data []byte, max int) ([]byte, error) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, userErr("not an image wohin can read (JPEG, PNG, GIF or WebP): %v", err)
	}
	small := orient2(scale(img, max), jpegOrientation(data))
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, small, &jpeg.Options{Quality: 82}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
