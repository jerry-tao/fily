# Quick Start

Fily is a file manager and backup tool for individuals and families. Use a Windows PC, Mac, or Linux host to collect photos from your phone, organize files, play media, and back up the folders you care about — with no NAS OS, disk reformatting, or RAID required.

## Core idea: keep your files where they are

Suppose one drive holds 2 TB of movies you can download again and 20 GB of irreplaceable family photos. With Fily, **you choose the number of copies, their locations, and whether to encrypt each one, folder by folder.**

In this example, drives D and E are on separate physical drives:

| Original folder | Second drive | Local folder synced by a cloud app |
| --- | --- | --- |
| `D:\Family Photos` | `E:\Backups\Family Photos`, readable directly | `C:\Cloud\Fily\Family Photos`, encrypted |
| `D:\Work` | `E:\Backups\Work`, readable directly | No sync |
| `D:\Movies` | No backup | No sync |

Fily works directly with your existing folders. Originals and unencrypted copies keep their names and folder structure, so you can open them in File Explorer or Finder even after quitting Fily.

## First launch & administrator setup

1. Go to the [download page](/download) and install Fily for your platform (see [Installation & Deployment](/guide/installation) for Linux and Docker options).
2. On desktop first launch, Fily picks a free port on `127.0.0.1` and opens the workspace in your default browser. If it fails to open automatically, open the address shown in the dialog.
3. **Create an administrator account**: stored in `fily.db` inside the data directory. The same credentials are used for **WebDAV clients**.
4. **Listen IP & port**: keep the defaults for local-only access. Fily reuses this address on subsequent launches.
5. **Tray & auto-start**: Fily keeps running in the background when you close the browser. Use the menu bar or system tray icon to choose **Open workspace** or enable **Start at login**. Tray language can be switched independently.

## Interface language

You can switch between **Simplified Chinese** and **English** on the sign-in screen, initial setup screen, and top-right menu of the workspace:

- First visit follows your browser language preference (defaulting to Simplified Chinese).
- Switching takes effect without reloading.
- Web uses local storage; desktop uses a local cookie so your preference persists even if the port changes.

## Change the listen address

Edit the IP and port during administrator setup or later under **Settings → Listen address**, then click **Save and restart**.

- **For local access**: keep `127.0.0.1`. If the port is busy or the IP is unavailable at startup, Fily shows a temporary local address and preserves your saved settings.
- **To connect from a phone or LAN**: enter the computer's LAN IP (for example `192.168.1.20`). Using `0.0.0.0` listens on all IPv4 interfaces; other devices still connect via the actual LAN IP.
- **Security note**: use HTTP only on a trusted local network.

::: tip Remember to update clients
The workspace and WebDAV share the new address, and changing the IP may require signing in again. Update your bookmarks and WebDAV clients accordingly.
:::

## Create your first backup in 5 minutes

Fily calls a folder you manage a **bucket**.

1. Go to **Buckets → New bucket**. Name it `Photos` and select `D:\Family Photos` under **Server folder**.
2. Click **Add destination**. Create and select an empty folder on a second physical drive (e.g. `E:\Backups\Family Photos`) and leave **Encrypt** unchecked for now.
3. Click **Save bucket** to start the first sync. When the **Dashboard** shows **Backup sync complete**, open a photo on drive E to confirm the copy works.

To manage movies without backing them up, create another bucket and leave destinations empty.

## Next steps

- [Installation & Deployment](/guide/installation) — Linux script flags, `systemd`, Docker / Compose, hardware transcoding
- [Files, Search & Deduplication](/guide/files-and-search) — uploads, previews, `Ctrl+K` / `⌘K` search, duplicates & similar images
- [Backup & Sync](/guide/backup-and-sync) — schedules, file watching, full hashing, manual snapshots
- [Encryption & Restore](/guide/encryption) — encrypted cloud backups and recovery drills
- [Photo Library](/guide/photos) — supported formats, EXIF/city lookup, and Live Photos
- [Face Recognition](/guide/face-recognition) — offline models, pipeline, clustering, and merging logic
- [Media Library](/guide/media) — movies, TV shows, BDMV, NFO, subtitles, and ArtPlayer playback
- [Music Library](/guide/music) — audio formats, CUE sheets, LRC lyrics, and tag write-back
- [Metadata & Subtitle Providers](/guide/providers) — TMDB, TVMaze, iTunes, MusicBrainz, LRCLIB, Wikimedia, OpenSubtitles, and ASSRT
- [Sync Phone Photos](/guide/phone-webdav) — easily sync phone photos over WebDAV
- [WebDAV & S3](/guide/webdav-and-s3) — mount buckets over WebDAV or connect via the S3-compatible server
- [HTTP / File API](/guide/api) — API tokens, built-in OpenAPI docs, and REST file endpoints
