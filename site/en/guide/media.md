# Media Library

Media sources are independent of backup destinations. You can stream a 2 TB movie library without devoting extra backup space to it.

## Add Media Sources

1. Go to **Settings → Media sources**.
2. Select one or more buckets and pick **Movies** or **TV shows** for each.
3. Click **Confirm and scan**.

Fily scans bucket indexes along with sidecar metadata and artwork in the background. Removing a source clears only its media index while keeping original files intact.

## Supported Formats

| Category | Supported Extensions (case-insensitive) |
| --- | --- |
| **Video files** | `.mkv`, `.mp4`, `.mov`, `.webm`, `.m4v`, `.avi`, `.ts`, `.m2ts`, `.wmv`, `.mpg`, `.mpeg`, `.rmvb` |
| **NFO metadata** | `.nfo` (Kodi / Emby-compatible XML, up to 8 MB) |
| **Posters & backdrops** | `.jpg`, `.jpeg`, `.png`, `.webp`, `.tbn` |
| **External subtitles** | `.srt`, `.vtt`, `.ass`, `.ssa` |

### Automatically Ignored Directories & Files

- **Ignored directories**: `extras`, `trailers`, `featurettes`, `behind the scenes`, `deleted scenes`, `extrafanart`, `samples`, dotfiles/dotdirs, and `*.trickplay`.
- **Ignored video suffixes**: filenames ending with `-trailer`, `-sample`, `-featurette`, `-behindthescenes`, or `-deleted`.

## How Media Is Recognized

### Movies

- **Single movie per folder**: matches `<filename>.nfo` first, then generic `movie.nfo`; artwork matches `poster`, `folder`, `cover`, `fanart`, and `backdrop`.
- **Multiple movies in one folder**: only matches each video's own `<filename>.nfo`. Generic `movie.nfo` or generic artwork is flagged as ambiguous.
- **Metadata & year**: reads title, original title, year, plot, rating, directors, actors, and external IDs (IMDb / TMDB / TVDB) from NFO. If year is missing, it falls back to parsing `(YYYY)` from the filename.
- **Blu-ray discs (BDMV)**: inside `BDMV/STREAM/`, Fily picks the largest `.m2ts` clip as the main feature and falls back to `<disc>.nfo`, `movie.nfo`, or `BDMV/index.nfo`.

### TV Shows

- **Show folder detection**: walks upward for `tvshow.nfo`; otherwise recognizes `season.nfo` or folders named `Season XX` / `Specials` and treats the parent as the show root.
- **Season & episode parsing**:
  - Reads `<filename>.nfo` (including multiple `<episodedetails>` records in one file).
  - Also parses `SxxExx` patterns from filenames (including multi-episode ranges like `S01E01-E02`).
  - When NFO and filename numbers conflict, **NFO wins** and an issue warning is recorded.

## Search & Playback

- Search by title or original title in **Media**, then open a movie or pick a season and episode.
- Playback uses the bundled **ArtPlayer** (works completely offline):
  - Play/pause, seek, volume, speed control, and fullscreen.
  - Keyboard shortcuts when focused: **Space** to play/pause, **Left/Right** arrows to seek ±5 seconds.
  - Download the original file directly if your browser cannot decode it.

## Hardware Transcoding (Docker / Linux)

Uncomment `/dev/dri:/dev/dri` in `docker-compose.yml` to enable Intel/AMD VAAPI/QSV hardware transcoding:

```yaml
devices:
  - /dev/dri:/dev/dri
```

## Automatic Recheck

The media library rechecks on **startup** and **daily at `00:00`**, updating when bucket index changes occur.
