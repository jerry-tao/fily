# Tasks, Notifications & Audit Log

## Dashboard

- Displays bucket count, index size, photo & video counts, and backup destination count.
- Sidebar shows live disk free space, CPU, and memory usage.
- **Background tasks** refresh every **10 seconds**, showing running/queued index and sync jobs, next scheduled run, and face recognition progress.

## Execution History

Under **Background tasks → History**:

- Retains the last **200** finished jobs.
- Filter by task type and inspect start time, duration, and result.

## Task Notifications

- The Dashboard shows the latest **20** notifications by default.
- Click **View all** to browse up to **200** recent notifications, search by title/summary, and open detailed reports (such as duplicate files or similar images).

## File Audit Log

The file audit log is **disabled by default**.

### Enable & rotation

- Toggle **Enable file audit log** under **Settings → Task schedules → Bucket file indexing** and save.
- Written as **JSON Lines** to `logs/audit.log` inside the data directory.
- Rotates at **10 MB**, keeping the active log plus 9 archives (**10 files total**).
- Disabling stops new writes while preserving existing logs.

### View & download

Admins can inspect logs under **Settings → File audit log**:

- Preview shows the newest entries first (up to **256 KiB** per page).
- Click **Older entries** to page backward or **Refresh** for new records.
- Click **Download original file** to download in original chronological order.

### Key fields

| Field | Description |
| --- | --- |
| time, source, bucket, path, result | Context of each operation |
| `accountId` | Identifies the user account |
| `before` / `after` | File size, mtime, and checksums before and after modification |
| `scanId` | Correlates start, change entries, and summary for a scan |
| `scan_entry` (`removed`) | Removed from index during scan (vs. explicit `delete`) |
