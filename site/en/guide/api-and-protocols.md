# API, WebDAV & S3

In addition to the web workspace, Fily exposes three open protocols so scripts, third-party clients, backup tools, and custom apps can work directly with your buckets:

- **HTTP / File API**: Bearer token auth with built-in auto-generated OpenAPI docs
- **WebDAV**: mounted at `/webdav/` with HTTP Basic authentication
- **S3-compatible API**: dedicated listener with dynamic AWS SigV4 auth and CORS

## HTTP / File API

### Authentication & Permissions (API Tokens)

- Pass your API token in the `Authorization` header:
  ```http
  Authorization: Bearer <TOKEN>
  ```
- Tokens support **read / write** permissions, optional expiration (up to `3650` days), and instant revocation.
- For safety, bucket responses authenticated via API token omit host filesystem paths and backup target locations.

### Built-in API Documentation

Once Fily is running, open the auto-generated docs directly:

| Path | Format |
| --- | --- |
| `/api/docs` | HTML documentation |
| `/api/docs.md` | Markdown documentation |
| `/api/openapi.json` | OpenAPI JSON specification |

### Common Endpoints

| Category | Method & Path | Description |
| --- | --- | --- |
| Buckets | `GET /api/buckets` | List all buckets |
| Buckets | `GET /api/buckets/{id}` | Get bucket metadata |
| Files | `GET /api/buckets/{id}/file` | Stat a file or list directory entries |
| Files | `GET /api/files/{id}` | Get file details |
| Transfers | `GET /file/{bucket}/{path}` | Download or read a file |
| Transfers | `POST /file/` | Upload a file (HTTP `409` on conflict; pass `overwrite=1` to replace) |
| Management | `DELETE /file/{bucket}/{path}` | Delete a file or folder |
| Search & Events | `GET /api/search`, `GET /api/search/files` | Search indexed entries |
| Search & Events | `GET /api/events` | Subscribe to file change events |

Example:

```sh
curl -H "Authorization: Bearer <TOKEN>" "http://127.0.0.1:8000/api/buckets"
```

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
- For mobile photo backups, see [Sync Phone Photos](/en/guide/phone-webdav).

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
