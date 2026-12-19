# Music Library

Music sources are independent of backup destinations. Scanning and browsing are always read-only; files are modified only when you explicitly commit metadata edits.

## Add Music Sources

1. Go to **Settings → Music sources**.
2. Select one or more buckets containing music.
3. Click **Confirm and scan**.
4. Browse and play in **Music**. Removing a source hides it while preserving original files.

## Supported Formats

| Category | Supported Extensions / Names (case-insensitive) |
| --- | --- |
| **Audio files** | `.mp3`, `.flac`, `.ape`, `.m4a`, `.aac`, `.wav`, `.aif`, `.aiff`, `.ogg`, `.oga`, `.opus`, `.wma`, `.wv`, `.mka`, `.alac` |
| **Cue sheets** | `.cue` (single-file and multi-file CUE sheets) |
| **Lyrics** | `.lrc` (same-name or matching track title) |
| **Folder covers** | `cover.jpg`, `cover.png`, `folder.jpg`, `folder.png` |

## How Music Is Recognized

- **Embedded tags**: reads title, track artist, album, album artist, release date, genre, disc/track numbers, duration, and embedded cover art. When title is missing, the filename is displayed.
- **Album grouping**: derived from disk tags such as album name and album artist.
- **CUE sheet parsing**:
  - Builds track timelines from `TRACK` / `INDEX 01` entries.
  - If the last track's start time is at or beyond the audio file's duration, the CUE sheet is skipped with a warning.
  - For multi-file CUE sheets where a file holds a single track starting at zero, CUE fields act as fallbacks for missing audio tags.
- **Lyrics matching**: prefers a same-name `.lrc` in the same folder; for CUE tracks, also checks `<track title>.lrc`.
- **Cover art**: uses embedded cover art or folder images (`cover.jpg`, `cover.png`, `folder.jpg`, `folder.png`).
- **Automatic recheck**: rechecks on **startup** and **daily at `00:00`**, updating on bucket index changes.

## Writing Metadata Back to Files

From **Music → Tracks → Edit track info** or **Music → Albums → Organize album**, you can write these 4 fields directly back to disk so other players see the updated tags:

- Title (`title`)
- Track artist (`artist`)
- Album (`album`)
- Album artist (`albumArtist`)

### Formats Supporting Safe Write-Back

| Format | Write-Back Mechanism |
| --- | --- |
| `.mp3` | `ID3v2.3` / `ID3v2.4` tag blocks |
| `.flac` | Native FLAC metadata blocks |
| `.ape`, `.wv` | `APEv2` tag blocks |
| `.m4a` | Non-fragmented MP4 with a single media chunk and iTunes-style metadata |
| `.cue` | Updates only target `TITLE` / `PERFORMER` lines while preserving encoding, BOM, line endings, indentation, and comments |

### Safety Guarantees

- **Diff-only updates**: untouched fields, embedded covers, lyrics, and custom tags remain intact.
- **Conflict detection**: if another app changed the same field while you were editing, Fily shows the initial, current disk, and proposed values side by side.
- **Staging & read-back verification**: builds the updated file in a private temp directory, verifies audio digest and untouched fields, and replaces atomically on the same volume (rejecting symlinks, hardlinks, and unsafe layouts).
- **Preferences stay in Fily**: favorites, playlists, play history, and ratings live in SQLite and are never written into audio files.
