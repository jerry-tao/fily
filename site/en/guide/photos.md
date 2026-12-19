# Photo Library

Photo sources are independent of backup destinations. Choose any existing buckets to include in your photo library and browse by date, city, or people.

## Configure Photo Sources

In **Settings → Photo sources**, you can select multiple buckets at once:

1. Check the buckets to include in your photo library.
2. Review additions and removals.
3. Click **Confirm and scan** to save and scan in the background (or **Confirm removal** when only unchecking; **Cancel** discards changes).

> Removing a photo source hides its content while keeping originals on disk.

## Supported Formats

| Category | Supported Extensions (case-insensitive) |
| --- | --- |
| **Standard images** | `.jpg`, `.jpeg`, `.png`, `.heic`, `.webp`, `.gif`, `.tiff` |
| **Camera RAW / DNG** | `.dng`, `.arw`, `.cr2`, `.cr3`, `.nef`, `.nrw`, `.raf`, `.rw2`, `.orf`, `.pef`, `.srw` |
| **Videos & companions** | `.mp4`, `.mov`, `.lrv` |

Generated cache suffixes (`.live.jpg`, `.thumbnail.jpg`, `.quarter.jpg`) are ignored automatically.

## How Photos & Metadata Are Recognized

- **EXIF extraction**:
  - `JPEG`, `PNG`, and `WebP` are read from headers/containers via streaming reads so large files are never loaded into memory in full.
  - `TIFF` and camera `RAW`/`DNG` use dedicated metadata parsing.
  - Other formats fall back to `libvips` or bounded window scanning.
  - `GIF` does not extract EXIF.
  - Extracted fields include capture time, camera/lens make and model, dimensions, orientation, exposure time, exposure program, aperture, ISO, focal length (including 35mm equivalent), and GPS coordinates.
- **City lookup**: GPS coordinates are resolved offline using `rgeo` so you can browse by **date** or **city**.
- **RAW / DNG previews**: Fily prefers embedded preview images and falls back to `dcraw_emu` only when no usable embedded preview exists.
- **Live Photos**: pairs matching `.heic` + `.mov` (or `.MOV`) files in the same folder and caches `.live.mp4` clips on demand.
- **LRV companion videos**: pairs same-name `.lrv`/`.LRV` proxy files (including GoPro `GLxxxx.lrv` ↔ `GXxxxx.mp4` / `GHxxxx.mp4`) with their main video.
- **Automatic recheck**: rechecks on startup and daily at `00:00`, as well as after bucket index changes when files actually changed.

## Related Guides

- Want to auto-upload phone photos to your computer? See [Sync Phone Photos](/en/guide/phone-webdav).
- Want to group photos by people locally? See [Face Recognition](/en/guide/face-recognition).
