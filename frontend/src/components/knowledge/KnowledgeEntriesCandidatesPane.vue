<template>
  <template v-if="mode === 'entries'">
    <div class="toolbar kb-toolbar">
      <el-input
        :model-value="entryQuery"
        placeholder="搜索问题或答案"
        :prefix-icon="Search"
        clearable
        @update:model-value="(v: string) => $emit('update:entryQuery', v)"
        @change="$emit('reloadPane')"
      />
      <el-select
        :model-value="entryStatus"
        aria-label="按状态筛选"
        @update:model-value="(v: string) => $emit('update:entryStatus', v)"
        @change="$emit('reloadPane')"
      >
        <el-option label="已发布" value="published" />
        <el-option label="需复核" value="review" />
        <el-option label="已归档" value="archived" />
        <el-option label="全部" value="all" />
      </el-select>
      <span class="spacer" />
      <el-button
        type="danger"
        plain
        :style="{ visibility: selectedIds.length ? 'visible' : 'hidden' }"
        :loading="deleting"
        @click="$emit('bulkDelete', 'entries', '问答')"
      >
        删除选中的 {{ selectedIds.length }} 条
      </el-button>
      <el-button type="primary" :icon="Plus" @click="$emit('editEntry')">新建问答</el-button>
    </div>

    <el-table row-key="id" v-loading="loading" :data="entries" @selection-change="(rows: { id: string }[]) => $emit('selectRows', rows)">
      <el-table-column type="selection" width="48" />
      <el-table-column label="问题 / 答案" min-width="220">
        <template #default="{ row }">
          <div class="qa-row">
            <div class="qa">
              <strong>{{ $at(row.question) }}</strong>
              <span>{{ $at(row.answer) }}</span>
              <small v-if="row.aliases?.length">相似问：{{ row.aliases.join('；') }}</small>
              <small class="muted">v{{ row.version || 1 }} · 更新于 {{ formatTime(row.updatedAt) }}</small>
            </div>
            <a
              v-if="row.materials?.length"
              :href="row.materials[0].url"
              target="_blank"
              rel="noopener"
              class="qa-thumb"
              :title="`带 ${row.materials.length} 个素材，点开看第一个`"
              @click.stop
            >
              <video v-if="row.materials[0].kind === 'video'" :src="row.materials[0].url" preload="metadata" muted />
              <img v-else :src="row.materials[0].url" alt="素材" loading="lazy">
              <span v-if="row.materials.length > 1" class="qa-thumb-count">{{ row.materials.length }}</span>
            </a>
          </div>
        </template>
      </el-table-column>
      <el-table-column label="命中 / 好评 / 差评" width="132" align="right">
        <template #default="{ row }">
          <span class="num">
            {{ row.hitCount }} / {{ row.helpfulCount }} /
            <span :class="{ 'danger-text': row.unhelpfulCount > row.helpfulCount }">{{ row.unhelpfulCount }}</span>
          </span>
        </template>
      </el-table-column>
      <el-table-column label="状态 / 来源" width="110">
        <template #default="{ row }">
          <div class="stacked-cell">
            <span class="tag-line">
              <el-tag
                size="small"
                :type="row.status === 'published' ? (row.indexStatus === 'ready' ? 'success' : row.indexStatus === 'failed' ? 'danger' : 'warning') : row.status === 'review' ? 'danger' : 'info'"
              >
                {{ entryStatusText(row) }}
              </el-tag>
            </span>
            <span>{{ sourceText[row.source] || row.source }}</span>
          </div>
        </template>
      </el-table-column>
      <el-table-column label="操作" width="112" fixed="right">
        <template #default="{ row }">
          <el-button link type="primary" @click="$emit('editEntry', row)">编辑</el-button>
          <el-button link type="danger" @click="$emit('removeEntry', row)">删除</el-button>
        </template>
      </el-table-column>
      <template #empty>
        <div class="table-empty">
          <el-icon><ChatLineSquare /></el-icon>
          <strong>这个知识库还没有问答</strong>
          <span>点“新建问答”手动添加，或通过待审核的知识补充</span>
        </div>
      </template>
    </el-table>
  </template>

  <template v-else>
    <div class="toolbar kb-toolbar">
      <el-segmented
        :model-value="candidateStatus"
        :options="candidateStatusOptions"
        @update:model-value="(v: string | number | boolean) => $emit('update:candidateStatus', String(v))"
        @change="$emit('reloadPane')"
      />
      <el-tag v-if="candidateConversation" closable @close="$emit('clearConversationFilter')">
        只看：{{ candidateConversationName || candidateConversation }}
      </el-tag>
      <span class="spacer" />
      <el-button
        type="danger"
        plain
        :style="{ visibility: selectedIds.length ? 'visible' : 'hidden' }"
        :loading="deleting"
        @click="$emit('bulkDelete', 'candidates', '待审核记录')"
      >
        删除选中的 {{ selectedIds.length }} 条
      </el-button>
    </div>

    <el-table row-key="id" v-loading="loading" :data="candidates" @selection-change="(rows: { id: string }[]) => $emit('selectRows', rows)">
      <el-table-column type="selection" width="48" />
      <el-table-column label="问题 / 答案" min-width="220">
        <template #default="{ row }">
          <div class="qa-row">
            <div class="qa">
              <div v-if="row.mergeAction === 'update' && row.targetEntryId" class="merge-badge-row">
                <el-tag size="small" type="warning">覆盖旧问答</el-tag>
                <span v-if="row.targetQuestion" class="merge-target-hint">将更新：{{ $at(row.targetQuestion) }}</span>
              </div>
              <strong>{{ $at(row.question) }}</strong>
              <span>{{ $at(row.answer) }}</span>
              <small v-if="row.aliases?.length">相似问：{{ row.aliases.join('；') }}</small>
              <small v-if="row.mergeAction === 'update' && row.mergeReason" class="merge-reason-hint">迭代依据：{{ row.mergeReason }}</small>
            </div>
            <a
              v-if="row.materials?.length"
              :href="row.materials[0].url"
              target="_blank"
              rel="noopener"
              class="qa-thumb"
              :title="`带 ${row.materials.length} 个素材，点开看第一个`"
              @click.stop
            >
              <video v-if="row.materials[0].kind === 'video'" :src="row.materials[0].url" preload="metadata" muted />
              <img v-else :src="row.materials[0].url" alt="素材" loading="lazy">
              <span v-if="row.materials.length > 1" class="qa-thumb-count">{{ row.materials.length }}</span>
            </a>
          </div>
        </template>
      </el-table-column>
      <el-table-column label="来源 / 时间" width="140">
        <template #default="{ row }">
          <div class="stacked-cell">
            <strong>{{ sourceText[row.source] || row.source }}</strong>
            <span>{{ formatTime(row.createdAt) }}</span>
          </div>
        </template>
      </el-table-column>
      <el-table-column label="可信度" width="80" align="right">
        <template #default="{ row }">
          <span class="num" :class="row.confidence >= 0.85 ? 'trend-good' : row.confidence < 0.6 ? 'danger-text' : ''">
            {{ Math.round(row.confidence * 100) }}%
          </span>
        </template>
      </el-table-column>
      <el-table-column label="操作" width="184" fixed="right">
        <template #default="{ row }">
          <template v-if="row.status === 'pending'">
            <el-button link type="primary" @click="$emit('quickApprove', row)">通过</el-button>
            <el-button link type="primary" @click="$emit('reviewCandidate', row)">修改后通过</el-button>
            <el-button link type="danger" @click="$emit('rejectCandidate', row)">驳回</el-button>
          </template>
          <span v-else class="pill" :class="row.status === 'approved' ? 'good' : 'idle'">
            {{ row.status === 'approved' ? '已通过' : '已驳回' }}
          </span>
        </template>
      </el-table-column>
      <template #empty>
        <div class="table-empty">
          <el-icon><Finished /></el-icon>
          <strong>{{ candidateStatus === 'pending' ? '没有待审核的知识' : '暂无记录' }}</strong>
          <span v-if="candidateStatus === 'pending'">在“群与会话 → 成员”里标记官方客服后，他们在群里的回答会出现在这里</span>
        </div>
      </template>
    </el-table>
  </template>
</template>

<script setup lang="ts">
import { ChatLineSquare, Finished, Plus, Search } from '@element-plus/icons-vue'
import { formatTime, sourceText, type Candidate, type Entry } from '@/api/agent'

const candidateStatusOptions = [
  { label: '待审核', value: 'pending' },
  { label: '已通过', value: 'approved' },
  { label: '已驳回', value: 'rejected' },
  { label: '全部', value: 'all' },
]

function entryStatusText(row: Entry) {
  if (row.status === 'review') return '需复核'
  if (row.status === 'archived') return '已归档'
  return ({ ready: '已生效', indexed: '已生效', failed: '索引失败', pending: '索引中' } as Record<string, string>)[row.indexStatus] || row.indexStatus
}

defineProps<{
  mode: 'entries' | 'candidates'
  loading: boolean
  entries: Entry[]
  entryQuery: string
  entryStatus: string
  candidates: Candidate[]
  candidateStatus: string
  candidateConversation: string
  candidateConversationName: string
  selectedIds: string[]
  deleting: boolean
}>()

defineEmits<{
  (e: 'update:entryQuery', value: string): void
  (e: 'update:entryStatus', value: string): void
  (e: 'update:candidateStatus', value: string): void
  (e: 'reloadPane'): void
  (e: 'clearConversationFilter'): void
  (e: 'selectRows', rows: { id: string }[]): void
  (e: 'bulkDelete', collection: 'entries' | 'candidates', label: string): void
  (e: 'editEntry', row?: Entry): void
  (e: 'removeEntry', row: Entry): void
  (e: 'quickApprove', row: Candidate): void
  (e: 'reviewCandidate', row: Candidate): void
  (e: 'rejectCandidate', row: Candidate): void
}>()
</script>

<style scoped>
.kb-toolbar { margin-bottom: 12px; }
.kb-toolbar > .el-input { width: 220px; }
.kb-toolbar > .el-select { width: 132px; }
.merge-badge-row { display: flex; align-items: center; gap: 8px; margin-bottom: 4px; flex-wrap: wrap; }
.merge-target-hint { font-size: 12px; color: var(--el-color-warning-dark-2, #b88230); font-weight: 500; }
.merge-reason-hint { color: var(--el-color-warning-dark-2, #b88230); }
.qa-row { display: flex; align-items: flex-start; gap: 12px; }
.qa-row .qa { flex: 1; min-width: 0; }
.qa-thumb { flex: none; position: relative; display: block; width: 48px; height: 48px; margin: 2px 0; border: 1px solid var(--line); border-radius: var(--radius-xs); overflow: hidden; background: var(--surface-3); }
.qa-thumb video, .qa-thumb img { display: block; width: 100%; height: 100%; object-fit: cover; }
.qa-thumb-count { position: absolute; right: 2px; bottom: 2px; min-width: 16px; padding: 0 4px; border-radius: 8px; background: rgb(26 28 31 / .72); color: #fff; font-size: 12px; line-height: 16px; text-align: center; }
</style>
