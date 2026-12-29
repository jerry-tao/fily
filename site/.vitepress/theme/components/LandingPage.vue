<script setup lang="ts">
import { withBase } from 'vitepress'
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { captureEvent } from '../analytics'

type Feature = {
  id: string
  label: string
  path?: string
  description: string
  guide: string
  screenshot: string
  alt: string
}

type MobileShot = {
  id: string
  label: string
  caption: string
  screenshot: string
  alt: string
}

type HighlightCard = {
  icon: 'media' | 'music' | 'local' | 'backup' | 'offline' | 'hdr'
  title: string
  text: string
}

type Landing = {
  headline: string[]
  intro: string
  download: string
  quickStart: string
  platforms: string
  previewLabel: string
  guideLabel: string
  zoomLabel: string
  features: Feature[]
  enrichmentEyebrow: string
  enrichmentTitle: string
  enrichmentText: string
  enrichmentLink: string
  enrichmentItems: HighlightCard[]
  mobileEyebrow: string
  mobileTitle: string
  mobileText: string
  mobileLink: string
  mobileShots: MobileShot[]
  mobileHighlights: HighlightCard[]
  storageTitle: string
  storageText: string
  storageLink: string
  backupTitle: string
  backupExample: { folder: string; destinations: string[] }[]
  closingTitle: string
  closingText: string
  pricing: string
  feedback: string
}

const props = defineProps<{ content: Landing; prefix: string }>()
const selected = ref(0)
const tabs = ref<HTMLButtonElement[]>([])
const lightbox = ref<{ src: string; alt: string; caption: string; isMobile?: boolean } | null>(null)

const guide = (path: string) => withBase(props.prefix + '/guide/' + path)
const activeFeature = computed(() => props.content.features[selected.value] ?? props.content.features[0])

function selectTab(index: number) {
  if (selected.value === index) return
  selected.value = index
  const feature = props.content.features[index]
  if (feature) {
    captureEvent('landing_tab_select', { tab: feature.id })
  }
}

function trackCta(label: string, href: string, location: string) {
  captureEvent('cta_click', { label, href, location })
}

function openLightbox(src: string, alt: string, caption: string, isMobile = false) {
  lightbox.value = { src: withBase(src), alt, caption, isMobile }
  captureEvent('screenshot_zoom', { kind: isMobile ? 'mobile' : 'desktop', caption })
}

function closeLightbox() {
  lightbox.value = null
}

function onKeydown(event: KeyboardEvent) {
  if (event.key === 'Escape' && lightbox.value) {
    closeLightbox()
  }
}

onMounted(() => {
  window.addEventListener('keydown', onKeydown)
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKeydown)
})

function moveTab(event: KeyboardEvent, index: number) {
  const count = props.content.features.length
  const positions: Record<string, number> = {
    ArrowRight: (index + 1) % count,
    ArrowLeft: (index + count - 1) % count,
    Home: 0,
    End: count - 1,
  }
  const next = positions[event.key]
  if (next === undefined) return
  event.preventDefault()
  selectTab(next)
  tabs.value[next]?.focus()
}
</script>

<template>
  <main class="landing">
    <section class="landing-hero">
      <div class="landing-inner hero-layout">
        <div class="hero-copy">
          <h1>
            <span v-for="line in content.headline" :key="line">{{ line }}</span>
          </h1>
          <p>{{ content.intro }}</p>
          <div class="hero-actions">
            <a
              class="landing-button"
              :href="withBase(prefix + '/download')"
              data-ph-event="cta_click"
              @click="trackCta(content.download, withBase(prefix + '/download'), 'hero')"
            >
              {{ content.download }} <span aria-hidden="true">↓</span>
            </a>
            <a
              class="hero-guide"
              :href="guide('getting-started')"
              data-ph-event="cta_click"
              @click="trackCta(content.quickStart, guide('getting-started'), 'hero')"
            >
              {{ content.quickStart }} <span aria-hidden="true">↗</span>
            </a>
          </div>
          <p class="platforms">{{ content.platforms }}</p>
        </div>

        <div class="product-showcase">
          <div class="preview-tabs-wrap">
            <div class="preview-tabs" role="tablist" :aria-label="content.previewLabel">
              <button
                v-for="(feature, index) in content.features"
                :id="'preview-tab-' + feature.id"
                :key="feature.id"
                ref="tabs"
                type="button"
                role="tab"
                :aria-selected="selected === index"
                :aria-controls="'preview-' + feature.id"
                :tabindex="selected === index ? 0 : -1"
                @click="selectTab(index)"
                @keydown="moveTab($event, index)"
              >
                {{ feature.label }}
              </button>
            </div>
          </div>

          <div class="window-frame">
            <div class="window-bar" aria-hidden="true">
              <div class="window-dots">
                <span class="dot dot-red" />
                <span class="dot dot-yellow" />
                <span class="dot dot-green" />
              </div>
              <div class="window-address">
                fily.local/{{ activeFeature.path || activeFeature.id }}
              </div>
              <div class="window-spacer" />
            </div>

            <div class="window-viewport">
              <button
                v-for="(feature, index) in content.features"
                :id="'preview-' + feature.id"
                :key="feature.id"
                type="button"
                class="viewport-slide"
                :class="{ 'is-active': selected === index }"
                role="tabpanel"
                :aria-labelledby="'preview-tab-' + feature.id"
                :aria-hidden="selected !== index"
                :tabindex="selected === index ? 0 : -1"
                :aria-label="feature.label + ' · ' + content.zoomLabel"
                @click="openLightbox(feature.screenshot, feature.alt, feature.description, false)"
              >
                <img
                  :src="withBase(feature.screenshot)"
                  :alt="feature.alt"
                  :loading="index === 0 ? 'eager' : 'lazy'"
                  :fetchpriority="index === 0 ? 'high' : undefined"
                  width="1440"
                  height="1056"
                />
                <span class="zoom-hint" aria-hidden="true">{{ content.zoomLabel }} ⤢</span>
              </button>
            </div>
          </div>

          <div class="preview-caption">
            <p>{{ activeFeature.description }}</p>
            <a :href="guide(activeFeature.guide)" :aria-label="activeFeature.label + ' · ' + content.guideLabel">
              {{ content.guideLabel }} <span aria-hidden="true">↗</span>
            </a>
          </div>
        </div>
      </div>
    </section>

    <section class="landing-inner storage-section">
      <div class="storage-copy">
        <h2>{{ content.storageTitle }}</h2>
        <p>{{ content.storageText }}</p>
        <a :href="guide('backup-and-sync')">
          {{ content.storageLink }} <span aria-hidden="true">↗</span>
        </a>
      </div>
      <div class="backup-example">
        <div class="backup-header">
          <h3>{{ content.backupTitle }}</h3>
          <span class="backup-live-dot" aria-hidden="true" />
        </div>

        <div class="flow-diagram">
          <!-- Row 1: Active multi-destination flowing backup -->
          <div v-if="content.backupExample[0]" class="flow-group is-active">
            <div class="flow-node flow-source">
              <span class="node-icon" aria-hidden="true">
                <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
                  <path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V7z" />
                </svg>
              </span>
              <span class="node-label">{{ content.backupExample[0].folder }}</span>
            </div>

            <svg class="flow-wires" viewBox="0 0 120 96" fill="none" preserveAspectRatio="none" aria-hidden="true">
              <defs>
                <linearGradient id="fily-flow-grad" x1="0" y1="0" x2="120" y2="0" gradientUnits="userSpaceOnUse">
                  <stop offset="0%" stop-color="#1b6248" stop-opacity="0.35" />
                  <stop offset="50%" stop-color="#219562" stop-opacity="0.95" />
                  <stop offset="100%" stop-color="#6fd396" stop-opacity="0.85" />
                </linearGradient>
                <filter id="fily-glow" x="-50%" y="-50%" width="200%" height="200%">
                  <feGaussianBlur stdDeviation="2.5" result="blur" />
                  <feMerge>
                    <feMergeNode in="blur" />
                    <feMergeNode in="SourceGraphic" />
                  </feMerge>
                </filter>
              </defs>

              <!-- Base tracks -->
              <path d="M 0 48 C 46 48, 52 22, 120 22" class="wire-track" />
              <path d="M 0 48 C 46 48, 52 74, 120 74" class="wire-track" />

              <!-- Animated dashed flow streams -->
              <path id="fily-path-top" d="M 0 48 C 46 48, 52 22, 120 22" class="wire-stream" stroke="url(#fily-flow-grad)" />
              <path id="fily-path-bottom" d="M 0 48 C 46 48, 52 74, 120 74" class="wire-stream wire-stream-delay" stroke="url(#fily-flow-grad)" />

              <!-- Flowing glowing data packets -->
              <circle r="3.6" class="wire-packet" filter="url(#fily-glow)">
                <animateMotion dur="2.4s" repeatCount="indefinite" keyPoints="0;1" keyTimes="0;1" calcMode="spline" keySplines="0.4 0 0.2 1">
                  <mpath href="#fily-path-top" />
                </animateMotion>
              </circle>
              <circle r="3.6" class="wire-packet" filter="url(#fily-glow)">
                <animateMotion dur="2.4s" begin="1.2s" repeatCount="indefinite" keyPoints="0;1" keyTimes="0;1" calcMode="spline" keySplines="0.4 0 0.2 1">
                  <mpath href="#fily-path-top" />
                </animateMotion>
              </circle>
              <circle r="3.6" class="wire-packet" filter="url(#fily-glow)">
                <animateMotion dur="2.6s" begin="0.4s" repeatCount="indefinite" keyPoints="0;1" keyTimes="0;1" calcMode="spline" keySplines="0.4 0 0.2 1">
                  <mpath href="#fily-path-bottom" />
                </animateMotion>
              </circle>
              <circle r="3.6" class="wire-packet" filter="url(#fily-glow)">
                <animateMotion dur="2.6s" begin="1.7s" repeatCount="indefinite" keyPoints="0;1" keyTimes="0;1" calcMode="spline" keySplines="0.4 0 0.2 1">
                  <mpath href="#fily-path-bottom" />
                </animateMotion>
              </circle>
            </svg>

            <div class="flow-targets">
              <div class="flow-node flow-target">
                <span class="node-icon" aria-hidden="true">
                  <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
                    <rect x="3" y="5" width="18" height="14" rx="2.5" />
                    <path d="M3 14h18M7 16.5h.01M10.5 16.5h.01" />
                  </svg>
                </span>
                <span class="node-label">{{ content.backupExample[0].destinations[0] }}</span>
              </div>
              <div class="flow-node flow-target is-encrypted">
                <span class="node-icon" aria-hidden="true">
                  <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
                    <rect x="5" y="11" width="14" height="9" rx="2" />
                    <path d="M8 11V8a4 4 0 1 1 8 0v3" />
                  </svg>
                </span>
                <span class="node-label">{{ content.backupExample[0].destinations[1] }}</span>
              </div>
            </div>
          </div>

          <!-- Row 2: Stay local (no extra backup) -->
          <div v-if="content.backupExample[1]" class="flow-group is-local">
            <div class="flow-node flow-source">
              <span class="node-icon" aria-hidden="true">
                <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
                  <rect x="2" y="4" width="20" height="16" rx="2.5" />
                  <path d="M7 4v16M17 4v16M2 12h20" />
                </svg>
              </span>
              <span class="node-label">{{ content.backupExample[1].folder }}</span>
            </div>

            <svg class="flow-wires is-single" viewBox="0 0 120 36" fill="none" preserveAspectRatio="none" aria-hidden="true">
              <path d="M 0 18 L 120 18" class="wire-track is-muted" />
            </svg>

            <div class="flow-targets">
              <div class="flow-node flow-target is-muted">
                <span class="node-icon" aria-hidden="true">
                  <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
                    <rect x="3" y="5" width="18" height="14" rx="2.5" />
                    <path d="M3 14h18M7 16.5h.01" />
                  </svg>
                </span>
                <span class="node-label">{{ content.backupExample[1].destinations[0] }}</span>
              </div>
            </div>
          </div>
        </div>
      </div>
    </section>

    <section class="enrichment-band">
      <div class="landing-inner enrichment-section">
        <div class="enrichment-copy">
          <span class="section-eyebrow">{{ content.enrichmentEyebrow }}</span>
          <h2>{{ content.enrichmentTitle }}</h2>
          <p>{{ content.enrichmentText }}</p>
          <a :href="guide('media')">
            {{ content.enrichmentLink }} <span aria-hidden="true">↗</span>
          </a>
        </div>
        <div class="enrichment-cards">
          <article v-for="item in content.enrichmentItems" :key="item.title" class="feature-card">
            <div class="feature-icon" aria-hidden="true">
              <svg v-if="item.icon === 'media'" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
                <rect x="2" y="4" width="20" height="16" rx="2.5" />
                <path d="M7 4v16M17 4v16M2 9h5M2 15h5M17 9h5M17 15h5" />
              </svg>
              <svg v-else-if="item.icon === 'music'" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
                <path d="M9 18V5l12-2v13" />
                <circle cx="6" cy="18" r="3" />
                <circle cx="18" cy="16" r="3" />
              </svg>
              <svg v-else viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
                <path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V7z" />
                <path d="m9 13 2 2 4-4" />
              </svg>
            </div>
            <div>
              <h3>{{ item.title }}</h3>
              <p>{{ item.text }}</p>
            </div>
          </article>
        </div>
      </div>
    </section>

    <section class="mobile-section">
      <div class="landing-inner">
        <div class="mobile-header">
          <div>
            <span class="section-eyebrow">{{ content.mobileEyebrow }}</span>
            <h2>{{ content.mobileTitle }}</h2>
            <p>{{ content.mobileText }}</p>
          </div>
          <a
            class="mobile-cta-link"
            :href="withBase(prefix + '/pricing')"
            data-ph-event="cta_click"
            @click="trackCta(content.mobileLink, withBase(prefix + '/pricing'), 'mobile_section')"
          >
            {{ content.mobileLink }} <span aria-hidden="true">↗</span>
          </a>
        </div>

        <div class="mobile-grid">
          <figure
            v-for="(shot, index) in content.mobileShots"
            :key="shot.id"
            class="mobile-card"
            :class="{ 'is-offset': index % 2 === 1 }"
          >
            <button
              type="button"
              class="phone-frame"
              :aria-label="shot.label + ' · ' + content.zoomLabel"
              @click="openLightbox(shot.screenshot, shot.alt, shot.label + ' — ' + shot.caption, true)"
            >
              <span class="phone-screen">
                <img
                  :src="withBase(shot.screenshot)"
                  :alt="shot.alt"
                  loading="lazy"
                  width="720"
                  height="1561"
                />
              </span>
            </button>
            <figcaption class="mobile-caption">
              <strong>{{ shot.label }}</strong>
              <span>{{ shot.caption }}</span>
            </figcaption>
          </figure>
        </div>

        <div class="mobile-highlights">
          <article v-for="item in content.mobileHighlights" :key="item.title" class="mobile-highlight-card">
            <div class="feature-icon" aria-hidden="true">
              <svg v-if="item.icon === 'backup'" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
                <path d="M12 16V8m0 0-3 3m3-3 3 3" />
                <path d="M20 16.5A4.5 4.5 0 0 0 17.5 8h-.7A6 6 0 1 0 5 14.5" />
              </svg>
              <svg v-else-if="item.icon === 'offline'" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
                <path d="M12 4v11m0 0-4-4m4 4 4-4" />
                <path d="M4 19h16" />
              </svg>
              <svg v-else viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
                <path d="m12 3 1.9 5.1L19 10l-5.1 1.9L12 17l-1.9-5.1L5 10l5.1-1.9L12 3z" />
                <path d="M19 16v4m-2-2h4" />
              </svg>
            </div>
            <h3>{{ item.title }}</h3>
            <p>{{ item.text }}</p>
          </article>
        </div>
      </div>
    </section>

    <section class="landing-close">
      <div class="landing-inner closing-layout">
        <div>
          <h2>{{ content.closingTitle }}</h2>
          <p>{{ content.closingText }}</p>
        </div>
        <div class="closing-actions">
          <a
            class="landing-button"
            :href="withBase(prefix + '/download')"
            data-ph-event="cta_click"
            @click="trackCta(content.download, withBase(prefix + '/download'), 'closing')"
          >
            {{ content.download }} <span aria-hidden="true">↓</span>
          </a>
          <a
            :href="withBase(prefix + '/pricing')"
            data-ph-event="cta_click"
            @click="trackCta(content.pricing, withBase(prefix + '/pricing'), 'closing')"
          >
            {{ content.pricing }}
          </a>
          <a href="https://github.com/jerry-tao/fily/issues">{{ content.feedback }} <span aria-hidden="true">↗</span></a>
        </div>
      </div>
    </section>

    <Teleport to="body">
      <Transition name="lightbox-fade">
        <div
          v-if="lightbox"
          class="lightbox-backdrop"
          role="dialog"
          aria-modal="true"
          :aria-label="lightbox.alt"
          @click.self="closeLightbox"
        >
          <button type="button" class="lightbox-close" aria-label="Close" @click="closeLightbox">
            ✕
          </button>
          <div class="lightbox-content" :class="{ 'is-mobile': lightbox.isMobile }">
            <img :src="lightbox.src" :alt="lightbox.alt" />
            <p v-if="lightbox.caption" class="lightbox-caption">{{ lightbox.caption }}</p>
          </div>
        </div>
      </Transition>
    </Teleport>
  </main>
</template>

<style scoped>
.landing {
  --landing-forest: #0e2820;
  --landing-mint: #cff1b9;
  --landing-surface: #f2f6f0;
  --landing-line: #d4e0d6;
}

:global(.dark .landing) {
  --landing-surface: #18231e;
  --landing-line: #2d4037;
}

.landing-inner {
  width: min(100% - 64px, 1248px);
  margin-inline: auto;
}

/* ── Hero ─────────────────────────────────────────────────────────── */
.landing-hero {
  color: #f2faf1;
  background:
    radial-gradient(ellipse 60% 55% at 78% 28%, rgba(44, 122, 90, 0.42) 0%, transparent 65%),
    radial-gradient(ellipse 40% 45% at 15% 85%, rgba(28, 84, 62, 0.35) 0%, transparent 70%),
    var(--landing-forest);
  overflow: hidden;
}

.hero-layout {
  display: grid;
  grid-template-columns: minmax(0, 0.86fr) minmax(0, 1.14fr);
  align-items: center;
  gap: clamp(28px, 4.5vw, 64px);
  padding-block: clamp(46px, 6vw, 84px);
}

.hero-copy h1 {
  font-size: clamp(2.35rem, 4.1vw, 3.65rem);
  font-weight: 700;
  line-height: 1.07;
  letter-spacing: -0.04em;
}

.hero-copy h1 span {
  display: block;
}

.hero-copy p {
  max-width: 44ch;
  margin-top: 20px;
  color: #c5dbce;
  font-size: 1.0625rem;
  line-height: 1.7;
}

.hero-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 12px 22px;
  margin-top: 28px;
}

.landing-button {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 10px;
  min-height: 46px;
  padding: 10px 20px;
  border-radius: 10px;
  background: var(--landing-mint);
  color: #102b21;
  font-weight: 700;
  white-space: nowrap;
  transition: background 0.18s ease, transform 0.18s ease;
}

.landing-button:hover {
  background: #e2f7d4;
  transform: translateY(-1px);
}

.hero-guide {
  color: #eef9f1;
  font-weight: 600;
}

.hero-guide:hover,
.preview-caption a:hover,
.mobile-cta-link:hover,
.storage-copy a:hover,
.closing-actions > a:not(.landing-button):hover {
  text-decoration: underline;
  text-underline-offset: 4px;
}

.hero-copy .platforms {
  margin-top: 18px;
  color: #9ab9a8;
  font-size: 0.8125rem;
  letter-spacing: 0.01em;
}

/* ── Redesigned Desktop Window Showcase ───────────────────────────── */
.product-showcase {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.preview-tabs-wrap {
  display: flex;
  justify-content: center;
}

.preview-tabs {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  padding: 4px;
  border-radius: 999px;
  background: rgba(255, 255, 255, 0.07);
  border: 1px solid rgba(255, 255, 255, 0.12);
  backdrop-filter: blur(12px);
  -webkit-backdrop-filter: blur(12px);
  max-width: 100%;
  overflow-x: auto;
  scrollbar-width: none;
}

.preview-tabs::-webkit-scrollbar {
  display: none;
}

.preview-tabs button {
  padding: 7px 15px;
  border-radius: 999px;
  color: rgba(226, 242, 232, 0.78);
  font-size: 0.84rem;
  font-weight: 560;
  line-height: 1.2;
  white-space: nowrap;
  transition: background 0.18s ease, color 0.18s ease, box-shadow 0.18s ease;
}

.preview-tabs button:hover {
  color: #ffffff;
  background: rgba(255, 255, 255, 0.08);
}

.preview-tabs button[aria-selected="true"] {
  background: #ffffff;
  color: #0e2820;
  font-weight: 650;
  box-shadow: 0 2px 10px rgba(0, 0, 0, 0.22);
}

.window-frame {
  border-radius: 16px;
  overflow: hidden;
  border: 1px solid rgba(255, 255, 255, 0.15);
  background: #0d211b;
  box-shadow:
    0 32px 72px -18px rgba(3, 15, 10, 0.72),
    0 0 0 1px rgba(255, 255, 255, 0.05) inset;
}

.window-bar {
  display: grid;
  grid-template-columns: 56px 1fr 56px;
  align-items: center;
  height: 36px;
  padding: 0 14px;
  background: rgba(16, 37, 30, 0.94);
  border-bottom: 1px solid rgba(255, 255, 255, 0.08);
}

.window-dots {
  display: flex;
  align-items: center;
  gap: 6px;
}

.dot {
  width: 10px;
  height: 10px;
  border-radius: 50%;
  opacity: 0.82;
}

.dot-red {
  background: #ff5f57;
}

.dot-yellow {
  background: #febc2e;
}

.dot-green {
  background: #28c840;
}

.window-address {
  justify-self: center;
  padding: 2px 12px;
  border-radius: 6px;
  background: rgba(255, 255, 255, 0.06);
  color: rgba(210, 232, 220, 0.72);
  font-family: var(--vp-font-family-mono);
  font-size: 0.72rem;
  letter-spacing: 0.01em;
}

.window-viewport {
  position: relative;
  aspect-ratio: 1440 / 1056;
  background: #f4f6f3;
}

.viewport-slide {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  padding: 0;
  border: 0;
  background: transparent;
  cursor: zoom-in;
  opacity: 0;
  pointer-events: none;
  transform: scale(1.008);
  transition: opacity 0.24s ease, transform 0.24s ease;
}

.viewport-slide.is-active {
  opacity: 1;
  pointer-events: auto;
  transform: scale(1);
}

.viewport-slide img {
  display: block;
  width: 100%;
  height: 100%;
  object-fit: cover;
}

.zoom-hint {
  position: absolute;
  right: 12px;
  bottom: 12px;
  padding: 5px 10px;
  border-radius: 999px;
  background: rgba(12, 32, 25, 0.78);
  color: #edf7f0;
  font-size: 0.74rem;
  font-weight: 560;
  backdrop-filter: blur(8px);
  opacity: 0;
  transform: translateY(4px);
  transition: opacity 0.18s ease, transform 0.18s ease;
}

.viewport-slide:hover .zoom-hint,
.viewport-slide:focus-visible .zoom-hint {
  opacity: 1;
  transform: translateY(0);
}

.preview-caption {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 16px;
  padding-inline: 4px;
  color: rgba(208, 229, 217, 0.88);
  font-size: 0.88rem;
  line-height: 1.55;
}

.preview-caption p {
  margin: 0;
}

.preview-caption a {
  flex-shrink: 0;
  color: var(--landing-mint);
  font-weight: 600;
}

/* ── Enrichment (Metadata Scraping) Section ───────────────────────── */
.enrichment-band {
  background: var(--landing-surface);
  border-top: 1px solid var(--landing-line);
  border-bottom: 1px solid var(--landing-line);
}

.enrichment-section {
  display: grid;
  grid-template-columns: minmax(0, 0.92fr) minmax(0, 1.08fr);
  align-items: center;
  gap: clamp(28px, 5.5vw, 84px);
  padding-block: clamp(52px, 6.5vw, 92px);
}

.enrichment-copy h2 {
  font-size: clamp(1.9rem, 3.1vw, 2.85rem);
  font-weight: 700;
  line-height: 1.12;
  letter-spacing: -0.035em;
  text-wrap: balance;
}

.enrichment-copy p {
  max-width: 50ch;
  margin-top: 16px;
  color: var(--vp-c-text-2);
  font-size: 1rem;
  line-height: 1.7;
}

.enrichment-copy a {
  display: inline-block;
  margin-top: 18px;
  color: var(--vp-c-brand-1);
  font-weight: 650;
}

.enrichment-copy a:hover {
  text-decoration: underline;
  text-underline-offset: 4px;
}

.enrichment-cards {
  display: grid;
  gap: 14px;
}

.feature-card {
  display: flex;
  align-items: flex-start;
  gap: 16px;
  padding: 18px 20px;
  border-radius: 14px;
  border: 1px solid var(--landing-line);
  background: var(--vp-c-bg);
  transition: border-color 0.18s ease, transform 0.18s ease;
}

.feature-card:hover {
  border-color: var(--vp-c-brand-1);
  transform: translateY(-1px);
}

.feature-card h3 {
  font-size: 1rem;
  font-weight: 670;
  line-height: 1.3;
  color: var(--vp-c-text-1);
}

.feature-card p {
  margin-top: 5px;
  font-size: 0.88rem;
  line-height: 1.58;
  color: var(--vp-c-text-2);
}

.feature-icon {
  flex-shrink: 0;
  width: 38px;
  height: 38px;
  border-radius: 10px;
  background: var(--vp-c-brand-soft);
  color: var(--vp-c-brand-1);
  display: inline-flex;
  align-items: center;
  justify-content: center;
}

.feature-icon svg {
  width: 20px;
  height: 20px;
}

/* ── Mobile Showcase Section ──────────────────────────────────────── */
.mobile-section {
  padding-block: clamp(56px, 7vw, 96px);
  background: var(--vp-c-bg);
}

.mobile-header {
  display: flex;
  align-items: flex-end;
  justify-content: space-between;
  gap: 24px;
  margin-bottom: clamp(32px, 4.5vw, 52px);
}

.section-eyebrow {
  display: inline-block;
  padding: 4px 10px;
  margin-bottom: 12px;
  border-radius: 999px;
  background: var(--vp-c-brand-soft);
  color: var(--vp-c-brand-1);
  font-size: 0.76rem;
  font-weight: 650;
  letter-spacing: 0.03em;
}

.mobile-header h2 {
  font-size: clamp(1.9rem, 3.1vw, 2.85rem);
  font-weight: 700;
  line-height: 1.12;
  letter-spacing: -0.035em;
  text-wrap: balance;
}

.mobile-header p {
  max-width: 56ch;
  margin-top: 12px;
  color: var(--vp-c-text-2);
  font-size: 1rem;
  line-height: 1.65;
}

.mobile-cta-link {
  flex-shrink: 0;
  color: var(--vp-c-brand-1);
  font-weight: 650;
  font-size: 0.94rem;
}

.mobile-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: clamp(18px, 2.4vw, 32px);
  align-items: start;
}

.mobile-card {
  margin: 0;
  display: flex;
  flex-direction: column;
  align-items: center;
  text-align: center;
}

.mobile-card.is-offset {
  margin-top: 26px;
}

.phone-frame {
  display: block;
  width: 100%;
  max-width: 248px;
  padding: 9px;
  border-radius: 36px;
  border: 1px solid rgba(255, 255, 255, 0.14);
  background: linear-gradient(155deg, #2b3833 0%, #111815 100%);
  box-shadow:
    0 24px 48px -14px rgba(10, 32, 24, 0.28),
    0 2px 6px rgba(0, 0, 0, 0.14);
  cursor: zoom-in;
  transition: transform 0.26s cubic-bezier(0.2, 0.8, 0.2, 1), box-shadow 0.26s ease;
}

:global(.dark) .phone-frame {
  box-shadow:
    0 28px 54px -14px rgba(0, 0, 0, 0.65),
    0 0 0 1px rgba(255, 255, 255, 0.08);
}

.phone-frame:hover {
  transform: translateY(-6px);
  box-shadow:
    0 32px 60px -14px rgba(10, 32, 24, 0.36),
    0 4px 12px rgba(0, 0, 0, 0.16);
}

.phone-screen {
  display: block;
  border-radius: 27px;
  overflow: hidden;
  aspect-ratio: 720 / 1561;
  background: #ffffff;
}

.phone-screen img {
  display: block;
  width: 100%;
  height: 100%;
  object-fit: cover;
}

.mobile-caption {
  margin-top: 16px;
  display: flex;
  flex-direction: column;
  gap: 4px;
  max-width: 24ch;
}

.mobile-caption strong {
  font-size: 0.96rem;
  font-weight: 660;
  color: var(--vp-c-text-1);
}

.mobile-caption span {
  font-size: 0.84rem;
  line-height: 1.48;
  color: var(--vp-c-text-2);
}

.mobile-highlights {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 18px;
  margin-top: clamp(36px, 5vw, 56px);
}

.mobile-highlight-card {
  padding: 22px 22px 24px;
  border-radius: 16px;
  border: 1px solid var(--landing-line);
  background: var(--landing-surface);
  transition: border-color 0.18s ease, transform 0.18s ease;
}

.mobile-highlight-card:hover {
  border-color: var(--vp-c-brand-1);
  transform: translateY(-2px);
}

.mobile-highlight-card h3 {
  margin-top: 14px;
  font-size: 1.02rem;
  font-weight: 680;
  color: var(--vp-c-text-1);
}

.mobile-highlight-card p {
  margin-top: 7px;
  font-size: 0.88rem;
  line-height: 1.62;
  color: var(--vp-c-text-2);
}

/* ── Storage & Backup Section ─────────────────────────────────────── */
.storage-section,
.closing-layout {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 0.88fr);
  align-items: center;
  gap: clamp(28px, 6vw, 96px);
  padding-block: clamp(48px, 6.5vw, 88px);
}

.storage-section h2,
.closing-layout h2 {
  font-size: clamp(2rem, 3.25vw, 3rem);
  font-weight: 690;
  line-height: 1.12;
  letter-spacing: -0.04em;
  text-wrap: balance;
}

.storage-copy p,
.closing-layout p {
  max-width: 54ch;
  margin-top: 16px;
  color: var(--vp-c-text-2);
  line-height: 1.7;
}

.storage-copy a {
  display: inline-block;
  margin-top: 16px;
  color: var(--vp-c-brand-1);
  font-weight: 650;
}

.backup-example {
  padding: clamp(20px, 2.6vw, 28px);
  border: 1px solid var(--landing-line);
  border-radius: 18px;
  background: var(--landing-surface);
}

.backup-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding-bottom: 14px;
  margin-bottom: 18px;
  border-bottom: 1px solid var(--landing-line);
}

.backup-header h3 {
  margin: 0;
  font-size: 0.98rem;
  font-weight: 700;
}

.backup-live-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: var(--vp-c-brand-2);
  box-shadow: 0 0 0 0 rgba(33, 149, 98, 0.5);
  animation: fily-pulse 2.2s infinite;
}

@keyframes fily-pulse {
  0% {
    box-shadow: 0 0 0 0 rgba(33, 149, 98, 0.55);
  }
  70% {
    box-shadow: 0 0 0 8px rgba(33, 149, 98, 0);
  }
  100% {
    box-shadow: 0 0 0 0 rgba(33, 149, 98, 0);
  }
}

.flow-diagram {
  display: flex;
  flex-direction: column;
  gap: 18px;
}

.flow-group {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 88px minmax(0, 1.18fr);
  align-items: center;
}

.flow-group.is-local {
  padding-top: 16px;
  border-top: 1px dashed var(--landing-line);
}

.flow-targets {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.flow-node {
  display: inline-flex;
  align-items: center;
  gap: 9px;
  min-width: 0;
  padding: 9px 12px;
  border-radius: 10px;
  border: 1px solid var(--landing-line);
  background: var(--vp-c-bg);
  font-size: 0.84rem;
  font-weight: 600;
  color: var(--vp-c-text-1);
  box-shadow: 0 2px 8px rgba(10, 32, 24, 0.04);
}

.flow-group.is-active .flow-source {
  border-color: rgba(33, 149, 98, 0.45);
}

.flow-target.is-encrypted {
  border-color: rgba(33, 149, 98, 0.35);
}

.flow-group.is-local .flow-node {
  opacity: 0.78;
  box-shadow: none;
}

.node-icon {
  flex-shrink: 0;
  width: 24px;
  height: 24px;
  border-radius: 7px;
  background: var(--vp-c-brand-soft);
  color: var(--vp-c-brand-1);
  display: inline-flex;
  align-items: center;
  justify-content: center;
}

.flow-group.is-local .node-icon {
  background: var(--vp-c-default-soft);
  color: var(--vp-c-text-2);
}

.node-icon svg {
  width: 14px;
  height: 14px;
}

.node-label {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.flow-wires {
  width: 100%;
  height: 92px;
  overflow: visible;
}

.flow-wires.is-single {
  height: 36px;
}

.wire-track {
  stroke: var(--landing-line);
  stroke-width: 1.75;
}

.wire-track.is-muted {
  stroke-dasharray: 4 4;
}

.wire-stream {
  stroke-width: 2;
  stroke-dasharray: 6 10;
  stroke-linecap: round;
  animation: fily-dash-flow 1.4s linear infinite;
}

.wire-stream-delay {
  animation-delay: -0.7s;
}

@keyframes fily-dash-flow {
  from {
    stroke-dashoffset: 32;
  }
  to {
    stroke-dashoffset: 0;
  }
}

.wire-packet {
  fill: #219562;
}

:global(.dark) .wire-packet {
  fill: #89dba3;
}

@media (prefers-reduced-motion: reduce) {
  .backup-live-dot,
  .wire-stream {
    animation: none;
  }
  .wire-packet {
    display: none;
  }
}

/* ── Closing CTA ──────────────────────────────────────────────────── */
.landing-close {
  border-top: 1px solid var(--landing-line);
  background: var(--landing-surface);
}

.closing-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 12px 18px;
}

.closing-actions .landing-button {
  background: #1b523e;
  color: #fff;
}

.closing-actions .landing-button:hover {
  background: #246b50;
}

.closing-actions > a:not(.landing-button) {
  color: var(--vp-c-brand-1);
  font-size: 0.875rem;
  font-weight: 650;
}

/* ── Focus ────────────────────────────────────────────────────────── */
.landing :is(a, button):focus-visible {
  outline: 2px solid currentColor;
  outline-offset: 4px;
}

.landing-hero :is(a, button):focus-visible {
  outline-color: var(--landing-mint);
}

/* ── Lightbox Modal ───────────────────────────────────────────────── */
.lightbox-backdrop {
  position: fixed;
  inset: 0;
  z-index: 200;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 24px;
  background: rgba(7, 20, 15, 0.86);
  backdrop-filter: blur(12px);
  -webkit-backdrop-filter: blur(12px);
}

.lightbox-close {
  position: fixed;
  top: 20px;
  right: 22px;
  width: 40px;
  height: 40px;
  border-radius: 999px;
  border: 1px solid rgba(255, 255, 255, 0.2);
  background: rgba(16, 40, 31, 0.85);
  color: #f2faf1;
  font-size: 1rem;
  cursor: pointer;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  transition: background 0.16s ease;
}

.lightbox-close:hover {
  background: rgba(34, 78, 61, 0.95);
}

.lightbox-content {
  max-width: min(92vw, 1180px);
  max-height: 90vh;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 14px;
}

.lightbox-content img {
  max-width: 100%;
  max-height: calc(90vh - 48px);
  border-radius: 14px;
  box-shadow: 0 30px 90px rgba(0, 0, 0, 0.6);
  object-fit: contain;
}

.lightbox-content.is-mobile img {
  max-height: calc(88vh - 48px);
  border-radius: 28px;
}

.lightbox-caption {
  margin: 0;
  color: rgba(230, 244, 235, 0.9);
  font-size: 0.9rem;
  text-align: center;
}

.lightbox-fade-enter-active,
.lightbox-fade-leave-active {
  transition: opacity 0.18s ease;
}

.lightbox-fade-enter-from,
.lightbox-fade-leave-to {
  opacity: 0;
}

/* ── Responsive ───────────────────────────────────────────────────── */
@media (max-width: 959px) {
  .hero-layout {
    grid-template-columns: minmax(0, 1fr);
    gap: 32px;
  }

  .hero-copy h1 {
    max-width: 19ch;
  }

  .hero-copy p {
    max-width: 50ch;
  }

  .product-showcase {
    width: min(100%, 760px);
  }

  .enrichment-section {
    grid-template-columns: minmax(0, 1fr);
  }

  .mobile-header {
    flex-direction: column;
    align-items: flex-start;
  }

  .mobile-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 28px 20px;
  }

  .mobile-card.is-offset {
    margin-top: 0;
  }

  .mobile-highlights {
    grid-template-columns: minmax(0, 1fr);
  }
}

@media (max-width: 639px) {
  .landing-inner {
    width: calc(100% - 36px);
  }

  .storage-section,
  .closing-layout {
    grid-template-columns: minmax(0, 1fr);
  }

  .hero-layout {
    padding-block: 36px 46px;
  }

  .hero-copy p {
    font-size: 1rem;
  }

  .preview-tabs button {
    padding: 6px 12px;
    font-size: 0.8rem;
  }

  .window-bar {
    height: 30px;
    padding: 0 10px;
  }

  .dot {
    width: 8px;
    height: 8px;
  }

  .window-address {
    font-size: 0.68rem;
  }

  .mobile-grid {
    display: flex;
    overflow-x: auto;
    scroll-snap-type: x mandatory;
    gap: 18px;
    padding-bottom: 8px;
    margin-inline: -18px;
    padding-inline: 18px;
    scrollbar-width: none;
  }

  .mobile-grid::-webkit-scrollbar {
    display: none;
  }

  .mobile-card {
    flex: 0 0 72%;
    scroll-snap-align: center;
  }

  .phone-frame {
    border-radius: 32px;
    padding: 8px;
  }

  .phone-screen {
    border-radius: 24px;
  }

  .flow-group {
    grid-template-columns: minmax(0, 1fr) 44px minmax(0, 1.15fr);
  }

  .flow-node {
    padding: 7px 9px;
    gap: 6px;
    font-size: 0.76rem;
  }

  .node-icon {
    width: 20px;
    height: 20px;
  }
}
</style>
