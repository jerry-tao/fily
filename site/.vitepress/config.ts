import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { defineConfig } from 'vitepress'

const __dirname = dirname(fileURLToPath(import.meta.url))

function readAppVersion(): string {
  try {
    const src = readFileSync(resolve(__dirname, '../../pkg/pkg.go'), 'utf8')
    const match = src.match(/const\s+Version\s*=\s*"([^"]+)"/)
    if (match?.[1]) return match[1]
  } catch {
    // Fallback if pkg/pkg.go is unavailable
  }
  return ''
}

const appVersion = readAppVersion()
const releaseLabel = appVersion ? `v${appVersion}` : 'Releases'
const releaseUrl = appVersion
  ? `https://github.com/jerry-tao/fily/releases/tag/v${appVersion}`
  : 'https://github.com/jerry-tao/fily/releases'

export default defineConfig({
  title: 'Fily',
  cleanUrls: true,
  lastUpdated: true,
  vite: {
    define: {
      __FILY_VERSION__: JSON.stringify(appVersion),
    },
  },
  head: [
    ['link', { rel: 'icon', type: 'image/svg+xml', href: '/logo.svg' }],
    ['meta', { name: 'theme-color', content: '#1b6248' }],
  ],
  themeConfig: {
    logo: '/logo.svg',
    socialLinks: [
      { icon: 'github', link: 'https://github.com/jerry-tao/fily' },
    ],
    search: {
      provider: 'local',
    },
  },
  locales: {
    root: {
      label: 'English',
      lang: 'en-US',
      description: 'Organize files, sync and encrypt backups, back up photos, and play movies, TV shows, and music on the computer you already own.',
      themeConfig: {
        nav: [
          { text: 'Download', link: '/download' },
          { text: 'Guide', link: '/guide/getting-started' },
          { text: 'FAQ', link: '/guide/faq' },
          {
            text: releaseLabel,
            link: releaseUrl,
          },
        ],
        sidebar: {
          '/guide/': [
            {
              text: 'Getting Started',
              items: [
                { text: 'Quick Start', link: '/guide/getting-started' },
                { text: 'Installation & Deployment', link: '/guide/installation' },
              ],
            },
            {
              text: 'Files & Backup',
              items: [
                { text: 'Files, Search & Deduplication', link: '/guide/files-and-search' },
                { text: 'Backup & Sync', link: '/guide/backup-and-sync' },
                { text: 'Encryption & Restore', link: '/guide/encryption' },
              ],
            },
            {
              text: 'Photos',
              items: [
                { text: 'Photo Library', link: '/guide/photos' },
                { text: 'Sync Phone Photos', link: '/guide/phone-webdav' },
                { text: 'Face Recognition', link: '/guide/face-recognition' },
              ],
            },
            {
              text: 'Media & Music',
              items: [
                { text: 'Media Library', link: '/guide/media' },
                { text: 'Music Library', link: '/guide/music' },
                { text: 'Metadata & Subtitle Providers', link: '/guide/providers' },
              ],
            },
            {
              text: 'Protocols & API',
              items: [
                { text: 'WebDAV & S3', link: '/guide/webdav-and-s3' },
                { text: 'HTTP / File API', link: '/guide/api' },
              ],
            },
            {
              text: 'Operations & Reference',
              items: [
                { text: 'Audit Log', link: '/guide/audit-log' },
                { text: 'FAQ & License', link: '/guide/faq' },
                { text: 'Pricing', link: '/pricing' },
                { text: 'Support', link: '/support' },
                { text: 'Terms & Refund Policy', link: '/terms' },
                { text: 'Privacy Policy', link: '/privacy' },
              ],
            },
          ],
        },
        footer: {
          message: 'Released under the Apache License 2.0 · <a href="/pricing">Pricing</a> · <a href="/terms">Terms & Refunds</a> · <a href="/privacy">Privacy Policy</a> · <a href="/support">Support</a>',
          copyright: 'Copyright © Fily Contributors',
        },
      },
    },
    cn: {
      label: '简体中文',
      lang: 'zh-CN',
      link: '/cn/',
      description: '把家里的电脑用作私人数字中心：整理文件、同步与加密备份、管理照片，以及播放电影、剧集和音乐。直接使用已有硬盘和文件夹。',
      themeConfig: {
        nav: [
          { text: '下载', link: '/cn/download' },
          { text: '使用指南', link: '/cn/guide/getting-started' },
          { text: '常见问题', link: '/cn/guide/faq' },
          {
            text: releaseLabel,
            link: releaseUrl,
          },
        ],
        sidebar: {
          '/cn/guide/': [
            {
              text: '入门',
              items: [
                { text: '快速开始', link: '/cn/guide/getting-started' },
                { text: '安装与部署详解', link: '/cn/guide/installation' },
              ],
            },
            {
              text: '文件与备份',
              items: [
                { text: '文件管理、搜索与查重', link: '/cn/guide/files-and-search' },
                { text: '备份与同步', link: '/cn/guide/backup-and-sync' },
                { text: '加密备份与恢复', link: '/cn/guide/encryption' },
              ],
            },
            {
              text: '照片',
              items: [
                { text: '照片库管理', link: '/cn/guide/photos' },
                { text: '同步手机照片', link: '/cn/guide/phone-webdav' },
                { text: '本地人脸识别', link: '/cn/guide/face-recognition' },
              ],
            },
            {
              text: '影视与音乐',
              items: [
                { text: '影视媒体库', link: '/cn/guide/media' },
                { text: '音乐库', link: '/cn/guide/music' },
                { text: '元数据与字幕 Provider', link: '/cn/guide/providers' },
              ],
            },
            {
              text: '协议与 API',
              items: [
                { text: 'WebDAV 与 S3', link: '/cn/guide/webdav-and-s3' },
                { text: 'HTTP / File API', link: '/cn/guide/api' },
              ],
            },
            {
              text: '运维与参考',
              items: [
                { text: '审计日志', link: '/cn/guide/audit-log' },
                { text: '常见问题与许可', link: '/cn/guide/faq' },
                { text: '定价', link: '/cn/pricing' },
                { text: '技术支持', link: '/cn/support' },
                { text: '服务条款与退款政策', link: '/cn/terms' },
                { text: '隐私政策', link: '/cn/privacy' },
              ],
            },
          ],
        },
        outline: {
          label: '本页目录',
          level: [2, 3],
        },
        docFooter: {
          prev: '上一页',
          next: '下一页',
        },
        lastUpdated: {
          text: '最后更新',
        },
        footer: {
          message: '基于 Apache License 2.0 开源 · <a href="/cn/pricing">定价</a> · <a href="/cn/terms">服务条款与退款</a> · <a href="/cn/privacy">隐私政策</a> · <a href="/cn/support">技术支持</a>',
          copyright: 'Copyright © Fily Contributors',
        },
      },
    },
  },
})
