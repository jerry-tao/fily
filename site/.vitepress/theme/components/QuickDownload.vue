<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { captureEvent } from '../analytics'

declare const __FILY_VERSION__: string

const props = withDefaults(defineProps<{ locale?: 'zh' | 'en' }>(), {
  locale: 'zh',
})

type OS = 'windows' | 'macos' | 'linux' | 'android' | 'unknown'
const detectedOS = ref<OS>('unknown')

onMounted(() => {
  const ua = navigator.userAgent.toLowerCase()
  const platform = (navigator.platform || '').toLowerCase()
  if (ua.includes('android')) {
    detectedOS.value = 'android'
  } else if (ua.includes('win') || platform.includes('win')) {
    detectedOS.value = 'windows'
  } else if (ua.includes('mac') || platform.includes('mac')) {
    detectedOS.value = 'macos'
  } else if (ua.includes('linux') || platform.includes('linux')) {
    detectedOS.value = 'linux'
  }
})

const items = [
  {
    os: 'windows' as OS,
    title: 'Windows x64',
    file: 'Fily-Windows-x64-Setup.exe',
    url: 'https://github.com/jerry-tao/fily/releases/latest/download/Fily-Windows-x64-Setup.exe',
    desc: {
      zh: '运行安装程序，安装后从开始菜单启动。',
      en: 'Run the installer, then open Fily from the Start menu.',
    },
    cta: { zh: '下载 .exe', en: 'Download .exe' },
  },
  {
    os: 'macos' as OS,
    title: 'macOS (Apple Silicon)',
    file: 'Fily-macOS-arm64.dmg',
    url: 'https://github.com/jerry-tao/fily/releases/latest/download/Fily-macOS-arm64.dmg',
    desc: {
      zh: '打开磁盘映像，将 Fily.app 拖入「应用程序」后启动。',
      en: 'Open the disk image and drag Fily.app to Applications.',
    },
    cta: { zh: '下载 .dmg', en: 'Download .dmg' },
  },
  {
    os: 'linux' as OS,
    title: 'Linux x64',
    file: 'Fily-Linux-x64.tar.gz',
    url: 'https://github.com/jerry-tao/fily/releases/latest/download/Fily-Linux-x64.tar.gz',
    desc: {
      zh: '免安装便携包，推荐搭配安装脚本使用。',
      en: 'Portable archive, best installed with the install script.',
    },
    cta: { zh: '下载 .tar.gz', en: 'Download .tar.gz' },
  },
  {
    os: 'android' as OS,
    title: 'Android',
    file: 'Fily-latest-arm64.apk',
    url: 'https://dl-fily.jerry-tao.com/mobile/android/Fily-latest-arm64.apk',
    desc: {
      zh: '移动端应用（ARM64），下载 APK 后直接安装即可。',
      en: 'Mobile app (ARM64). Download the APK and install directly.',
    },
    cta: { zh: '下载 .apk', en: 'Download .apk' },
  },
]

function trackDownload(item: (typeof items)[number]) {
  captureEvent('download_click', {
    os: item.os,
    detected_os: detectedOS.value,
    is_recommended: detectedOS.value === item.os,
    file: item.file,
    version: typeof __FILY_VERSION__ === 'string' ? __FILY_VERSION__ : '',
    locale: props.locale,
  })
}
</script>

<template>
  <div class="fily-dl-grid">
    <div
      v-for="item in items"
      :key="item.os"
      class="fily-dl-card"
      :class="{ 'is-recommended': detectedOS === item.os }"
    >
      <div class="fily-dl-head">
        <strong>{{ item.title }}</strong>
        <span v-if="detectedOS === item.os" class="fily-dl-badge">
          {{ props.locale === 'zh' ? '当前系统' : 'Your OS' }}
        </span>
      </div>
      <p class="fily-dl-desc">{{ item.desc[props.locale] }}</p>
      <code class="fily-dl-file">{{ item.file }}</code>
      <a
        class="fily-dl-btn"
        :href="item.url"
        target="_blank"
        rel="noopener"
        data-ph-event="download_click"
        @click="trackDownload(item)"
      >
        {{ item.cta[props.locale] }}
      </a>
    </div>
  </div>
</template>

<style scoped>
.fily-dl-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
  gap: 1rem;
  margin: 1.25rem 0;
}

.fily-dl-card {
  display: flex;
  flex-direction: column;
  gap: 0.65rem;
  padding: 1.15rem;
  border-radius: 12px;
  border: 1px solid var(--vp-c-divider);
  background: var(--vp-c-bg-soft);
  transition: border-color 0.2s ease, transform 0.2s ease;
}

.fily-dl-card:hover {
  border-color: var(--vp-c-brand-1);
  transform: translateY(-1px);
}

.fily-dl-card.is-recommended {
  border-color: var(--vp-c-brand-1);
  box-shadow: 0 0 0 1px var(--vp-c-brand-soft);
}

.fily-dl-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 0.5rem;
  font-size: 1rem;
}

.fily-dl-badge {
  font-size: 0.72rem;
  font-weight: 600;
  padding: 0.12rem 0.5rem;
  border-radius: 999px;
  color: var(--vp-c-brand-1);
  background: var(--vp-c-brand-soft);
}

.fily-dl-desc {
  margin: 0;
  font-size: 0.88rem;
  line-height: 1.5;
  color: var(--vp-c-text-2);
  flex: 1;
}

.fily-dl-file {
  font-size: 0.75rem;
  word-break: break-all;
}

.fily-dl-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  padding: 0.5rem 0.9rem;
  border-radius: 8px;
  font-size: 0.9rem;
  font-weight: 600;
  text-decoration: none;
  color: #fff !important;
  background: var(--vp-c-brand-1);
  transition: background 0.2s ease;
}

.dark .fily-dl-btn {
  color: #093f34 !important;
}

.fily-dl-btn:hover {
  background: var(--vp-c-brand-2);
}
</style>
