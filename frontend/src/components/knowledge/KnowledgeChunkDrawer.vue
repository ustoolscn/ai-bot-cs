<template>
  <el-drawer
    v-model="drawerOpen"
    :title="`文档切片明细 · ${drawerDoc?.name || ''}`"
    size="min(640px, 94vw)"
    append-to-body
  >
    <div class="chunk-drawer-bar">
      <span class="muted">共 {{ chunkList.length }} 段切片 · 当前策略：{{ strategyBadge }}</span>
      <div class="chunk-drawer-actions">
        <el-button size="small" @click="$emit('openStrategy')">调整分段策略</el-button>
        <el-button v-if="drawerDoc" size="small" type="primary" :icon="Plus" @click="openCreate(drawerDoc.id)">新增切片</el-button>
      </div>
    </div>

    <div v-loading="drawerLoading" class="test-results chunk-drawer-list">
      <article v-for="ch in chunkList" :key="ch.id" class="chunk-card-item">
        <div class="chunk-card-head">
          <div class="chunk-card-badges">
            <strong>切片 #{{ ch.chunkIndex + 1 }}</strong>
            <span v-if="ch.mode === 'semantic'" class="hit-image-tag chunk-tag-sem">AI语义</span>
            <span v-if="ch.contextSummary" class="hit-image-tag chunk-tag-ai">AI增强</span>
            <span v-if="ch.heading" class="hit-image-tag chunk-tag-head">{{ ch.heading }}</span>
            <span v-if="ch.mode === 'parent_child'" class="hit-image-tag chunk-tag-pc">父子检索</span>
            <span v-if="ch.hasImage" class="hit-image-tag">带截图</span>
            <span class="muted chunk-chars">{{ ch.charCount ?? ch.content.length }} 字</span>
          </div>
          <div v-if="drawerDoc" class="chunk-card-ops">
            <el-button link type="primary" size="small" @click="openEdit(drawerDoc.id, ch)">编辑</el-button>
            <el-button link type="danger" size="small" @click="removeChunk(drawerDoc.id, ch)">删除</el-button>
          </div>
        </div>
        <div v-if="ch.contextSummary" class="chunk-ctx-drawer-tip"><strong>AI 上下文：</strong>{{ ch.contextSummary }}</div>
        <p class="chunk-card-text">{{ ch.content }}</p>
        <div v-if="ch.parentContent && ch.parentContent !== ch.content" class="chunk-parent-box">
          <button type="button" class="chunk-parent-btn" @click="toggleParent(ch.id)">
            {{ expandedParents.has(ch.id) ? '▾ 收起完整父块上下文（模型实际引用）' : '▸ 查看完整父块上下文（' + ch.parentContent.length + ' 字）' }}
          </button>
          <p v-if="expandedParents.has(ch.id)" class="chunk-parent-body">{{ ch.parentContent }}</p>
        </div>
        <a v-if="ch.hasImage && ch.imageUrl" :href="ch.imageUrl" target="_blank" rel="noopener" class="hit-image">
          <img :src="ch.imageUrl" alt="切片截图" loading="lazy">
        </a>
      </article>
      <p v-if="!drawerLoading && !chunkList.length" class="muted">该文档还没有切片数据，可直接点右上角“新增切片”或调整策略重新索引。</p>
    </div>
  </el-drawer>

  <el-dialog v-model="editVisible" :title="editForm.chunkId ? '编辑切片内容' : '手工新增切片'" width="620px" append-to-body>
    <el-form label-position="top">
      <div class="dlg-stack">
        <div class="dlg-section">
          <div class="dlg-section-head"><strong>切片内容与标题</strong></div>
          <el-form-item label="章节标题 / 路径（选填）">
            <el-input v-model="editForm.heading" placeholder="如：售后与退款规则 > 七天无理由" />
          </el-form-item>
          <el-form-item label="检索切片正文">
            <el-input v-model="editForm.content" type="textarea" :rows="6" placeholder="填写供向量检索的语义文本" />
          </el-form-item>
          <el-form-item label="完整父块上下文（选填）">
            <el-input v-model="editForm.parentContent" type="textarea" :rows="4" placeholder="留空则与正文一致" />
          </el-form-item>
        </div>
      </div>
    </el-form>
    <template #footer>
      <el-button @click="editVisible = false">取消</el-button>
      <el-button type="primary" :loading="editSaving" @click="submitEdit">保存并生成向量</el-button>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import { reactive, ref } from 'vue'
import { Plus } from '@element-plus/icons-vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { api } from '@/api'
import type { KnowledgeDocument, KnowledgeDocumentChunk } from '@/types'

const props = defineProps<{
  kbId: string
  strategyBadge: string
}>()

const emit = defineEmits<{
  (e: 'changed'): void
  (e: 'openStrategy'): void
}>()

const drawerOpen = ref(false)
const drawerLoading = ref(false)
const drawerDoc = ref<KnowledgeDocument | null>(null)
const chunkList = ref<KnowledgeDocumentChunk[]>([])
const expandedParents = ref<Set<string>>(new Set())

const editVisible = ref(false)
const editSaving = ref(false)
const editForm = reactive({ docId: '', chunkId: '', heading: '', content: '', parentContent: '' })

function toggleParent(id: string) {
  const next = new Set(expandedParents.value)
  if (next.has(id)) next.delete(id)
  else next.add(id)
  expandedParents.value = next
}

async function openForDocument(doc: KnowledgeDocument) {
  if (!props.kbId) return
  drawerDoc.value = doc
  drawerOpen.value = true
  expandedParents.value = new Set()
  await reloadDrawer(doc.id)
}

async function reloadDrawer(docId: string) {
  if (!props.kbId) return
  drawerLoading.value = true
  try {
    chunkList.value = await api.knowledge.documentChunks(props.kbId, docId)
  } catch {
    chunkList.value = []
  } finally {
    drawerLoading.value = false
  }
}

function openCreate(docId: string) {
  Object.assign(editForm, { docId, chunkId: '', heading: '', content: '', parentContent: '' })
  editVisible.value = true
}

function openEdit(docId: string, chunk: KnowledgeDocumentChunk) {
  Object.assign(editForm, {
    docId,
    chunkId: chunk.id,
    heading: chunk.heading || '',
    content: chunk.content,
    parentContent: chunk.parentContent && chunk.parentContent !== chunk.content ? chunk.parentContent : '',
  })
  editVisible.value = true
}

async function submitEdit() {
  if (!props.kbId || !editForm.content.trim()) {
    ElMessage.warning('请填写切片正文内容')
    return
  }
  editSaving.value = true
  try {
    const payload = {
      heading: editForm.heading.trim(),
      content: editForm.content.trim(),
      parentContent: editForm.parentContent.trim(),
    }
    if (editForm.chunkId) {
      await api.knowledge.updateChunk(props.kbId, editForm.docId, editForm.chunkId, payload)
      ElMessage.success('切片已更新并重算向量')
    } else {
      await api.knowledge.createChunk(props.kbId, editForm.docId, payload)
      ElMessage.success('已新增切片并生成向量')
    }
    editVisible.value = false
    if (drawerOpen.value && drawerDoc.value?.id === editForm.docId) await reloadDrawer(editForm.docId)
    emit('changed')
  } catch (e) {
    ElMessage.error(e instanceof Error ? e.message : '保存切片失败')
  } finally {
    editSaving.value = false
  }
}

async function removeChunk(docId: string, chunk: KnowledgeDocumentChunk) {
  if (!props.kbId) return
  try {
    await ElMessageBox.confirm(`确认删除切片 #${chunk.chunkIndex + 1}？删除后将不再被向量检索召回。`, '删除切片', {
      type: 'warning',
      confirmButtonText: '删除',
      cancelButtonText: '取消',
    })
  } catch {
    return
  }
  try {
    await api.knowledge.deleteChunk(props.kbId, docId, chunk.id)
    ElMessage.success('切片已删除')
    if (drawerOpen.value && drawerDoc.value?.id === docId) await reloadDrawer(docId)
    emit('changed')
  } catch (e) {
    ElMessage.error(e instanceof Error ? e.message : '删除切片失败')
  }
}

defineExpose({ openForDocument, openCreate, openEdit, removeChunk })
</script>

<style scoped>
.hit-image-tag { margin-left: 8px; padding: 1px 6px; border-radius: var(--radius-xs); background: var(--surface-3); color: var(--text-2); font-weight: 500; font-size: 11px; }
.hit-image { display: block; margin-top: 8px; }
.hit-image img { display: block; max-width: 100%; max-height: 240px; border: 1px solid var(--line); border-radius: var(--radius-sm); object-fit: contain; }
.chunk-drawer-bar { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 10px; margin-bottom: 14px; padding: 10px 14px; border: 1px solid var(--line); border-radius: var(--radius-sm); background: var(--surface-2); font-size: 12px; }
.chunk-drawer-actions { display: flex; align-items: center; gap: 8px; }
.chunk-drawer-list { display: flex; flex-direction: column; gap: 12px; }
.chunk-card-item { padding: 12px 14px; border: 1px solid var(--line); border-radius: var(--radius-sm); background: var(--surface-2); }
.chunk-card-head { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 8px; margin-bottom: 8px; }
.chunk-card-badges { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; min-width: 0; }
.chunk-card-ops { display: flex; align-items: center; gap: 4px; flex: none; }
.chunk-tag-head { margin-left: 0; max-width: 240px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; background: rgba(167, 139, 250, 0.16); color: #ddd6fe; }
.chunk-tag-pc { margin-left: 0; background: rgba(52, 211, 153, 0.16); color: #6ee7b7; }
.chunk-tag-sem { margin-left: 0; background: rgba(56, 189, 248, 0.18); color: #7dd3fc; }
.chunk-tag-ai { margin-left: 0; background: rgba(139, 92, 246, 0.24); color: #e9d5ff; }
.chunk-ctx-drawer-tip { margin: 4px 0 6px; padding: 6px 9px; border-radius: 6px; background: rgba(139, 92, 246, 0.12); color: #e9d5ff; font-size: 12px; line-height: 1.5; }
.chunk-chars { font-size: 11px; font-variant-numeric: tabular-nums; }
.chunk-card-text { margin: 0; font-size: 12.5px; line-height: 1.6; white-space: pre-wrap; word-break: break-word; color: var(--text); }
.chunk-parent-box { margin-top: 8px; padding-top: 6px; border-top: 1px dashed var(--line); }
.chunk-parent-btn { padding: 0; border: 0; background: none; color: #34d399; font-size: 11.5px; cursor: pointer; }
.chunk-parent-btn:hover { text-decoration: underline; }
.chunk-parent-body { margin: 6px 0 0; padding: 8px 10px; border-radius: 6px; background: rgba(16, 185, 129, 0.08); color: #a7f3d0; font-size: 12px; line-height: 1.55; white-space: pre-wrap; word-break: break-word; }
</style>
