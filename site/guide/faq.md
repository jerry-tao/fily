# FAQ & License

## Folders & Migration

- **Moving drives or computers**: move `.fily-bucket-id` at the root of the source folder along with your files so Fily recognizes it and resumes indexing and syncing.
- **Is removing a bucket safe?** Yes. It only clears Fily's index; files on disk remain untouched. Removing a backup destination also keeps existing copies.
- **What is skipped?** Hidden files/directories, symlinks, and special files in the source. Keep `.sync/` in backup destinations.
- **Where is the version shown?** Next to **Fily service** in the sidebar (hover for the full commit ID).

## Backing Up Fily's Own Data

To back up accounts, indexes, settings, face recognition results, and task history, back up both:

- `fily.db`
- `settings.db`

See [Installation & Deployment](/guide/installation#default-data-directories) for default paths.

## Lost Encryption Key

::: danger Cannot be recovered
A newly generated key cannot decrypt backups made with a lost key. Always store your exported key separately from your backup destinations.
:::

## Mobile Playback & HDR / Dolby Vision Compatibility

- **Does the Fily mobile app support HDR / Dolby Vision playback?**
  Fily Premium invokes your device's native OS playback engine and hardware decoding capabilities directly and does not bundle any third-party Dolby decoder. Actual support depends on your device hardware and operating system:
  - **iOS / iPadOS**: Plays via Apple's native `AVPlayer`. On HDR / EDR-capable devices, it natively outputs HDR10, HLG, and OS-supported single-layer Dolby Vision (Profile 5 / Profile 8), along with multi-channel Spatial Audio, Picture-in-Picture (PiP), and AirPlay. For dual-layer Blu-ray Profile 7 sources not supported by iOS, playback automatically falls back losslessly to the embedded HDR10 base layer.
  - **Android**: Depends on device hardware, ROM, and chipset decoder support; unsupported formats automatically fall back to the built-in player (`libmpv`).
  - **Web**: Native HDR and lossless Remux playback are available in the mobile apps; the web client uses standard browser-compatible playback.

> **Trademark Notice**: Dolby, Dolby Vision, and Dolby Atmos are registered trademarks of Dolby Laboratories. Fily is an independent software product and is not affiliated with, endorsed, or certified by Dolby Laboratories.

## Feedback & Issues

Report bugs or suggestions on [GitHub Issues](https://github.com/jerry-tao/fily/issues). Include your OS/deployment method, Fily version, steps to reproduce, and expected behavior — and remove private paths, filenames, and keys.

## License

- Fily's own code is licensed under [Apache License 2.0](https://github.com/jerry-tao/fily/blob/main/LICENSE). Free for personal, commercial, and redistribution use with proper attribution and [NOTICE](https://github.com/jerry-tao/fily/blob/main/NOTICE).
- Third-party components retain their own licenses:
  - Face models: [YuNet (MIT)](https://github.com/jerry-tao/fily/blob/main/pkg/face/models/LICENSE-yunet), [SFace (Apache-2.0)](https://github.com/jerry-tao/fily/blob/main/pkg/face/models/LICENSE-sface)
  - Media tools: Jellyfin FFmpeg (GPL-3.0-or-later), libvips (LGPL), libheif/libde265, LibRaw (`dcraw_emu`)
  - See [third-party distribution notes](https://github.com/jerry-tao/fily/blob/main/packaging/desktop/README.md) before repackaging.
