<template>
  <div class="subject-profile-section">
    <div class="rel-grid" :class="{ compact }">
      <div class="rel-meter">
        <div class="rel-label"><span>熟悉度</span><strong>{{ Math.round(subject.familiarity) }}</strong></div>
        <el-progress :percentage="Math.round(subject.familiarity)" :show-text="false" :stroke-width="compact ? 5 : 6" />
      </div>
      <div class="rel-meter">
        <div class="rel-label"><span>亲近度</span><strong>{{ Math.round(subject.affinity) }}</strong></div>
        <el-progress :percentage="Math.round(subject.affinity)" :show-text="false" :stroke-width="compact ? 5 : 6" status="success" />
      </div>
      <div class="rel-meter">
        <div class="rel-label"><span>信任度</span><strong>{{ Math.round(subject.trust) }}</strong></div>
        <el-progress :percentage="Math.round(subject.trust)" :show-text="false" :stroke-width="compact ? 5 : 6" status="warning" />
      </div>
    </div>

    <div :class="compact ? 'links-chips' : 'links-strip'">
      <span v-if="!compact" class="links-title">已关联身份（{{ subject.links.length }}）：</span>
      <div class="links-chips">
        <span
          v-for="l in subject.links"
          :key="l.id"
          class="link-chip"
          :class="{ isUnion: l.identityType === 'qq_union_id' }"
        >
          <strong>{{ l.botName }}</strong>
          <span>{{ linkTypeText[l.identityType] || l.identityType }}</span>
          <span v-if="l.conversationName">· {{ l.conversationName }}</span>
          <code>{{ l.identityValue.slice(0, compact ? 10 : 12) }}</code>
          <button
            v-if="subject.links.length > 1"
            type="button"
            class="unlink-btn"
            title="拆分为独立人物"
            @click="$emit('unlink', l.id)"
          >
            拆分
          </button>
        </span>
      </div>
    </div>

    <div class="profile-tabs-bar">
      <el-segmented
        :model-value="profileTab"
        size="small"
        :options="[{ label: '人格画像', value: 'persona' }, { label: '文字档案', value: 'text' }]"
        @update:model-value="(v: string | number | boolean) => $emit('update:profileTab', v as 'persona' | 'text')"
      />
      <span class="spacer" />
      <el-button
        v-if="profileTab === 'text'"
        size="small"
        type="primary"
        :disabled="profileDraft === profileSaved"
        :loading="profileSaving"
        @click="$emit('saveProfile')"
      >
        保存档案
      </el-button>
    </div>

    <div :class="compact ? 'inspector-persona' : 'profile-scroll'">
      <PersonaCard v-if="profileTab === 'persona'" :persona="subject.persona" />
      <div v-else class="profile-text">
        <p class="muted">
          {{ compact ? `约 ${profileTokens} / 2000 token` : `慢通道反思后自动整合，回复时作为底层认知。约 ${profileTokens} / 2000 token` }}
        </p>
        <div class="token-meter" :class="{ over: profileTokens > 2000 }">
          <i :style="{ transform: `scaleX(${Math.min(1, profileTokens / 2000)})` }" />
        </div>
        <el-input
          :model-value="profileDraft"
          type="textarea"
          :autosize="compact ? { minRows: 4, maxRows: 10 } : { minRows: 5, maxRows: 12 }"
          placeholder="还没有档案。互动几轮后会自动反思总结，也可以直接编辑。"
          @update:model-value="(v: string) => $emit('update:profileDraft', v)"
        />
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import PersonaCard from './PersonaCard.vue'
import { linkTypeText } from './constants'
import type { SubjectSummary } from '@/types/agent'

defineProps<{
  subject: SubjectSummary
  compact?: boolean
  profileTab: 'persona' | 'text'
  profileDraft: string
  profileSaved: string
  profileSaving: boolean
  profileTokens: number
}>()

defineEmits<{
  (e: 'update:profileTab', value: 'persona' | 'text'): void
  (e: 'update:profileDraft', value: string): void
  (e: 'saveProfile'): void
  (e: 'unlink', linkId: string): void
}>()
</script>

<style scoped>
.subject-profile-section { display: flex; flex-direction: column; gap: 12px; }
.rel-grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 12px; padding: 10px 12px; border-radius: var(--radius-sm); background: var(--surface-2); }
.rel-grid.compact { padding: 8px 10px; gap: 10px; }
.rel-label { display: flex; justify-content: space-between; font-size: 12px; margin-bottom: 4px; color: var(--text-2); }
.links-strip { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; font-size: 12px; }
.links-title { color: var(--muted); flex: none; }
.links-chips { display: flex; flex-wrap: wrap; gap: 6px; font-size: 12px; }
.link-chip { display: inline-flex; align-items: center; gap: 6px; padding: 3px 8px; border: 1px solid var(--line); border-radius: var(--radius-xs); background: var(--surface-2); }
.link-chip.isUnion { border-color: var(--success); }
.link-chip code { font-family: var(--font-mono); color: var(--muted); font-size: 11px; }
.unlink-btn { border: 0; background: none; color: var(--danger); cursor: pointer; font-size: 11px; padding: 0 2px; }
.profile-tabs-bar { display: flex; align-items: center; gap: 10px; }
.profile-scroll { min-width: 0; }
.profile-text { display: flex; flex-direction: column; gap: 8px; }
.token-meter { position: relative; height: 4px; border-radius: 2px; background: var(--surface-3); overflow: hidden; }
.token-meter i { position: absolute; inset: 0; background: var(--primary); transform-origin: left; transition: transform .4s var(--ease); }
.token-meter.over i { background: var(--danger); }
@media (max-width: 1000px) {
  .rel-grid { grid-template-columns: 1fr; }
}
</style>
