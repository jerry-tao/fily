const POSTHOG_KEY =
  (import.meta.env.VITE_POSTHOG_KEY as string | undefined) ||
  'phc_okSV9wJ3g5RKJo9rAUVTQazTLmdggnTM4U5wTeAsrBKC'

const POSTHOG_HOST =
  (import.meta.env.VITE_POSTHOG_HOST as string | undefined) ||
  'https://us.i.posthog.com'

type PostHogClient = typeof import('posthog-js').default

let posthogClient: PostHogClient | null = null
let initialized = false
let listenersBound = false

function isLocalHost(): boolean {
  if (typeof window === 'undefined') return true
  const host = window.location.hostname
  return host === 'localhost' || host === '127.0.0.1' || host === '::1'
}

export function detectLocale(pathname = typeof window !== 'undefined' ? window.location.pathname : '/'): 'zh' | 'en' {
  return pathname === '/cn' || pathname.startsWith('/cn/') ? 'zh' : 'en'
}

export function captureEvent(event: string, properties: Record<string, unknown> = {}): void {
  if (!posthogClient || typeof window === 'undefined') return
  const pathname = window.location.pathname
  posthogClient.capture(event, {
    locale: detectLocale(pathname),
    page_path: pathname,
    ...properties,
  })
}

function classifyCopiedCommand(codeText: string): string {
  const normalized = codeText.trim()
  if (normalized.includes('install.sh') && normalized.includes('--systemd')) {
    return 'linux_systemd'
  }
  if (normalized.includes('install.sh')) {
    return 'linux_install_script'
  }
  if (normalized.includes('docker run') || normalized.includes('docker compose')) {
    return 'docker_run'
  }
  return 'code_snippet'
}

function bindGlobalListeners(): void {
  if (listenersBound || typeof document === 'undefined') return
  listenersBound = true

  document.addEventListener(
    'click',
    (event) => {
      const target = event.target as HTMLElement | null
      if (!target) return

      // 1. Track code block copy button clicks (Linux install script / Docker commands)
      const copyBtn = target.closest('button.copy') as HTMLButtonElement | null
      if (copyBtn) {
        const container = copyBtn.closest('div[class*="language-"]')
        const codeEl = container?.querySelector('pre code')
        const codeText = codeEl?.textContent ?? ''
        captureEvent('install_command_copy', {
          command_type: classifyCopiedCommand(codeText),
        })
        return
      }

      // 2. Track Hero CTA clicks and outbound links (skip download buttons tracked explicitly)
      const link = target.closest('a[href]') as HTMLAnchorElement | null
      if (!link || link.dataset.phEvent) return

      const rawHref = link.getAttribute('href') || ''
      if (!rawHref || rawHref.startsWith('#')) return

      const label = (link.textContent || '').trim().slice(0, 80)

      if (link.closest('.VPHero .actions')) {
        captureEvent('cta_click', {
          label,
          href: rawHref,
          location: 'hero',
        })
        return
      }

      if (rawHref.startsWith('mailto:')) {
        captureEvent('outbound_link_click', {
          label,
          href: rawHref,
          host: 'mailto',
        })
        return
      }

      try {
        const url = new URL(rawHref, window.location.origin)
        if (url.origin !== window.location.origin && (url.protocol === 'http:' || url.protocol === 'https:')) {
          captureEvent('outbound_link_click', {
            label,
            href: url.href,
            host: url.host,
          })
        }
      } catch {
        // Ignore malformed hrefs
      }
    },
    { capture: true },
  )
}

export function initPostHog(): void {
  if (typeof window === 'undefined' || initialized || !POSTHOG_KEY) return

  const debug = import.meta.env.VITE_POSTHOG_DEBUG === 'true'
  if ((!import.meta.env.PROD || isLocalHost()) && !debug) return

  initialized = true
  void import('posthog-js').then(({ default: posthog }) => {
    posthog.init(POSTHOG_KEY, {
      api_host: POSTHOG_HOST,
      ui_host: 'https://us.posthog.com',
      // Cookieless privacy-first mode: no cookies or localStorage written
      persistence: 'memory',
      person_profiles: 'identified_only',
      // Automatically track SPA route changes and dwell/leave events
      capture_pageview: 'history_change',
      capture_pageleave: true,
      autocapture: false,
      disable_session_recording: true,
      respect_dnt: true,
    })
    posthogClient = posthog
    bindGlobalListeners()
  })
}
