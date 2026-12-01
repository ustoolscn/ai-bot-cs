<template>
  <div class="drawer-tab-pane">
    <div class="toolbar">
      <el-select :model-value="status" style="width: 160px" @update:model-value="(v: string) => $emit('update:status', v)" @change="$emit('reload')">
        <el-option value="all" label="全部状态" />
        <el-option value="pending" label="待发送" />
        <el-option value="sent" label="已发送" />
        <el-option value="skipped" label="已跳过" />
        <el-option value="cancelled" label="已取消" />
      </el-select>
    </div>

    <section class="panel table-panel fill" v-loading="loading">
      <el-table row-key="id" height="100%" :data="items">
        <template #empty>
          <EmptyState
            mood="sleepy"
            title="暂无主动关怀记录"
            description="当用户提到重要待办或近期日程时，AI 会在合适时机安排低打扰回访。"
          />
        </template>
        <el-table-column label="对象 / 会话" min-width="180">
          <template #default="{ row }">
            <div class="stacked-cell">
              <strong>{{ row.subjectName || '群友' }}</strong>
              <span>{{ row.botName }} · {{ row.conversationName }}</span>
            </div>
          </template>
        </el-table-column>
        <el-table-column label="类型" width="110">
          <template #default="{ row }">{{ proactiveKindText[row.kind] || row.kind }}</template>
        </el-table-column>
        <el-table-column label="关怀事由" prop="topic" min-width="220" />
        <el-table-column label="计划时间" width="150">
          <template #default="{ row }">{{ formatTime(row.scheduledAt) }}</template>
        </el-table-column>
        <el-table-column label="状态" width="160">
          <template #default="{ row }">
            <el-tag size="small" :type="row.status === 'sent' ? 'success' : row.status === 'pending' ? 'warning' : 'info'">
              {{ proactiveStatusText[row.status] || row.status }}
            </el-tag>
            <div v-if="row.skipReason" class="muted" style="font-size: 11px; margin-top: 2px">{{ row.skipReason }}</div>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="90" fixed="right">
          <template #default="{ row }">
            <el-button v-if="row.status === 'pending'" link type="danger" @click="$emit('cancel', row.id)">取消</el-button>
          </template>
        </el-table-column>
      </el-table>
    </section>
  </div>
</template>

<script setup lang="ts">
import EmptyState from '@/components/EmptyState.vue'
import { formatTime } from '@/api/agent'
import { proactiveKindText, proactiveStatusText } from './constants'
import type { ProactiveTrigger } from '@/types/agent'

defineProps<{
  status: string
  loading: boolean
  items: ProactiveTrigger[]
}>()

defineEmits<{
  (e: 'update:status', value: string): void
  (e: 'reload'): void
  (e: 'cancel', id: string): void
}>()
</script>

<style scoped>
.drawer-tab-pane { flex: 1; min-height: 0; display: flex; flex-direction: column; gap: 12px; }
.drawer-tab-pane .toolbar { margin-bottom: 0; }
.table-panel { display: flex; flex-direction: column; min-height: 300px; flex: 1; padding: 0; overflow: hidden; }
.table-panel > .el-table { flex: 1; min-height: 0; }
</style>
