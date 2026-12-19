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

See [Installation & Deployment](/en/guide/installation#default-data-directories) for default paths.

## Lost Encryption Key

::: danger Cannot be recovered
A newly generated key cannot decrypt backups made with a lost key. Always store your exported key separately from your backup destinations.
:::

## Feedback & Issues

Report bugs or suggestions on [GitHub Issues](https://github.com/jerry-tao/fily/issues). Include your OS/deployment method, Fily version, steps to reproduce, and expected behavior — and remove private paths, filenames, and keys.

## License

- Fily's own code is licensed under [Apache License 2.0](https://github.com/jerry-tao/fily/blob/main/LICENSE). Free for personal, commercial, and redistribution use with proper attribution and [NOTICE](https://github.com/jerry-tao/fily/blob/main/NOTICE).
- Third-party components retain their own licenses:
  - Face models: [YuNet (MIT)](https://github.com/jerry-tao/fily/blob/main/pkg/face/models/LICENSE-yunet), [SFace (Apache-2.0)](https://github.com/jerry-tao/fily/blob/main/pkg/face/models/LICENSE-sface)
  - Media tools: Jellyfin FFmpeg (GPL-3.0-or-later), libvips (LGPL), libheif/libde265, LibRaw (`dcraw_emu`)
  - See [third-party distribution notes](https://github.com/jerry-tao/fily/blob/main/packaging/desktop/README.md) before repackaging.
