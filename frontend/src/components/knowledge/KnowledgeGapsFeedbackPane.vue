<template>
  <template v-if="mode === 'gaps'">
    <div class="toolbar kb-toolbar">
      <span class="spacer" />
      <el-button
        type="danger"
        plain
        :style="{ visibility: selectedIds.length ? 'visible' : 'hidden' }"
        :loading="deleting"
        @click="$emit('bulkDelete', 'gaps', '没答上的问题')"
      >
        删除选中的 {{ selectedIds.length }} 条
      </el-button>
    </div>
    <el-table row-key="id" v-loading="loading" :data="gaps" :empty-text="emptyGapText" @selection-change="(rows: { id: string }[]) => $emit('selectRows', rows)">
      <el-table-column type="selection" width="48" />
      <el-table-column prop="question" label="用户问了但没答上的问题" min-width="260" />
      <el-table-column prop="occurrences" label="出现次数" width="104" sortable align="right" />
      <el-table-column label="最近出现" width="140"><template #default="{ row }">{{ formatTime(row.lastSeenAt) }}</template></el-table-column>
      <el-table-column label="操作" width="150" fixed="right">
        <template #default="{ row }">
          <el-button link type="primary" @click="$emit('answerGap', row)">补充答案</el-button>
          <el-button link @click="$emit('ignoreGap', row)">忽略</el-button>
        </template>
      </el-table-column>
    </el-table>
  </template>

  <template v-else>
    <div class="toolbar kb-toolbar">
      <el-segmented
        :model-value="feedbackView"
        :options="[{ label: '全部', value: 'all' }, { label: '未读', value: 'unread' }]"
        @update:model-value="(v: string | number | boolean) => $emit('update:feedbackView', v as 'all' | 'unread')"
      />
      <el-select
        :model-value="feedbackRating"
        clearable
        placeholder="全部评价"
        aria-label="按评价筛选"
        @update:model-value="(v: string) => $emit('update:feedbackRating', v)"
      >
        <el-option v-for="(v, k) in ratingText" :key="k" :label="v" :value="k" />
      </el-select>
      <span class="spacer" />
      <el-button v-if="selectedIds.length" :loading="markingRead" @click="$emit('markRead', { ids: [...selectedIds] })">
        选中的标为已读
      </el-button>
      <el-button
        v-else
        :disabled="!feedback.some(f => !f.read)"
        :loading="markingRead"
        @click="$emit('markRead', { ids: feedback.filter(f => !f.read).map(f => f.id) })"
      >
        全部标为已读
      </el-button>
      <el-button
        type="danger"
        plain
        :style="{ visibility: selectedIds.length ? 'visible' : 'hidden' }"
        :loading="deleting"
        @click="$emit('bulkDelete', 'feedback', '反馈')"
      >
        删除选中的 {{ selectedIds.length }} 条
      </el-button>
    </div>
    <el-table
      row-key="id"
      v-loading="loading"
      :data="feedback"
      :row-class-name="({ row }: { row: Feedback }) => (row.read ? '' : 'is-unread')"
      :empty-text="feedbackView === 'unread' ? '没有未读反馈' : '暂无反馈'"
      @selection-change="(rows: { id: string }[]) => $emit('selectRows', rows)"
    >
      <el-table-column type="selection" width="48" />
      <el-table-column width="72">
        <template #default="{ row }">
          <button v-if="!row.read" type="button" class="unread-dot" title="点击标为已读" @click.stop="$emit('markRead', { ids: [row.id] })">
            <i />未读
          </button>
          <span v-else class="faint">已读</span>
        </template>
      </el-table-column>
      <el-table-column label="问题 / 回答" min-width="240">
        <template #default="{ row }">
          <div class="qa">
            <strong>{{ $at(row.question) || '—' }}</strong>
            <span>{{ $at(row.answer) }}</span>
            <small v-if="row.correctedAnswer">纠正：{{ $at(row.correctedAnswer) }}</small>
          </div>
        </template>
      </el-table-column>
      <el-table-column label="评价" width="80">
        <template #default="{ row }">
          <el-tag size="small" :type="['good', 'helpful'].includes(row.rating) ? 'success' : 'danger'">
            {{ ratingText[row.rating] || row.rating }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column label="会话 / 来源" width="140">
        <template #default="{ row }">
          <div class="stacked-cell">
            <strong>{{ row.conversationName || '—' }}</strong>
            <span>{{ feedbackSourceText[row.source] || row.source }}</span>
          </div>
        </template>
      </el-table-column>
      <el-table-column label="时间" width="140"><template #default="{ row }">{{ formatTime(row.createdAt) }}</template></el-table-column>
    </el-table>
  </template>
</template>

<script setup lang="ts">
import { feedbackSourceText, formatTime, ratingText, type Feedback, type Gap } from '@/api/agent'

defineProps<{
  mode: 'gaps' | 'feedback'
  loading: boolean
  gaps: Gap[]
  feedback: Feedback[]
  emptyGapText?: string
  feedbackView: 'all' | 'unread'
  feedbackRating: string
  selectedIds: string[]
  deleting: boolean
  markingRead: boolean
}>()

defineEmits<{
  (e: 'update:feedbackView', value: 'all' | 'unread'): void
  (e: 'update:feedbackRating', value: string): void
  (e: 'selectRows', rows: { id: string }[]): void
  (e: 'bulkDelete', collection: 'gaps' | 'feedback', label: string): void
  (e: 'answerGap', row: Gap): void
  (e: 'ignoreGap', row: Gap): void
  (e: 'markRead', target: { ids: string[] } | { all: true }): void
}>()
</script>

<style scoped>
.kb-toolbar { margin-bottom: 12px; }
.kb-toolbar > .el-select { width: 132px; }
.unread-dot { display: inline-flex; align-items: center; gap: 6px; padding: 2px 0; border: 0; background: none; color: var(--primary-text); font: inherit; font-size: 13px; font-weight: 600; cursor: pointer; }
.unread-dot i { width: 7px; height: 7px; border-radius: 50%; background: var(--primary); }
</style>
