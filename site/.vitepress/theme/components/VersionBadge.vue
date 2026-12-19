<script setup lang="ts">
import { computed } from 'vue'

declare const __FILY_VERSION__: string

const props = withDefaults(defineProps<{ locale?: 'zh' | 'en' }>(), {
  locale: 'zh',
})

const version = computed(() => (typeof __FILY_VERSION__ === 'string' ? __FILY_VERSION__ : ''))
const releaseUrl = computed(() =>
  version.value
    ? `https://github.com/jerry-tao/fily/releases/tag/v${version.value}`
    : 'https://github.com/jerry-tao/fily/releases',
)
</script>

<template>
  <a v-if="version" class="fily-ver-badge" :href="releaseUrl" target="_blank" rel="noopener">
    <span class="fily-ver-dot" />
    <span>{{ props.locale === 'zh' ? '当前最新版本' : 'Latest version' }}</span>
    <strong>v{{ version }}</strong>
  </a>
</template>

<style scoped>
.fily-ver-badge {
  display: inline-flex;
  align-items: center;
  gap: 0.45rem;
  margin: 0.5rem 0 0.75rem;
  padding: 0.32rem 0.75rem;
  border-radius: 999px;
  border: 1px solid var(--vp-c-divider);
  background: var(--vp-c-brand-soft);
  color: var(--vp-c-brand-1) !important;
  font-size: 0.85rem;
  text-decoration: none;
  transition: border-color 0.2s ease, transform 0.2s ease;
}

.fily-ver-badge:hover {
  border-color: var(--vp-c-brand-1);
  transform: translateY(-1px);
}

.fily-ver-dot {
  width: 0.5rem;
  height: 0.5rem;
  border-radius: 999px;
  background: var(--vp-c-brand-1);
}
</style>
