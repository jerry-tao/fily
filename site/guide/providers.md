# Metadata & Subtitle Providers

Fily uses pluggable metadata, artwork, lyrics, and subtitle providers to enrich your **Media Library** and **Music Library** automatically. All providers can be enabled, tested, and configured under **Settings → Metadata Providers** (and **Settings → Network Proxy** if you need an HTTP/SOCKS proxy to reach external APIs).

## Video Metadata Providers

| Provider | Scope | Auth Required | Notes |
| --- | --- | --- | --- |
| **[TMDB](https://www.themoviedb.org/)** | Movies, TV shows, seasons, episodes, posters & backdrops | API Key (free) | Supports v3 API Key or v4 Read Access Token, configurable scraping language (`en-US`, `zh-CN`, `ja-JP`, etc.), or `FILY_TMDB_API_KEY` env var. |
| **[TVMaze](https://www.tvmaze.com/)** | TV shows, seasons, episodes & artwork | None | Works out of the box with no API key; strong coverage for Western TV series. |

## Music, Lyrics & Artist Providers

| Provider | Scope | Auth Required | Notes |
| --- | --- | --- | --- |
| **[iTunes](https://www.apple.com/itunes/)** | Tracks, albums & high-res cover art | None | Broad global and C-pop/J-pop catalog; optional store country code (`US`, `CN`, `JP`, `HK`). |
| **[MusicBrainz](https://musicbrainz.org/)** | Tracks, albums, multilingual artist aliases & Cover Art Archive | None | Open music database; optional custom `User-Agent` contact string. |
| **[LRCLIB](https://lrclib.net/)** | Synced (`.lrc`) and plain lyrics | None | Free open-source lyrics library. |
| **[Wikimedia Commons](https://commons.wikimedia.org/)** | Artist photos | None | Looks up artist photos via Wikidata with Wikimedia Commons thumbnails and license attribution. |

## Subtitle Providers

For online subtitle search and download in the Media Library:

| Provider | Scope | Auth Required | Notes |
| --- | --- | --- | --- |
| **[OpenSubtitles](https://www.opensubtitles.com/)** | Multi-language movie & TV subtitles | API Key | Supports hash matching and title search across languages. |
| **[ASSRT](https://assrt.net/)** | Chinese & bilingual subtitles | API Token | Popular source for Chinese and bilingual `.srt` / `.ass` subtitles. |

## Tips

- **Test connections first**: Use the built-in **Test** button on each provider in Settings to verify API keys and network reachability before running a full library scrape.
- **Behind a firewall or proxy?** Configure your proxy once in **Settings → Network Proxy** — all scraper and subtitle providers will route requests through it automatically.
- **Local files always win**: Existing `.nfo`, local poster/cover images, and sidecar `.lrc` / `.srt` / `.ass` files in your folders are preserved and never overwritten unless you explicitly trigger scraping or tag write-back.
