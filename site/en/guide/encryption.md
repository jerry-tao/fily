# Encryption & Restore

Add a second destination to any bucket and check **Encrypt** for an off-site copy. Fily encrypts files and the directory index locally while your cloud sync app uploads them.

## Key Management

Manual snapshots and scheduled encrypted backups share a single global key (`Sync.key` in the settings database).

Open **Settings → Key management**:

- **Create or import**: generate a new key or import an existing one. Download and save it safely before confirming activation.
- **Export**: use **Export current key** to keep an offline copy.
- **Clear key**:
  1. Remove encrypted bindings from every bucket listed on the Key management page (existing backups stay on disk) and wait for running encrypted jobs to finish.
  2. Verify the key fingerprint and type `DELETE` (or `确认删除` in Chinese) to confirm.
  3. Clearing persists across restarts. To resume an existing encrypted target, import the original key; for a different key, use a new empty folder.

::: danger Keep your key separate from backups
Never store your key inside the same cloud sync folder. A newly generated key cannot decrypt backups made with a lost key.
:::

## Add an Encrypted Cloud Backup

1. Configure your global key in **Settings → Key management** (you can also jump there right from the bucket form).
2. Edit the `Photos` bucket and click **Add destination**.
3. Create an empty folder inside your cloud app's local sync folder (e.g. `C:\Cloud\Fily\Family Photos`), select it, check **Encrypt**, and save.
4. Wait for both Fily and your cloud app to finish uploading.
5. Verify that the cloud copy includes the entire backup folder — especially hidden **`.sync/`** and **`fily-v2-objects/`**.

## Restore Files (Web UI)

Unencrypted copies can be copied straight back. **Encrypted backups and manual snapshots** only require the complete backup folder and its original key — even on a brand-new computer.

Click **Decrypt** next to your username in the top-right corner:

### Option 1: Server backup (recommended)

1. Download the entire backup folder from your cloud storage to a local drive.
2. Select the Fily v2 backup root containing `.sync` and click **Load folder**.
3. Browse the original folder tree or search by original filename/path (50 items per page):
   - Click **Decrypt** next to a file to download it.
   - Or click **Save as ZIP** to recover the entire backup.
   - You can also select a single `.bin` file inside `fily-v2-objects/`.

> Loaded directory indexes stay in memory for up to **10 minutes** (released when navigating back). Reload after the backup updates.

### Option 2: Upload file (no index needed)

To restore a single encrypted `.bin` file without an index:

1. Switch to **Upload file**, pick or drag in the `.bin` file, and click **Start decrypt**.
2. Once verified, click **Download** to save it under its original filename.

### Using a different key

Decryption uses the current global key by default. To restore a backup made with another key, paste a Base64 key, pick a key text file, or select a JSON config containing `encrypt.key`. Temporary keys are cleared when returning to selection and never overwrite your global key.

### Temporary files & download links

Decrypted outputs are staged in the server's temp directory (leave enough free space). Download links are single-use for the current account and expire after **10 minutes**, after which temporary files are cleaned up.

::: tip Test a restore after your first backup
Download your backup into a new folder, restore one photo using your separately stored key, and confirm it opens properly.
:::

## CLI Restore

You can also restore a full encrypted snapshot from the command line:

```sh
go run ./cmd sync restore -c recovery.txt /path/to/snapshot /path/to/restored
```
