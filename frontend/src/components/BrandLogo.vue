<template>
  <div class="brand-logo" aria-label="AI Bot Hub">
    <span class="brand-mark" :style="{ width: `${size}px`, height: `${size}px` }">
      <svg class="brand-svg" :width="size" :height="size" viewBox="0 0 64 64" fill="none" role="img" aria-label="AI Bot Hub Logo">
        <defs>
          <linearGradient :id="`${uid}-bg`" x1="6" y1="4" x2="58" y2="60" gradientUnits="userSpaceOnUse">
            <stop offset="0%" stop-color="#11264f" />
            <stop offset="55%" stop-color="#081228" />
            <stop offset="100%" stop-color="#040814" />
          </linearGradient>
          <linearGradient :id="`${uid}-neon`" x1="8" y1="8" x2="56" y2="56" gradientUnits="userSpaceOnUse">
            <stop offset="0%" stop-color="#38bdf8" />
            <stop offset="55%" stop-color="#60a5fa" />
            <stop offset="100%" stop-color="#818cf8" />
          </linearGradient>
          <linearGradient :id="`${uid}-eye`" x1="24" y1="28" x2="40" y2="39" gradientUnits="userSpaceOnUse">
            <stop offset="0%" stop-color="#7dd3fc" />
            <stop offset="100%" stop-color="#38bdf8" />
          </linearGradient>
        </defs>
        <rect x="2" y="2" width="60" height="60" rx="15" :fill="`url(#${uid}-bg)`" :stroke="`url(#${uid}-neon)`" stroke-width="2" />
        <circle cx="32" cy="34" r="22" :stroke="`url(#${uid}-neon)`" stroke-opacity="0.22" stroke-width="1.2" stroke-dasharray="8 5" />
        <line x1="32" y1="19" x2="32" y2="11.5" stroke="#38bdf8" stroke-width="2.6" stroke-linecap="round" />
        <circle cx="32" cy="10" r="6" fill="#38bdf8" fill-opacity="0.24" />
        <circle cx="32" cy="10" r="3.4" fill="#7dd3fc" />
        <rect x="8" y="29" width="4.5" height="12" rx="2.25" fill="#38bdf8" />
        <rect x="51.5" y="29" width="4.5" height="12" rx="2.25" fill="#818cf8" />
        <rect x="14" y="19" width="36" height="30" rx="11" fill="#071022" :stroke="`url(#${uid}-neon)`" stroke-width="2.6" />
        <rect x="19.5" y="24.5" width="25" height="19" rx="6.5" fill="#030712" stroke="rgba(56,189,248,0.22)" stroke-width="1" />
        <rect x="24" y="29.5" width="5" height="9" rx="2.5" :fill="`url(#${uid}-eye)`" />
        <rect x="35" y="29.5" width="5" height="9" rx="2.5" :fill="`url(#${uid}-eye)`" />
        <circle cx="26.5" cy="32" r="1.1" fill="#e0f2fe" />
        <circle cx="37.5" cy="32" r="1.1" fill="#e0f2fe" />
        <rect x="25" y="52.5" width="14" height="2.6" rx="1.3" :fill="`url(#${uid}-neon)`" fill-opacity="0.85" />
      </svg>
    </span>
    <span v-if="!iconOnly" class="brand-text">AI Bot Hub<small v-if="subtitle">{{ subtitle }}</small></span>
  </div>
</template>

<script setup lang="ts">
import { useId } from 'vue'

withDefaults(defineProps<{
  subtitle?: string
  size?: number
  iconOnly?: boolean
}>(), {
  subtitle: '',
  size: 32,
  iconOnly: false,
})

const uid = useId()
</script>

<style scoped>
.brand-mark {
  display: inline-grid;
  place-items: center;
  flex: none;
  border-radius: 9px;
  filter: drop-shadow(0 0 10px rgba(56, 189, 248, 0.28));
  transition: filter 0.2s ease, transform 0.2s ease;
}
.brand-logo:hover .brand-mark {
  filter: drop-shadow(0 0 14px rgba(56, 189, 248, 0.48));
}
.brand-svg {
  display: block;
}
</style>
