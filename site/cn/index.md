---
layout: home
markdownStyles: false
pageClass: fily-landing-page

landing:
  headline:
    - 家里的电脑，
    - 你的私人数字中心。
  intro: 整理本地文件、同步与加密备份、备份手机照片，并自动为电影、剧集和音乐匹配海报、字幕与同步歌词。安装 Fily，选一个已有文件夹就能开始。
  download: 下载 Fily
  quickStart: 安装指南
  platforms: Windows · macOS · Linux · iOS · Android
  previewLabel: 浏览 Fily 工作空间
  guideLabel: 使用指南
  zoomLabel: 点击放大
  features:
    - id: files
      label: 文件
      description: 在浏览器里搜索、预览和整理现有文件夹。
      guide: files-and-search
      screenshot: /files-workspace-zh.webp
      alt: Fily 中文文件浏览界面，展示目录导航、文件列表和上传工具。
    - id: photos
      label: 照片
      description: 把手机照片留在自己的硬盘上，按日期、地点或人物回看。
      guide: photos
      screenshot: /photos-workspace-zh.webp
      alt: Fily 中文照片库，展示照片缩略图和浏览选项。
    - id: media
      label: 影视
      description: 自动刮削海报、简介、分集信息与外挂字幕，像私人影院一样浏览本地电影和剧集。
      guide: media
      screenshot: /movies-workspace-zh.webp
      alt: Fily 中文影视媒体库，展示电影与剧集海报。
    - id: music
      label: 音乐
      description: 自动匹配专辑封面、艺人照片与同步歌词，按专辑和艺人浏览曲库、建立歌单。
      guide: music
      screenshot: /music-workspace-zh.webp
      alt: Fily 中文音乐库，展示演示专辑的封面和曲目数量。
  enrichmentEyebrow: 自动刮削与整理
  enrichmentTitle: 选好文件夹，自动变成完整媒体库。
  enrichmentText: 电影、剧集和音乐照常放进普通文件夹即可。Fily 会自动补全海报、简介、分集、歌词与字幕，无需手动整理标签，打开就是私人影院与音乐库。
  enrichmentLink: 了解影视与音乐库
  enrichmentItems:
    - icon: media
      title: 影视海报、分集与外挂字幕
      text: 自动识别电影与剧集，补全海报、简介、季与分集信息，并支持按需在线检索下载匹配字幕。
    - icon: music
      title: 专辑封面、艺人照片与同步歌词
      text: 自动匹配高清专辑封面、艺人照片和时间轴同步歌词，也支持把整理好的标签写回音频文件。
    - icon: local
      title: 优先尊重你的本地文件
      text: 目录中已有的 .nfo、本地封面和同目录字幕会被直接读取并保留，不会擅自覆盖原文件。
  mobileEyebrow: iOS · Android
  mobileTitle: 把家里的媒体库，装进口袋。
  mobileText: 在手机上随时访问文件、自动备份相册，并畅享电影、剧集与无损音乐。
  mobileLink: 了解 Fily Premium
  mobileShots:
    - id: mobile-files
      label: 文件
      caption: 随时访问家中文件夹，上传下载与离线管理一步到位。
      screenshot: /mobile/files-zh.webp
      alt: Fily 移动端中文存储桶文件列表界面。
    - id: mobile-photos
      label: 照片
      caption: 按日期、城市与人物回看，支持手机相册自动备份。
      screenshot: /mobile/photos-zh.webp
      alt: Fily 移动端中文照片库界面，展示网格缩略图与日期/城市/人物筛选。
    - id: mobile-media
      label: 影视
      caption: 自动匹配海报与字幕，支持原生硬件加速 HDR 播放与离线缓存。
      screenshot: /mobile/media-zh.webp
      alt: Fily 移动端中文影视库海报墙界面。
    - id: mobile-music
      label: 音乐
      caption: 自动匹配封面与同步歌词，支持锁屏后台播放自己的无损曲库。
      screenshot: /mobile/music-zh.webp
      alt: Fily 移动端中文音乐专辑库界面。
  mobileHighlights:
    - icon: backup
      title: 手机相册自动备份
      text: 手机照片增量直传回家里的电脑，支持自动去重与断点续传，不经任何第三方云端中转。
    - icon: hdr
      title: 原生 HDR 与空间音频
      text: 调用系统原生硬件解码，畅享真 HDR、多声道空间音频、AirPlay 投屏与画中画体验。
    - icon: offline
      title: 影视与音乐离线缓存
      text: 出行前把电影、剧集和无损专辑缓存到手机，离线流畅播放，联网后自动同步观看进度。
  storageTitle: 文件留在原来的地方。
  storageText: 直接使用已有硬盘和文件夹，无需创建专用存储池或格式化硬盘。原件保留原来的名字和目录，换台兼容的电脑也能直接打开。
  storageLink: 了解按文件夹备份
  backupTitle: 按文件夹选择备份位置
  backupExample:
    - folder: 家庭照片
      destinations: [第二块硬盘, 加密网盘备份]
    - folder: 电影收藏
      destinations: [保留在原盘]
  closingTitle: 从一个文件夹开始。
  closingText: Fily 服务端永久免费。需要更完整的移动端体验时，可以选择 Fily Premium。
  pricing: 了解 Fily Premium
  feedback: 反馈与建议
---

<script setup>
import LandingPage from '../.vitepress/theme/components/LandingPage.vue'
</script>

<LandingPage :content="$frontmatter.landing" prefix="/cn" />
