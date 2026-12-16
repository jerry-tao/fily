<h1 align="center">
  <img src="web/src/app/icon.svg" width="64" height="64" alt=""><br>
  Fily
</h1>

<p align="center"><strong>Keep your files where they are. Make extra copies of what matters.</strong></p>

<p align="center"><a href="README.md">简体中文</a> · <strong>English</strong></p>

<p align="center">
  <a href="#quick-start">Quick start</a> ·
  <a href="#sync-photos-from-your-phone">Phone photos</a> ·
  <a href="#set-up-webdav">WebDAV</a> ·
  <a href="#encrypt-a-cloud-backup">Cloud backup</a> ·
  <a href="#restore-files">Restore</a> ·
  <a href="#license">Apache 2.0</a>
</p>

Fily is a file manager and backup tool for individuals and families. Use a Windows PC or Mac to collect photos from your phone, organize files, play media, and back up the folders you care about. There's no need to install a NAS operating system, reformat a disk, or set up RAID.

Suppose one drive holds 2 TB of movies you can download again and 20 GB of irreplaceable family photos. Fily can copy the photos to a second drive and put an encrypted copy in your cloud sync folder. You can still watch the movies in Fily without devoting another 2 TB to a backup.

**Choose the number of copies, their locations, and whether to encrypt each one, folder by folder.** In this example, D and E are on separate physical drives.

| Original folder | Second drive | Local folder synced by a cloud app |
| --- | --- | --- |
| `D:\Family Photos` | `E:\Backups\Family Photos`, readable directly | `C:\Cloud\Fily\Family Photos`, encrypted |
| `D:\Work` | `E:\Backups\Work`, readable directly | No sync |
| `D:\Movies` | No backup | No sync |

Fily works with your existing folders. Originals and unencrypted copies keep their names and folder structure. You can open them in File Explorer or Finder even after quitting Fily.

## Quick start

### Install the desktop app

Download the latest stable release below. See [GitHub Releases](https://github.com/jerry-tao/fily/releases) for other versions and `SHA256SUMS`.

| Platform | Installation |
| --- | --- |
| [Download for Windows x64 (.exe)](https://github.com/jerry-tao/fily/releases/latest/download/Fily-Windows-x64-Setup.exe) | Run the installer, then open Fily from the Start menu. |
| [Download for Apple silicon Macs (.dmg)](https://github.com/jerry-tao/fily/releases/latest/download/Fily-macOS-arm64.dmg) | Open the disk image, drag `Fily.app` to Applications, then launch it. |
| [Download for Linux x64 (.tar.gz)](https://github.com/jerry-tao/fily/releases/latest/download/Fily-Linux-x64.tar.gz) | Portable archive requiring no `apt`/`dnf`. Use the install script below to fetch it alongside upstream FFmpeg. |

You only need the installer for your platform. Windows may warn that the installer is unsigned. Apple hasn't notarized the macOS app, so macOS may also warn that it cannot verify the developer.

### Run on Linux

**Option 1: Install script (recommended — direct access to host drives, no distro package manager needed)**

```sh
curl -fsSL https://raw.githubusercontent.com/jerry-tao/fily/main/packaging/linux/install.sh | bash
```

The script detects your architecture, downloads and verifies the portable Linux archive (including `fily`, static workspace, `libvips`/`libheif`, and OpenCV face recognition), and fetches `ffmpeg` and `ffprobe` directly from upstream Jellyfin FFmpeg releases. Pass `--systemd` (for example `bash -s -- --systemd --listen 0.0.0.0:8000`) to register and start a systemd service, or `--uninstall` to remove Fily while keeping your data directory.

To start manually:

```sh
~/.local/share/fily/fily --path ~/.fily --listen 127.0.0.1:8000
```

**Option 2: Docker quick start**

```sh
docker run -d --name fily \
  -p 8000:8000 \
  -v ./fily-data:/data \
  -v /mnt/photos:/mnt/photos \
  ghcr.io/jerry-tao/fily:latest
```

You can also use [docker-compose.yml](docker-compose.yml) at the repository root (with examples for mounting host drives and `/dev/dri` hardware transcoding), or build locally with `docker compose up -d --build`. Open `http://127.0.0.1:8000/` in your browser to create the administrator account.

On first launch, Fily picks a free port on `127.0.0.1` and opens the workspace in your default browser. If the browser fails to open, enter the address shown in the dialog. The interface supports English and Simplified Chinese.

The administrator setup form shows the selected **IP address and port**. Keep the defaults for local access. Fily reuses this address on subsequent launches.

Fily keeps running when you close the browser. Use the menu bar or system tray icon to choose **Open workspace** or enable **Start at login**.

### Change the listen address

You can edit the IP and port when creating the administrator account. Later, go to **Settings → Listen address**, make your changes and click **Save and restart**.

In both cases, Fily restarts the listener automatically. The page shows the workspace address and opens it when the service is ready. If it doesn’t open, click the address or choose **Open workspace** from the tray. Changing the IP may require signing in again. The workspace and WebDAV share the new address. Update your bookmarks and clients accordingly.

- **For local access**, keep `127.0.0.1`. If the port is busy or the IP is unavailable at startup, Fily shows a temporary local address and keeps your saved settings. Sign in at the temporary address to change them.
- **To connect from a phone**, enter the computer’s LAN IP, such as `192.168.1.20`. Using `0.0.0.0` listens on all IPv4 interfaces. Other devices still connect using the computer’s actual IP. Use HTTP only on a trusted network.

### Back up photos to another drive

Fily calls a folder you choose to manage a **bucket**. In the desktop app, **Server folder** means a folder on this computer.

1. Go to **Buckets → New bucket**. Name the bucket `Photos` and select the existing `D:\Family Photos` folder under **Server folder**. The bucket name can differ from the folder name.
2. Click **Add destination**. Create and select an empty folder on a different physical drive, such as `E:\Backups\Family Photos`. Leave **Encrypt** unchecked for now.
3. Click **Save bucket** to start the first sync. When the **Dashboard** shows **Backup sync complete**, open a photo on drive E to check the copy.

Subsequent syncs run at midnight by default. If the computer is off overnight, change the time under **Settings → Task schedules → Backup sync**, or connect your external drive and click **Back up**. Keep Fily running during the sync.

To manage movies without backing them up, create another bucket for your movies and leave the destinations empty.

> [!IMPORTANT]
> **By default, a backup mirrors the latest state.** If you delete a photo from the source folder, the next sync removes it from the backup too. Before a big cleanup, [set up a key](#encrypt-a-cloud-backup) and choose **Create manual snapshot** for the bucket. Scheduled syncs leave that snapshot alone.

## Sync photos from your phone

We recommend [Pho](https://pho.tools/) or [Watermelon Backup](https://watermelonbackup.com/).

Transfer photos to the source folder of your `Photos` bucket. Under **Settings → Photo sources**, select `Photos` and click **Confirm and scan** to browse them in Fily. If the bucket has backup destinations, Fily backs up new photos on schedule.

## Set up WebDAV

In your WebDAV client, select **Basic authentication** and enter your Fily username and password.

The **address format** is `http://host:port/webdav/bucket-name/subfolder/`. On the same computer, copy the workspace URL up to and including the port number, then append `/webdav/`. The examples use port `51342`.

| Location | WebDAV address |
| --- | --- |
| All buckets | `http://127.0.0.1:51342/webdav/` |
| The `Photos` bucket | `http://127.0.0.1:51342/webdav/Photos/` |
| The `Phone` folder in `Photos` | `http://127.0.0.1:51342/webdav/Photos/Phone/` |

If your client has separate fields, enter `http://127.0.0.1:51342` as the server and `/webdav/Photos/Phone/` as the path. Here, `Photos` is the bucket name for `D:\Family Photos` on the computer. Editing or deleting a file over WebDAV changes or deletes the original.

To use WebDAV from a phone, [change the listen address](#change-the-listen-address) and connect using the computer’s LAN IP, for example `http://192.168.1.20:51342/webdav/`.

## Encrypt a cloud backup

Add a second destination to the same bucket for an off-site copy. Fily encrypts the files and directory index on your computer. Your cloud sync app handles the upload.

1. Go to **Settings → Key management** and click **Create key**. Download the key, save it somewhere safe, and confirm activation. If you already have a key, select **Export current key** to save a copy.
2. Edit the `Photos` bucket and click **Add destination**. Create an empty folder in the local directory used by your cloud sync app, such as `C:\Cloud\Fily\Family Photos`. Select it, check **Encrypt**, and save.
3. Wait for both the Fily backup and the cloud upload to finish. Check that the cloud copy includes the entire destination, especially the hidden `.sync/` directory and the encrypted files in `fily-v2-objects/`. Adjust your cloud app's rules if it skips hidden directories.

> [!WARNING]
> **Store your key separately from the backup.** Keep it out of the same cloud sync folder. Manual snapshots and scheduled encrypted backups share a global key. A new key cannot decrypt backups made with a lost key.

## Restore files

**Unencrypted copies** can be copied straight back from the backup drive.

**Encrypted backups and manual snapshots** require the complete backup folder and the key used when creating it. If the original computer fails, you can install Fily on another computer to restore the files.

1. If the backup is in the cloud, download the entire folder first. Click **Decrypt** at the top right of the workspace and choose **Server backup**.
2. Select the folder that contains `.sync`. Fily uses the current global key by default. You can also supply the key file you saved when making the backup.
3. Click **Load folder**. Search by the original filename and click **Decrypt** next to the file to download it. To recover everything, choose **Save as ZIP**.

**Test a restore after your first backup.** Download the backup into a new folder, use the key you stored separately to recover one photo, and open it.

If you only have a single encrypted `.bin` file, choose **Upload file** and provide its original key. You can recover that file without the directory index. See the [file and backup guide](web/README.md#文件和备份) (in Chinese) for details.

## Everyday use

- **Files** · Upload, download, and preview files. Review duplicates and similar images on the Dashboard.
- **Photos** · Under **Settings → Photo sources**, select buckets and click **Confirm and scan** to browse by date or city. The desktop app includes models for optional [local face recognition](web/README.md#本地人物识别).
- **Media and music** · In Settings, open **Media sources** or **Music sources**, select buckets and click **Confirm and scan**. For media, choose movies or TV shows for each bucket. Choose media sources independently of backup destinations.
- **System info** · Check available disk space, CPU, and memory in the sidebar. Hover over the desktop version next to **Fily service** to see the full commit ID.

<details>
<summary>Folder selection, migration, and application data</summary>

- Use a separate folder for each destination. Source and destination folders must never overlap or contain each other. Start an unencrypted backup in an empty folder. Choose a new folder when changing encryption mode.
- Keep `.fily-bucket-id` at the root of the source folder when moving it. Fily pauses indexing and syncing if this marker is missing or mismatched. Removing a bucket leaves the originals in place. Removing a destination leaves its existing copies intact.
- Fily skips hidden files and directories, symbolic links, and other special files in the source. Keep the `.sync/` directory in the destination. It stores the backup index and related data.
- Unencrypted sync stages and verifies new and changed files before replacing old copies. Leave enough free space for those files.
- The desktop app stores accounts, indexes, settings, and logs in the locations below. Changing the installation folder does not move this data.

| Platform | Application data |
| --- | --- |
| Windows | `%LOCALAPPDATA%\Fily\Data\` |
| macOS | `~/Library/Application Support/Fily/` |

On Windows, the default installation folder is `%LOCALAPPDATA%\Programs\Fily`. On first install you can choose another new or empty writable folder. Before upgrading, choose **Quit Fily** from the tray. The tray language can be set independently.

</details>

## Feedback and contributions

We welcome [issues](https://github.com/jerry-tao/fily/issues) and suggestions. When reporting a problem, include your operating system, Fily version, steps to reproduce, and expected behavior. Remove private paths, filenames, and keys. For development, see the [contributing guide](CONTRIBUTING.md#development-and-builds).

## License

Fily's own code is available under the [Apache License 2.0](LICENSE). Individuals and companies may use, modify, and distribute it for free, including in commercial products. When redistributing, include the license, retain applicable copyright and [NOTICE](NOTICE) statements, and identify modified files.

Third-party components and models retain their own licenses. See [YuNet (MIT)](pkg/face/models/LICENSE-yunet) and [SFace (Apache-2.0)](pkg/face/models/LICENSE-sface) for the face models. The desktop app bundles Jellyfin FFmpeg under GPL-3.0-or-later and libvips under the LGPL. Review the [third-party distribution notes](packaging/desktop/README.md) before repackaging or distributing the desktop app.
