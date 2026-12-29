# Audit Log

Fily's file audit log records file modifications, deletions, and scan changes across the Web UI, WebDAV, S3, and HTTP API. It is **disabled by default**.

## Enable & Log Rotation

- Toggle **Enable file audit log** under **Settings → Task schedules → Bucket file indexing** and save.
- Logs are written in **JSON Lines** format to `logs/audit.log` inside your Fily data directory.
- Rotates automatically at **10 MB**, keeping the active log plus 9 archives (**10 files total**).
- Disabling stops new writes without deleting existing logs.

## Inspect & Export

Administrators can browse logs under **Settings → File audit log**:

- Shows the newest entries first (up to **256 KiB** per page) with **Older entries** paging and **Refresh**.
- Click **Download original file** to export the raw JSONL log in chronological order for local grep/jq analysis.

## Key Fields

| Field | Description |
| --- | --- |
| `time`, `source`, `bucket`, `path`, `result` | Timestamp, protocol/source, target path, and outcome |
| `accountId` | Account that performed the operation |
| `before` / `after` | File size, mtime, and checksums before and after change |
| `scanId` | Correlates entries belonging to the same index scan |
| `scan_entry` (`removed`) | Missing on disk during a scan (distinguished from explicit `delete`) |
