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
      label: '简体中文',
      lang: 'zh-CN',
      description: '文件留在原处，重要的多存几份。面向个人和家庭的文件管理与备份工具。',
      themeConfig: {
        nav: [
          { text: '下载', link: '/download' },
          { text: '使用指南', link: '/guide/getting-started' },
          { text: '备份与加密', link: '/guide/backup-and-sync' },
          { text: '常见问题', link: '/guide/faq' },
          {
            text: releaseLabel,
            link: releaseUrl,
          },
        ],
        sidebar: {
          '/guide/': [
            {
              text: '入门',
              items: [
                { text: '快速开始', link: '/guide/getting-started' },
                { text: '安装与部署详解', link: '/guide/installation' },
              ],
            },
            {
              text: '核心功能',
              items: [
                { text: '文件管理、搜索与查重', link: '/guide/files-and-search' },
                { text: '备份与同步', link: '/guide/backup-and-sync' },
                { text: '加密备份与恢复', link: '/guide/encryption' },
                { text: '影视媒体库', link: '/guide/media' },
                { text: '音乐库', link: '/guide/music' },
                { text: 'API、WebDAV 与 S3', link: '/guide/api-and-protocols' },
              ],
            },
            {
              text: '照片',
              items: [
                { text: '照片库管理', link: '/guide/photos' },
                { text: '同步手机照片', link: '/guide/phone-webdav' },
                { text: '本地人脸识别', link: '/guide/face-recognition' },
              ],
            },
            {
              text: '运维与参考',
              items: [
                { text: '后台任务、通知与审计日志', link: '/guide/tasks-and-audit' },
                { text: '常见问题与许可', link: '/guide/faq' },
                { text: '技术支持', link: '/support' },
                { text: '服务条款与退款政策', link: '/terms' },
                { text: '隐私政策', link: '/privacy' },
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
          message: '基于 Apache License 2.0 开源 · <a href="/terms">服务条款与退款</a> · <a href="/privacy">隐私政策</a> · <a href="/support">技术支持</a>',
          copyright: 'Copyright © Fily Contributors',
        },
      },
    },
    en: {
      label: 'English',
      lang: 'en-US',
      link: '/en/',
      description: 'Keep your files where they are. Make extra copies of what matters.',
      themeConfig: {
        nav: [
          { text: 'Download', link: '/en/download' },
          { text: 'Guide', link: '/en/guide/getting-started' },
          { text: 'Backup & Crypto', link: '/en/guide/backup-and-sync' },
          { text: 'FAQ', link: '/en/guide/faq' },
          {
            text: releaseLabel,
            link: releaseUrl,
          },
        ],
        sidebar: {
          '/en/guide/': [
            {
              text: 'Getting Started',
              items: [
                { text: 'Quick Start', link: '/en/guide/getting-started' },
                { text: 'Installation & Deployment', link: '/en/guide/installation' },
              ],
            },
            {
              text: 'Core Features',
              items: [
                { text: 'Files, Search & Deduplication', link: '/en/guide/files-and-search' },
                { text: 'Backup & Sync', link: '/en/guide/backup-and-sync' },
                { text: 'Encryption & Restore', link: '/en/guide/encryption' },
                { text: 'Media Library', link: '/en/guide/media' },
                { text: 'Music Library', link: '/en/guide/music' },
                { text: 'API, WebDAV & S3', link: '/en/guide/api-and-protocols' },
              ],
            },
            {
              text: 'Photos',
              items: [
                { text: 'Photo Library', link: '/en/guide/photos' },
                { text: 'Sync Phone Photos', link: '/en/guide/phone-webdav' },
                { text: 'Face Recognition', link: '/en/guide/face-recognition' },
              ],
            },
            {
              text: 'Operations & Reference',
              items: [
                { text: 'Tasks, Notifications & Audit Log', link: '/en/guide/tasks-and-audit' },
                { text: 'FAQ & License', link: '/en/guide/faq' },
                { text: 'Support', link: '/en/support' },
                { text: 'Terms & Refund Policy', link: '/en/terms' },
                { text: 'Privacy Policy', link: '/en/privacy' },
              ],
            },
          ],
        },
        footer: {
          message: 'Released under the Apache License 2.0 · <a href="/en/terms">Terms & Refunds</a> · <a href="/en/privacy">Privacy Policy</a> · <a href="/en/support">Support</a>',
          copyright: 'Copyright © Fily Contributors',
        },
      },
    },
  },
})
