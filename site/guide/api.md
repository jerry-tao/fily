# HTTP / File API

Fily exposes a REST HTTP / File API with Bearer token authentication and built-in OpenAPI documentation, so scripts, automations, and custom apps can read, upload, search, and manage files directly.

## Authentication & Permissions (API Tokens)

- Create an API token in Fily and pass it in the `Authorization` header:
  ```http
  Authorization: Bearer <TOKEN>
  ```
- Tokens support **read / write** permissions, optional expiration (up to `3650` days), and instant revocation.
- For safety, bucket responses authenticated via API token omit host filesystem paths and backup target locations.

## Built-in API Documentation

Once Fily is running, open the auto-generated docs directly:

| Path | Format |
| --- | --- |
| `/api/docs` | HTML documentation |
| `/api/docs.md` | Markdown documentation |
| `/api/openapi.json` | OpenAPI JSON specification |

## Common Endpoints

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
