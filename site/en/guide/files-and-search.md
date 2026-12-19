# Files, Search & Deduplication

## Buckets & `.fily-bucket-id`

Each folder you choose to manage in Fily is called a **bucket**.

- **Picking or creating folders**: click **Server folder** when creating/editing a bucket. You can click **New folder** right inside the picker.
- **Directory identity marker (`.fily-bucket-id`)**: Fily writes `.fily-bucket-id` at the root of each new bucket (hidden on Windows) to identify the original drive.
  - If the marker is missing, unreadable, or mismatched (e.g. external drive disconnected), Fily **pauses indexing and syncing** for that bucket and retries when the drive returns.
  - When moving a bucket folder, move `.fily-bucket-id` along with it.
  - Legacy buckets created before this feature can be bound once via **Verify folder** in the bucket list.
  - Subdirectories mounted from a different volume should be managed as separate buckets.
- **Removing a bucket** clears its index only; **files on disk remain untouched**.
- **Skipped entries**: hidden files/directories, symbolic links, and other special files in the source folder are skipped.

## File Browser, Uploads & Deletions

- **Uploads**: drag and drop files or select multiple files in any folder.
  - Existing files are kept by default. Rename or split batches if duplicate filenames appear in the same batch; listed conflicts can be confirmed for overwrite.
  - Direct upload API calls return HTTP `409` on conflict; retry with `overwrite=1` to replace.
- **Downloads & deletions**: click the download icon to get the original file. Deleting a file or folder (from the row or preview modal) **permanently removes it from disk and the index**.

## Previews

- **Images & videos**: click items with the eye icon to preview or play. HEIC and TIFF images convert to JPEG automatically on preview.
- **Plain text**: other files are previewed as text if valid UTF-8 or BOM UTF-16 (including extensionless files, TXT, Markdown, configs, and JSON).
  - Previews display up to the first **256 KiB** (UTF-8); download the file for the full contents.

## Global & Folder Search

- **Global search**: click **Search files** at the top or press `Ctrl+K` (`⌘K` on macOS) to search across all buckets.
- **Current folder search**: click **Search this folder** inside the file browser to scope results to the current folder and its subfolders.
- **Features**:
  - Matches indexed **filenames, folder names, and bucket paths** (does not read file contents).
  - Multiple keywords separated by spaces.
  - Filters for **bucket, type, file size, and modified time**.
  - Clicking the path under a result opens its containing folder.
  - Offline buckets continue showing their indexed entries.

## Duplicate File Detection

Duplicate detection is **enabled by default** and runs daily at `02:00` server time across all bucket indexes.

- Configure, disable, change schedule, or run immediately under **Settings → Task schedules**.
- Candidates are grouped by file size first, with sampling for large files before full comparison.
- Open **View duplicate details** in the Dashboard notification to inspect each group.
- **Delete newer copies** removes verified duplicate copies from disk while keeping the earliest indexed file in each group.

## Similar Image Detection

Enable **Also detect similar images** in the same schedule settings to compare visual image content:

- Detects near-duplicates after **resizing, recompression, or format conversion**.
- Multi-frame images are compared by their first frame.
- Open **View similar images** from the notification to inspect groups and jump straight to their folders.
