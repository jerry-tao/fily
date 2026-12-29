---
layout: home
markdownStyles: false
pageClass: fily-landing-page

landing:
  headline:
    - Your digital life,
    - on your computer.
  intro: Organize files, sync and encrypt backups, back up phone photos, and enjoy your movies, TV shows, and music with automatic posters, subtitles, and synced lyrics. Install Fily and pick a folder you already have.
  download: Download Fily
  quickStart: Installation guide
  platforms: Windows · macOS · Linux · iOS · Android
  previewLabel: Explore the Fily workspace
  guideLabel: Guide
  zoomLabel: Zoom
  features:
    - id: files
      label: Files
      description: Search, preview, and organize your existing folders in your browser.
      guide: files-and-search
      screenshot: /files-workspace-en.webp
      alt: Fily’s English file browser with a file list, folder navigation, and upload tools.
    - id: photos
      label: Photos
      description: Back up phone photos to your drive and find them by date, place, or person.
      guide: photos
      screenshot: /photos-workspace-en.webp
      alt: Fily’s English photo library with thumbnails and browsing options.
    - id: media
      label: Media
      description: Automatically fetch posters, synopses, episode details, and subtitles — browse your movies and TV shows like a personal cinema.
      guide: media
      screenshot: /movies-workspace-en.webp
      alt: Fily’s English media library with movie and TV show posters.
    - id: music
      label: Music
      description: Automatically match album art, artist photos, and synced lyrics — browse by album or artist and build your own playlists.
      guide: music
      screenshot: /music-workspace-en.webp
      alt: Fily’s English music library with demo album covers and track counts.
  enrichmentEyebrow: Automatic Metadata
  enrichmentTitle: Point to a folder. Get a real library.
  enrichmentText: Drop your movies, TV shows, and music into regular folders. Fily automatically matches artwork, details, lyrics, and subtitles so everything looks organized without manual tagging.
  enrichmentLink: See how media libraries work
  enrichmentItems:
    - icon: media
      title: Posters, Episodes & Subtitles
      text: Automatically pulls movie posters, synopses, season & episode info, and lets you search and download matching subtitles on demand.
    - icon: music
      title: Album Art, Artists & Synced Lyrics
      text: Matches high-resolution album covers, artist portraits, and time-synced lyrics — with optional tag write-back to your audio files.
    - icon: local
      title: Local Files Always Come First
      text: Existing .nfo files, local covers, and sidecar subtitles are preserved and respected, never overwritten without your say.
  mobileEyebrow: iOS · Android
  mobileTitle: Your library, in your pocket.
  mobileText: Access your files, automatically back up phone photos, and enjoy movies, TV shows, and lossless music on the go.
  mobileLink: Explore Fily Premium
  mobileShots:
    - id: mobile-files
      label: Files
      caption: Access your home folders, upload files, and manage downloads anywhere.
      screenshot: /mobile/files-en.webp
      alt: Fily mobile app showing connected storage buckets.
    - id: mobile-photos
      label: Photos
      caption: Browse by date, city, or people — with automatic background backup.
      screenshot: /mobile/photos-en.webp
      alt: Fily mobile app showing the photo gallery grid by date, city, and people.
    - id: mobile-media
      label: Media
      caption: Auto-matched posters & subtitles, with native HDR hardware playback and offline cache.
      screenshot: /mobile/media-en.webp
      alt: Fily mobile app showing the movie and TV show poster wall.
    - id: mobile-music
      label: Music
      caption: Auto-matched cover art & synced lyrics, with background playback from your own library.
      screenshot: /mobile/music-en.webp
      alt: Fily mobile app showing the music album library.
  mobileHighlights:
    - icon: backup
      title: Automatic Photo Backup
      text: Incrementally back up your camera roll directly to your home computer with deduplication and resumable uploads — no cloud middleman.
    - icon: hdr
      title: Native HDR & Spatial Audio
      text: Enjoy hardware-accelerated playback with true HDR, multi-channel Spatial Audio, AirPlay casting, and Picture-in-Picture.
    - icon: offline
      title: Offline Cache
      text: Save movies, TV episodes, and lossless albums to your phone for flights and commutes, with automatic playback progress sync.
  storageTitle: Your files stay where they are.
  storageText: Use the drives and folders you already have, with no dedicated storage pool or disk reformatting. Originals keep their names and folders so you can open them on another compatible computer.
  storageLink: See how folder backups work
  backupTitle: Choose what gets a backup
  backupExample:
    - folder: Family photos
      destinations: [Second drive, Encrypted cloud backup]
    - folder: Movie collection
      destinations: [Original drive]
  closingTitle: Start with one folder.
  closingText: The Fily server is free forever. Fily Premium is optional for a more integrated mobile experience.
  pricing: Fily Premium
  feedback: Share feedback
---

<script setup>
import LandingPage from './.vitepress/theme/components/LandingPage.vue'
</script>

<LandingPage :content="$frontmatter.landing" prefix="" />
