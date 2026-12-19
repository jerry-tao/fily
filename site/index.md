---
layout: home

hero:
  name: Fily
  text: 文件留在原处，重要的多存几份。
  tagline: 面向个人和家庭的文件管理与备份工具。用家里的电脑就能收集手机照片、整理文件、播放影音，并为重要文件夹单独设置备份。
  image:
    src: /logo.svg
    alt: Fily
  actions:
    - theme: brand
      text: 立即下载
      link: /download
    - theme: alt
      text: 快速开始
      link: /guide/getting-started
    - theme: alt
      text: GitHub
      link: https://github.com/jerry-tao/fily

features:
  - icon: 📁
    title: 文件留在原处
    details: 直接使用已有文件夹，无需安装专用 NAS 系统、格式化硬盘或配置 RAID。退出 Fily 也能用系统文件管理器直接打开。
  - icon: 🗂️
    title: 按文件夹决定备份策略
    details: 重要的照片备份到另一块硬盘并加密上传网盘，可重新下载的电影只管播放、不占备份空间。
  - icon: 🔐
    title: 本机加密上传网盘
    details: 文件和目录索引都在本机加密，再交给网盘客户端同步。丢失电脑也能用另一台电脑和密钥恢复。
  - icon: 📱
    title: 轻松同步手机照片
    details: 内置 WebDAV 服务，可轻松将手机照片同步到电脑，按日期、城市和本地人脸识别浏览。
  - icon: 🎬
    title: 照片、影视与音乐
    details: 统一浏览照片、电影剧集和音乐库，侧栏实时查看磁盘剩余空间、CPU 和内存占用。
  - icon: 🔌
    title: API、WebDAV 与 S3
    details: 内置 REST File API（含 OpenAPI 文档）、WebDAV 和独立端口的 S3 兼容协议，方便脚本、第三方客户端和备份工具接入。
---

<div class="fily-preview">
  <img src="/dashboard.png" alt="Fily 首页仪表盘，展示示例文件夹的存储用量、照片与视频数量、备份目标和后台任务" />
</div>
