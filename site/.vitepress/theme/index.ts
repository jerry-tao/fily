import DefaultTheme from 'vitepress/theme'
import type { Theme } from 'vitepress'
import QuickDownload from './components/QuickDownload.vue'
import VersionBadge from './components/VersionBadge.vue'
import { initPostHog } from './analytics'
import './custom.css'

export default {
  extends: DefaultTheme,
  enhanceApp({ app }) {
    app.component('QuickDownload', QuickDownload)
    app.component('VersionBadge', VersionBadge)
    initPostHog()
  },
} satisfies Theme
