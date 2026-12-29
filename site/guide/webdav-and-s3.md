# WebDAV & S3

Fily includes built-in **WebDAV** and **S3-compatible** servers so third-party clients, sync tools like `rclone`, and backup apps can mount or sync your buckets directly.

## WebDAV

- **Endpoint**: `http://host:port/webdav/` (shares the workspace listen address)
- **Authentication**: **Basic authentication** using your Fily account username and password.
- **Path format**:
  - All buckets: `/webdav/`
  - Single bucket: `/webdav/Photos/`
  - Subfolder: `/webdav/Photos/Phone/`
- **Behavior**:
  - Supports `MKCOL`, staged streaming `PUT`, and safe `COPY` / `MOVE` with locking inside the same server.
  - Edits and deletions modify original files on disk directly.

::: warning Caution
Modifying or deleting files over WebDAV **directly modifies or deletes the originals on disk**. Use HTTP only on a trusted LAN.
:::

## S3-Compatible API

Fily includes a built-in S3-compatible server powered by `gofakes3`, ready for `rclone`, backup tools, S3 SDKs, and browser apps.

### Configuration

Enable **S3** in Settings and configure:

| Setting | Description |
| --- | --- |
| `enabled` | Enable or disable the S3 server |
| `listen_addr` | Dedicated listen address and port (e.g. `127.0.0.1:9000` or `0.0.0.0:9000`) |
| `cors_origins` | Allowed CORS origins (default `*`, or comma-separated origins) |

### Credentials & Authentication

- Uses dynamic **AWS Signature V4 (SigV4)** authentication.
- Create, list, and revoke dedicated **S3 credentials (Access Key / Secret Key)** with read/write permissions per account.

### Supported Features & Notes

- Supports object read/write/list and **Multipart Upload**.
- Integrity checks are enabled; expired incomplete multipart uploads older than **24 hours** are cleaned up **daily at `00:00`**.
- Object versioning is disabled.
- Browser-friendly CORS is enabled for `GET`, `HEAD`, `PUT`, `POST`, `DELETE`, and `OPTIONS`.
- Operations are recorded in the file audit log when enabled.
