<template>
  <div class="empty-state" :class="{ compact }">
    <div v-if="!compact" class="empty-icon" :class="`is-${mood}`" aria-hidden="true">
      <el-icon :size="24">
        <CircleCheck v-if="mood === 'happy'" />
        <WarningFilled v-else-if="mood === 'thinking'" />
        <Box v-else />
      </el-icon>
    </div>
    <strong>{{ title }}</strong>
    <p v-if="description">{{ description }}</p>
    <slot />
  </div>
</template>
<script setup lang="ts">
import { Box, CircleCheck, WarningFilled } from '@element-plus/icons-vue'
withDefaults(defineProps<{ title: string; description?: string; mood?: 'happy' | 'sleepy' | 'thinking'; compact?: boolean }>(), { mood: 'sleepy', compact: false })
</script>
<style scoped>
.empty-icon {
  display: grid;
  place-items: center;
  width: 48px;
  height: 48px;
  margin-bottom: 6px;
  border-radius: 14px;
  border: 1px solid var(--line-strong);
  background: radial-gradient(circle at 30% 25%, rgba(56, 189, 248, 0.16), rgba(15, 23, 42, 0.7));
  color: var(--primary-text);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.08);
}
.empty-icon.is-happy {
  border-color: rgba(52, 211, 153, 0.36);
  background: radial-gradient(circle at 30% 25%, rgba(52, 211, 153, 0.18), rgba(15, 23, 42, 0.7));
  color: var(--success);
}
.empty-icon.is-thinking {
  border-color: rgba(251, 191, 36, 0.36);
  background: radial-gradient(circle at 30% 25%, rgba(251, 191, 36, 0.16), rgba(15, 23, 42, 0.7));
  color: var(--warning);
}
</style>
