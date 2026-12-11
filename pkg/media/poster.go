package media

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"image"
	"image/jpeg"
	_ "image/png"
	"io"
	"os"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// Poster scales the already-open source handle. No decoder reopens an untrusted path.
// A nil result tells the HTTP layer to serve the original for small or unsupported images.
func (s *Service) Poster(ctx context.Context, id string, file *os.File, info os.FileInfo) ([]byte, error) {
	var data []byte
	modified := info.ModTime().UnixNano()
	read := func() error {
		return s.db.QueryRowContext(ctx, "SELECT jpeg FROM posters WHERE item=? AND path=? AND modified=? AND size=?", id, file.Name(), modified, info.Size()).Scan(&data)
	}
	if err := read(); err == nil {
		return data, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	// Bound allocations while multiple clients fill a new poster wall.
	select {
	case s.posterSlots <- struct{}{}:
		defer func() { <-s.posterSlots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if err := read(); err == nil {
		return data, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	const edge = 480
	cfg, _, err := image.DecodeConfig(file)
	if _, seekErr := file.Seek(0, io.SeekStart); seekErr != nil {
		return nil, seekErr
	}
	longest := max(cfg.Width, cfg.Height)
	if err != nil || longest <= edge || cfg.Width < 1 || cfg.Height < 1 || int64(cfg.Width)*int64(cfg.Height) > 24000000 {
		return nil, nil
	}
	src, _, err := image.Decode(file)
	if _, seekErr := file.Seek(0, io.SeekStart); seekErr != nil {
		return nil, seekErr
	}
	if err != nil {
		return nil, nil
	}
	dst := image.NewRGBA(image.Rect(0, 0, max(1, cfg.Width*edge/longest), max(1, cfg.Height*edge/longest)))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 84}); err != nil {
		return nil, err
	}
	data = buf.Bytes()
	// The scanner may have removed the item while the image was being resized.
	_, err = s.db.ExecContext(ctx, `INSERT OR REPLACE INTO posters(item,path,modified,size,jpeg)
 SELECT id,?,?,?,? FROM items WHERE id=?`, file.Name(), modified, info.Size(), data, id)
	return data, err
}
