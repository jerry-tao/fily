# Backup & Sync

Each bucket can have **multiple backup destinations**, and each destination can independently be **plain (unencrypted)** or **encrypted**.

## Destination Requirements

- Each destination must be a **separate folder** that does not overlap or contain the source or another destination.
- A first-time **plain backup** must use an empty folder.
- Keep the `.sync/` directory inside every backup destination — it stores the backup index.
- When changing encryption mode for a destination, pick a **new empty folder**.
- Removing a destination stops future syncs while keeping existing copies on disk.

## How Plain Backups Work

Plain backups preserve original filenames and folder structures so you can browse them directly in Explorer or Finder:

1. **Stage & verify**: new and modified files are staged and verified before replacing old copies. Reserve enough free space for each batch.
2. **Extra files preserved**: files not listed in the backup manifest are kept.
3. **Special files**: symbolic links and special files are skipped with warnings.
4. **Verification mode**:
   - First sync on a legacy backup reads existing copies to verify them (may take longer).
   - Subsequent syncs check size and modified time, re-verifying or rebuilding on mismatch.
   - To verify full contents on every run, set `"verify": true` on the target in the CLI config.

## Schedules & Real-Time File Watching

Under **Settings → Task schedules**, configure **File indexing** and **Backup sync** independently:

- Both default to `00:00` daily. Only buckets with backup destinations are synced.
- If your computer is off overnight, adjust the schedule or click **Back up** after connecting your external drive. Keep Fily running during syncs.
- **File watching**: Windows and macOS watch bucket directories in real time and coalesce updates; scheduled full scans catch anything missed while offline or on network shares.
  - While watching is healthy, Fily avoids polling bucket markers every 30 seconds; on disconnect, retries back off and rescan on reconnect.
  - Active writes defer indexing; automatic sync retries in **30 seconds** if a source file is still being written.
  - On macOS, long-paused external writes may appear complete; for strict publish timing, finish writing on the same volume outside the bucket and move the file in.

## Full Hash Option

In **Settings → Task schedules → Bucket file indexing**, **Compute full hash for all files** is **off by default**:

- When off: indexing records metadata only; deduplication filters by size first, and **backups still compute full source hashes on demand (including encrypted backups)**.
- When on: the next index fills missing hashes while reusing results for unchanged files.

## Mirror Sync & Manual Snapshots

::: warning Default sync mirrors the latest state
If you delete a photo from the source folder, the next scheduled sync also removes it from the backup destination.
:::

Before a big cleanup, configure a global key in [Key management](/en/guide/encryption#key-management) and choose **Create manual snapshot** on the bucket to keep an independent encrypted snapshot untouched by scheduled syncs.

Manual snapshots and scheduled encrypted backups share the global `Sync.key` stored in the server settings database.
