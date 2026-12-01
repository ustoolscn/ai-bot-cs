<template>
  <div :class="compact ? 'inspector-mem-box' : 'panel table-panel'">
    <div class="mem-table-head">
      <strong>{{ compact ? `长期记忆 (${memories.length})` : `跨会话长期记忆（${memories.length}）` }}</strong>
      <div class="mem-head-right">
        <el-button
          v-if="compact && selectedIds.length"
          size="small"
          type="danger"
          plain
          :loading="deleting"
          @click="$emit('bulkDelete')"
        >
          删 {{ selectedIds.length }} 条
        </el-button>
        <el-input
          :model-value="query"
          :placeholder="compact ? '筛选记忆' : '筛选记忆内容'"
          :prefix-icon="Search"
          clearable
          size="small"
          :style="{ width: compact ? '150px' : '220px' }"
          @update:model-value="(v: string) => $emit('update:query', v)"
          @change="$emit('search')"
        />
      </div>
    </div>

    <el-table
      row-key="id"
      :max-height="compact ? 260 : undefined"
      :height="compact ? undefined : '100%'"
      :size="compact ? 'small' : undefined"
      v-loading="loading"
      :data="memories"
      @selection-change="(rows: { id: string }[]) => $emit('selectionChange', rows)"
    >
      <template #empty>
        <EmptyState
          :compact="compact"
          mood="sleepy"
          title="还没有记忆条目"
          :description="compact ? '多聊几轮后会自动记下事实与偏好。' : '多聊几轮后，AI 会自动记下事实、偏好与共同经历。'"
        />
      </template>

      <el-table-column type="selection" reserve-selection :width="compact ? 36 : 44" />

      <el-table-column label="记忆内容" :min-width="compact ? 140 : 200">
        <template #default="{ row }">
          <div class="mem-cell">
            <span v-if="row.pinned" class="pill busy pinned">常驻</span>
            <span v-if="!compact && row.resolvedAt" class="pill good pinned">已解决</span>
            <span>{{ $at(row.content) }}</span>
            <div v-if="row.sourceConversationName || row.sourceBotName || row.emotionTag" class="mem-sub">
              <span v-if="row.sourceBotName">{{ row.sourceBotName }}</span>
              <span v-if="!compact && row.sourceConversationName">· {{ row.sourceConversationName }}</span>
              <span v-if="row.emotionTag" class="emo-badge">{{ row.emotionTag }}</span>
            </div>
          </div>
        </template>
      </el-table-column>

      <el-table-column v-if="!compact" label="类型 / 权重" width="120">
        <template #default="{ row }">
          <div class="stacked-cell">
            <strong>{{ kindText[row.kind] || row.kind }}</strong>
            <span>重要 {{ row.importance ?? 5 }} · 命中 {{ row.accessCount ?? 0 }}</span>
          </div>
        </template>
      </el-table-column>

      <el-table-column v-if="!compact" label="发生 / 更新" width="112">
        <template #default="{ row }">
          <div class="stacked-cell" :title="'更新于 ' + formatTime(row.updatedAt)">
            <strong>{{ formatTime(row.eventAt || row.updatedAt).slice(5) }}</strong>
            <span>{{ memorySourceText[row.source] || row.source }}</span>
          </div>
        </template>
      </el-table-column>

      <el-table-column label="操作" :width="compact ? 76 : 100" :fixed="compact ? undefined : 'right'">
        <template #default="{ row }">
          <el-button link type="primary" :size="compact ? 'small' : undefined" @click="$emit('edit', row)">编辑</el-button>
          <el-button link type="danger" :size="compact ? 'small' : undefined" @click="$emit('remove', row)">{{ compact ? '删' : '删除' }}</el-button>
        </template>
      </el-table-column>
    </el-table>
  </div>
</template>

<script setup lang="ts">
import { Search } from '@element-plus/icons-vue'
import EmptyState from '@/components/EmptyState.vue'
import { formatTime } from '@/api/agent'
import { kindText, memorySourceText } from './constants'
import type { Memory } from '@/types/agent'

defineProps<{
  memories: Memory[]
  loading: boolean
  query: string
  selectedIds: string[]
  deleting: boolean
  compact?: boolean
}>()

defineEmits<{
  (e: 'update:query', value: string): void
  (e: 'search'): void
  (e: 'selectionChange', rows: { id: string }[]): void
  (e: 'bulkDelete'): void
  (e: 'edit', row: Memory): void
  (e: 'remove', row: Memory): void
}>()
</script>

<style scoped>
.inspector-mem-box { border: 1px solid var(--line); border-radius: var(--radius-sm); overflow: hidden; background: rgba(12, 20, 38, 0.6); }
.table-panel { display: flex; flex-direction: column; min-height: 300px; flex: 1; padding: 0; overflow: hidden; }
.table-panel > .el-table { flex: 1; min-height: 0; }
.mem-table-head { display: flex; align-items: center; justify-content: space-between; padding: 10px 14px; border-bottom: 1px solid var(--line); gap: 8px; }
.mem-head-right { display: flex; align-items: center; gap: 6px; }
.mem-cell { display: flex; flex-direction: column; gap: 4px; }
.mem-sub { display: flex; flex-wrap: wrap; gap: 6px; font-size: 11px; color: var(--muted); }
.emo-badge { padding: 0 5px; border-radius: 4px; background: var(--warning-light); color: var(--warning); }
.pinned { margin-right: 6px; }
</style>
