<template>
  <el-dialog
    :model-value="modelValue"
    :title="dialogTitle"
    width="680px"
    append-to-body
    @update:model-value="(v: boolean) => $emit('update:modelValue', v)"
  >
    <div class="dlg-tabs">
      <el-segmented v-model="activeTab" :options="dialogTabs" />
    </div>
    <el-form label-position="top">
      <div v-show="activeTab === 'content'" class="dlg-stack">
        <div v-if="form.mode === 'candidate' && form.targetEntryId" class="dlg-section is-merge-compare">
          <div class="dlg-section-head">
            <strong>检测到已有同主题问答</strong>
            <span>{{ form.mergeReason || '语义/问题匹配已有条目，建议直接覆盖更新' }}</span>
          </div>
          <div class="merge-old-box">
            <div class="merge-old-meta">
              <span>当前线上版本</span>
              <span v-if="form.targetUpdatedAt">更新于 {{ formatTime(form.targetUpdatedAt) }}</span>
            </div>
            <strong>{{ $at(form.targetQuestion) }}</strong>
            <p>{{ $at(form.targetAnswer) }}</p>
          </div>
          <el-form-item label="发布方式" style="margin-top: 10px; margin-bottom: 0">
            <el-radio-group v-model="form.mergeAction">
              <el-radio value="update">覆盖更新该旧条目（推荐，自动保留历史快照）</el-radio>
              <el-radio value="create">保留旧条目，另存为全新问答</el-radio>
            </el-radio-group>
          </el-form-item>
        </div>

        <div class="dlg-section">
          <div class="dlg-section-head"><strong>基础归属与问题</strong><span>匹配标准问法与相近问法</span></div>
          <el-form-item label="存入知识库">
            <el-select v-model="form.knowledgeBaseId" :disabled="!!form.id">
              <el-option v-for="kb in bases" :key="kb.id" :label="kb.name" :value="kb.id" />
            </el-select>
          </el-form-item>
          <el-form-item label="标准问题"><el-input v-model="form.question" /></el-form-item>
          <el-form-item label="相似问法（每行一个）"><el-input v-model="form.aliasesText" type="textarea" :rows="3" /></el-form-item>
        </div>

        <div class="dlg-section">
          <div class="dlg-section-head"><strong>标准回复与状态</strong><span>支持直接粘贴截图到演示素材 Tab</span></div>
          <el-form-item label="答案（建议口语化、简洁）">
            <el-input v-model="form.answer" type="textarea" :rows="6" @paste="entryPicker?.fromClipboard($event)" />
          </el-form-item>
          <el-form-item v-if="form.id" label="状态">
            <el-radio-group v-model="form.status">
              <el-radio-button value="published">发布</el-radio-button>
              <el-radio-button value="review">需复核</el-radio-button>
              <el-radio-button value="archived">归档</el-radio-button>
            </el-radio-group>
          </el-form-item>
        </div>
      </div>

      <div v-show="activeTab === 'media'" class="dlg-stack">
        <div class="dlg-section">
          <div class="dlg-section-head"><strong>演示素材（选填）</strong><span>回答后依次附带发送的截图或录屏</span></div>
          <el-form-item>
            <MaterialPicker
              ref="entryPicker"
              v-model="form.materials"
              hint="用户问到这条时，AI 先发答案，再按顺序发这些截图或录屏。拖动调整先后，可直接粘贴截图"
            />
          </el-form-item>
        </div>
        <div v-if="form.mode === 'candidate' && evidenceText" class="dlg-section">
          <div class="dlg-section-head"><strong>来源对话证据</strong><span>提炼该候选知识的群聊上下文</span></div>
          <div class="content-box evidence">{{ evidenceText }}</div>
        </div>
      </div>

      <div v-show="activeTab === 'history'" class="dlg-stack">
        <div class="dlg-section">
          <div class="dlg-section-head">
            <strong>历史修订记录</strong>
            <span>每次自动或审核覆盖更新前，旧版本会自动保存在这里（最多保留 10 版）</span>
          </div>
          <div v-if="orderedRevisions.length" class="revision-list">
            <article v-for="rev in orderedRevisions" :key="`${rev.version}-${rev.updatedAt}`" class="revision-item">
              <div class="revision-head">
                <el-tag size="small" type="info">v{{ rev.version }}</el-tag>
                <span>原更新时间：{{ formatTime(rev.updatedAt) }}</span>
                <span v-if="rev.reason" class="revision-reason">{{ rev.reason }}</span>
              </div>
              <strong>{{ $at(rev.question) }}</strong>
              <p>{{ $at(rev.answer) }}</p>
            </article>
          </div>
          <p v-else class="muted" style="margin: 0; font-size: 13px">暂无被覆盖的历史版本。</p>
        </div>
      </div>
    </el-form>

    <template #footer>
      <el-button @click="$emit('update:modelValue', false)">取消</el-button>
      <el-button type="primary" :loading="saving" @click="$emit('submit')">
        {{
          form.mode === 'candidate'
            ? form.targetEntryId && form.mergeAction === 'update'
              ? '覆盖旧条目并发布'
              : '通过并发布'
            : form.mode === 'gap'
              ? '保存答案'
              : '保存问答'
        }}
      </el-button>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import MaterialPicker from '@/components/MaterialPicker.vue'
import { formatTime, type EntryRevision, type MaterialDraft } from '@/api/agent'
import type { KnowledgeBase } from '@/types'

export interface KnowledgeEntryFormState {
  mode: 'entry' | 'candidate' | 'gap'
  id: string
  refId: string
  knowledgeBaseId: string
  question: string
  aliasesText: string
  answer: string
  status: string
  evidence: Array<Record<string, string>>
  materials: MaterialDraft[]
  targetEntryId: string
  mergeAction: 'create' | 'update'
  mergeReason: string
  targetQuestion: string
  targetAnswer: string
  targetUpdatedAt: string
  revisionHistory: EntryRevision[]
}

const props = defineProps<{
  modelValue: boolean
  form: KnowledgeEntryFormState
  bases: KnowledgeBase[]
  saving: boolean
}>()

defineEmits<{
  (e: 'update:modelValue', value: boolean): void
  (e: 'submit'): void
}>()

const activeTab = ref<'content' | 'media' | 'history'>('content')
const entryPicker = ref<InstanceType<typeof MaterialPicker>>()

watch(
  () => props.modelValue,
  open => {
    if (open) activeTab.value = 'content'
  },
)

const dialogTitle = computed(
  () => ({ entry: props.form.id ? '编辑问答' : '新建问答', candidate: '审核候选知识', gap: '补充答案' })[props.form.mode],
)

const dialogTabs = computed(() => {
  const tabs = [
    { label: '问答正文', value: 'content' },
    { label: '演示素材与来源', value: 'media' },
  ]
  if (props.form.mode === 'entry' && props.form.revisionHistory.length > 0) {
    tabs.push({ label: `修订记录 (${props.form.revisionHistory.length})`, value: 'history' })
  }
  return tabs
})

const orderedRevisions = computed(() => [...props.form.revisionHistory].reverse())

const evidenceText = computed(() =>
  props.form.evidence
    .map(e => (e.context ? `${e.context}\n→ ${e.content}` : e.question ? `用户：${e.question}` : e.content || ''))
    .filter(Boolean)
    .join('\n\n'),
)
</script>

<style scoped>
.evidence { max-height: 220px; overflow: auto; font-size: 13px; }
.dlg-section.is-merge-compare { border-color: rgba(245, 158, 11, 0.4); background: rgba(245, 158, 11, 0.06); }
.merge-old-box { padding: 10px 12px; border: 1px solid var(--line); border-radius: var(--radius-sm); background: var(--surface-2); font-size: 13px; }
.merge-old-box strong { display: block; margin-bottom: 4px; color: var(--text); }
.merge-old-box p { margin: 0; color: var(--text-2); line-height: 1.55; white-space: pre-wrap; }
.merge-old-meta { display: flex; justify-content: space-between; font-size: 11px; color: var(--muted); margin-bottom: 6px; }
.revision-list { display: flex; flex-direction: column; gap: 10px; max-height: 360px; overflow-y: auto; }
.revision-item { padding: 10px 12px; border: 1px solid var(--line); border-radius: var(--radius-sm); background: var(--surface-2); }
.revision-head { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; margin-bottom: 6px; font-size: 12px; color: var(--muted); }
.revision-reason { color: var(--text-2); }
.revision-item strong { display: block; font-size: 13px; margin-bottom: 4px; }
.revision-item p { margin: 0; font-size: 12.5px; color: var(--text-2); line-height: 1.55; white-space: pre-wrap; }
</style>
