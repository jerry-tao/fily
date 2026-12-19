# Sync Phone Photos

Fily includes a built-in WebDAV server, so any WebDAV-compatible phone backup app can easily sync photos to your computer, or mount your buckets from other devices.

## Recommended Phone Backup Apps

- **[Pho](https://pho.tools/)**
- **[Watermelon Backup](https://watermelonbackup.com/)**

### Setup steps

1. [Change the listen address](/en/guide/getting-started#change-the-listen-address) to your computer's LAN IP (e.g. `192.168.1.20`).
2. Configure WebDAV in your phone backup app using the settings below.
3. Upload photos to your `Photos` bucket (e.g. `/webdav/Photos/Phone/`).
4. Enable `Photos` under **Settings → Photo sources** and click **Confirm and scan**.
5. If the bucket has backup destinations, Fily backs up new photos on schedule.

## WebDAV Connection Settings

- **Authentication**: **Basic authentication**
- **Username & password**: same as your Fily administrator account
- **URL format**: `http://host:port/webdav/bucket-name/subfolder/`

Examples using port `51342`:

| Location | WebDAV Address |
| --- | --- |
| All buckets | `http://127.0.0.1:51342/webdav/` |
| The `Photos` bucket | `http://127.0.0.1:51342/webdav/Photos/` |
| The `Phone` folder in `Photos` | `http://127.0.0.1:51342/webdav/Photos/Phone/` |

If your client separates server and path:

- **Server**: `http://127.0.0.1:51342` (or LAN IP such as `http://192.168.1.20:51342`)
- **Path**: `/webdav/Photos/Phone/`

::: warning Caution
Modifying or deleting files over WebDAV **directly modifies or deletes the originals on disk**. Use HTTP only on a trusted LAN.
:::
