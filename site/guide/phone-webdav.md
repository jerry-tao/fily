# Sync Phone Photos

Use the **Fily mobile app** (iOS & Android) to back up your phone's photo library directly to your home computer — with incremental deduplication, resumable uploads, and zero cloud relay.

<div class="fily-doc-phone">
  <img src="/mobile/photos-en.webp" alt="Fily mobile app photo library synced with your home server" />
</div>

## Set Up with the Fily Mobile App

1. [Change the listen address](/guide/getting-started#change-the-listen-address) to your computer's LAN IP (e.g. `192.168.1.20`) so your phone can reach Fily on the same network.
2. Install the Fily app on iOS or Android (see the [Download page](/download)) and sign in to your Fily server.
3. On the **Home** tab, open **Photo Backup**, pick your destination bucket (such as `Photos`), and select the albums you want to sync.
4. Enable `Photos` under **Settings → Photo sources** so newly synced photos are automatically organized by date, city, and people.
5. If that bucket has backup destinations configured, Fily will also back up your new phone photos to your secondary drive or encrypted cloud storage on schedule.

::: tip Free vs. Fily Premium
Manual photo uploads and full photo library browsing are free in the Fily mobile app. Automatic background camera-roll backup is part of [Fily Premium](/pricing) (one-time Lifetime unlock with a free trial).
:::

## Or Use Other Software with WebDAV / S3

Or you could use other third-party backup apps and sync tools over Fily's built-in WebDAV or S3-compatible protocols — see [WebDAV & S3](/guide/webdav-and-s3) for connection settings and examples.
