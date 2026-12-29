# 元数据与字幕 Provider

Fily 通过可扩展的元数据、封面、歌词与字幕 Provider 为你的**影视媒体库**和**音乐库**自动补全信息。所有 Provider 均可在 **「设置 → 元数据刮削」** 中开关、配置参数并一键测试连通性；如果网络访问外部接口受限，也可在 **「设置 → 网络代理」** 中统一配置代理。

## 影视元数据 Provider

| Provider | 支持范围 | 是否需要 Key | 说明 |
| --- | --- | --- | --- |
| **[TMDB](https://www.themoviedb.org/)** | 电影、剧集、季与分集信息、海报与背景图 | 需要（免费申请） | 支持 v3 API Key 或 v4 Read Access Token，可自定义刮削语言（`zh-CN`、`zh-TW`、`en-US`、`ja-JP` 等），也支持通过环境变量 `FILY_TMDB_API_KEY` 注入。 |
| **[TVMaze](https://www.tvmaze.com/)** | 剧集、季与分集信息及封面 | 无需 | 免 Key 开箱即用，欧美剧集与分集信息完整。 |

## 音乐、歌词与艺人 Provider

| Provider | 支持范围 | 是否需要 Key | 说明 |
| --- | --- | --- | --- |
| **[iTunes](https://www.apple.com/itunes/)** | 曲目、专辑元数据与高清封面 | 无需 | 免 Key，欧美与华语/日韩曲库覆盖全面；可选填商店地区代码（如 `US`、`CN`、`JP`、`HK`）。 |
| **[MusicBrainz](https://musicbrainz.org/)** | 曲目、专辑、多语言艺人别名与 Cover Art Archive 封面 | 无需 | 开源音乐元数据库，可选填自定义 `User-Agent` 联系信息。 |
| **[LRCLIB](https://lrclib.net/)** | 时间轴同步歌词（`.lrc`）与纯文本歌词 | 无需 | 开源免费歌词库，开箱即用。 |
| **[Wikimedia Commons](https://commons.wikimedia.org/)** | 艺术家照片 | 无需 | 通过 Wikidata 查找艺人照片，提供 Wikimedia Commons 缩略图与许可署名信息。 |

## 字幕 Provider

用于影视库在线检索与下载外挂字幕：

| Provider | 支持范围 | 是否需要 Key | 说明 |
| --- | --- | --- | --- |
| **[OpenSubtitles](https://www.opensubtitles.com/)** | 多语言电影与剧集字幕 | 需要 API Key | 支持文件哈希精准匹配与片名检索。 |
| **[ASSRT（伪射手）](https://assrt.net/)** | 中文字幕与双语字幕 | 需要 API Token | 适合检索中文及中英双语 `.srt` / `.ass` 字幕。 |

## 使用建议

- **先测试再全量刮削**：配置完成后建议先点击设置页中的 **「测试连接」**，确认 Key 有效且网络畅通后再批量刮削。
- **网络代理统一生效**：如果访问 TMDB 或 OpenSubtitles 较慢，在 **「设置 → 网络代理」** 配置好代理后，所有刮削与字幕 Provider 会自动复用该代理。
- **优先尊重本地文件**：目录中已有的 `.nfo`、本地海报/专辑封面以及同目录 `.lrc` / `.srt` / `.ass` 文件不会被随意覆盖，仅在你主动触发刮削或标签写回时更新。
