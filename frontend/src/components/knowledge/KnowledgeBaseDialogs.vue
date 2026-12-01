<template>
  <!-- 删除知识库 -->
  <el-dialog v-model="removeVisible" title="删除知识库" width="500px" append-to-body :close-on-click-modal="!removing">
    <div v-if="current" class="kb-remove dlg-stack">
      <div class="dlg-section is-danger">
        <div class="dlg-section-head"><strong>高危操作确认</strong><span>此操作不可撤回</span></div>
        <p>
          将永久删除「<strong>{{ current.name }}</strong>」里的 {{ current.documents }} 篇文档和 {{ current.entries ?? 0 }} 条问答，以及它的待审核和没答上记录。需要留底请先导出。
        </p>
        <div v-if="boundSummary.length" class="kb-remove-bound">
          <span>正在使用它的地方会自动解绑</span>
          <p v-for="group in boundSummary" :key="group.label"><em>{{ group.label }} {{ group.total }}</em>{{ group.names }}</p>
        </div>
      </div>
      <div class="dlg-section">
        <el-form label-position="top" @submit.prevent="removeKb">
          <el-form-item label="输入知识库名称确认">
            <el-input v-model="removeConfirm" :placeholder="current.name" :disabled="removing" />
          </el-form-item>
        </el-form>
      </div>
    </div>
    <template #footer>
      <el-button :disabled="removing" @click="removeVisible = false">取消</el-button>
      <el-button type="danger" :loading="removing" :disabled="removeConfirm.trim() !== current?.name" @click="removeKb">永久删除</el-button>
    </template>
  </el-dialog>

  <!-- 新建知识库 -->
  <el-dialog v-model="createVisible" title="新建知识库" width="560px" append-to-body>
    <el-form label-position="top">
      <div class="dlg-stack">
        <div class="dlg-section">
          <div class="dlg-section-head"><strong>知识库信息</strong><span>名称与适用业务范围说明</span></div>
          <el-form-item label="知识库名称"><el-input v-model="createForm.name" /></el-form-item>
          <el-form-item label="说明"><el-input v-model="createForm.description" type="textarea" :rows="3" /></el-form-item>
        </div>
        <div class="dlg-section">
          <div class="dlg-section-head"><strong>向量与分段策略</strong></div>
          <el-form-item label="Embedding 模型">
            <el-select v-model="createForm.embeddingProfileId">
              <el-option v-for="model in embeddingModels" :key="model.id" :label="`${model.name} · ${model.model}`" :value="model.id" />
            </el-select>
          </el-form-item>
          <el-form-item label="默认文档分段预设">
            <el-select v-model="createForm.chunkPreset">
              <el-option label="智能结构 · 600字（推荐）" value="smart-600" />
              <el-option label="AI 语义断点 + 上下文增强" value="semantic-ai" />
              <el-option label="父子分段 · 240/1200字" value="parent-child" />
              <el-option label="短问答 / 制度 · 400字" value="smart-400" />
            </el-select>
          </el-form-item>
        </div>
      </div>
    </el-form>
    <template #footer>
      <el-button @click="createVisible = false">取消</el-button>
      <el-button type="primary" @click="createKb">创建知识库</el-button>
    </template>
  </el-dialog>

  <!-- 导入知识库 -->
  <el-dialog
    v-model="importVisible"
    title="导入知识库"
    width="540px"
    append-to-body
    :close-on-click-modal="!importing"
    :close-on-press-escape="!importing"
    :show-close="!importing"
  >
    <el-form label-position="top">
      <div class="dlg-stack">
        <div class="dlg-section">
          <div class="dlg-section-head"><strong>选择导出包</strong><span>上传 .zip 备份不会覆盖现有库</span></div>
          <el-form-item label="导出文件">
            <div class="import-file" :class="{ picked: importForm.file }">
              <el-icon><DocumentIcon /></el-icon>
              <span class="truncate">{{ importForm.file ? `${importForm.file.name} · ${fileSize(importForm.file.size)}` : '选择从另一套系统导出的 .zip 文件' }}</span>
              <el-button size="small" :disabled="importing" @click="importPicker?.click()">{{ importForm.file ? '重新选择' : '选择文件' }}</el-button>
              <input ref="importPicker" type="file" accept=".zip,application/zip" hidden @change="pickImport">
            </div>
          </el-form-item>
        </div>
        <div class="dlg-section">
          <div class="dlg-section-head"><strong>目标知识库设置</strong><span>导入后在后台按所选模型重建向量索引</span></div>
          <el-form-item label="知识库名称"><el-input v-model="importForm.name" :disabled="importing" placeholder="留空则沿用文件里的名称" /></el-form-item>
          <el-form-item label="Embedding 模型">
            <el-select v-model="importForm.embeddingProfileId" :disabled="importing">
              <el-option v-for="model in embeddingModels" :key="model.id" :label="`${model.name} · ${model.model}`" :value="model.id" />
            </el-select>
          </el-form-item>
        </div>
      </div>
    </el-form>
    <div class="import-progress" :class="{ active: importing }" aria-live="polite" style="margin-top: 12px">
      <div class="progress-line" :class="{ 'is-running': importing && importRatio >= 1 }"><i :style="{ width: Math.round(importRatio * 100) + '%' }" /></div>
      <span>{{ !importing ? '' : importRatio < 1 ? `正在上传 ${Math.round(importRatio * 100)}%` : '上传完成，正在导入…' }}</span>
    </div>
    <template #footer>
      <el-button :disabled="importing" @click="importVisible = false">取消</el-button>
      <el-button type="primary" :loading="importing" :disabled="!importForm.file || !importForm.embeddingProfileId" @click="runImport">导入</el-button>
    </template>
  </el-dialog>

  <!-- 更换向量模型 -->
  <el-dialog v-model="modelSwitchVisible" title="更换向量模型" width="500px" append-to-body>
    <div class="dlg-stack">
      <div class="dlg-section">
        <div class="dlg-section-head"><strong>目标 Embedding 模型</strong><span>支持切换不同维度向量</span></div>
        <el-form label-position="top">
          <el-form-item label="Embedding 模型">
            <el-select v-model="modelSwitchId">
              <el-option v-for="model in embeddingModels" :key="model.id" :label="`${model.name} · ${model.model}`" :value="model.id" />
            </el-select>
          </el-form-item>
        </el-form>
      </div>
      <div class="dlg-tip-box">切换后会用新模型重新处理这个知识库的全部文档和问答，不用重新上传。处理完成前仅可检索已完成部分。</div>
    </div>
    <template #footer>
      <el-button @click="modelSwitchVisible = false">取消</el-button>
      <el-button type="primary" :loading="modelSwitching" :disabled="!modelSwitchId || modelSwitchId === current?.embeddingProfileId" @click="switchModel">切换并重建</el-button>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { Document as DocumentIcon } from '@element-plus/icons-vue'
import { ElMessage } from 'element-plus'
import { api, defaultChunkSettings } from '@/api'
import { ApiError } from '@/api/client'
import type { KnowledgeBase, KnowledgeChunkSettings, ModelProfile } from '@/types'

const props = defineProps<{
  current?: KnowledgeBase
  embeddingModels: ModelProfile[]
}>()

const emit = defineEmits<{
  (e: 'created', id: string): void
  (e: 'imported', id: string): void
  (e: 'removed'): void
  (e: 'modelSwitched'): void
  (e: 'refreshDetail', detail: KnowledgeBase): void
}>()

type ChunkPreset = 'smart-600' | 'semantic-ai' | 'parent-child' | 'smart-400'

const createVisible = ref(false)
const createForm = reactive({ name: '', description: '', embeddingProfileId: '', chunkPreset: 'smart-600' as ChunkPreset })

function presetToChunkSettings(preset: ChunkPreset): KnowledgeChunkSettings {
  if (preset === 'semantic-ai') return { ...defaultChunkSettings(), mode: 'semantic', semanticThreshold: 85, chunkSize: 800, chunkOverlap: 40, contextualEnrich: true }
  if (preset === 'parent-child') return { ...defaultChunkSettings(), mode: 'parent_child', parentSize: 1200, childSize: 240, childOverlap: 30 }
  if (preset === 'smart-400') return { ...defaultChunkSettings(), mode: 'smart', chunkSize: 400, chunkOverlap: 50 }
  return defaultChunkSettings()
}

function openCreate() {
  if (!createForm.embeddingProfileId) createForm.embeddingProfileId = props.embeddingModels[0]?.id || ''
  createVisible.value = true
}

async function createKb() {
  if (!createForm.name.trim() || !createForm.embeddingProfileId) {
    ElMessage.error('请填写名称并选择 Embedding 模型')
    return
  }
  try {
    const result = await api.knowledge.create(
      createForm.name,
      createForm.description,
      createForm.embeddingProfileId,
      presetToChunkSettings(createForm.chunkPreset),
    )
    createVisible.value = false
    Object.assign(createForm, { name: '', description: '', embeddingProfileId: props.embeddingModels[0]?.id || '', chunkPreset: 'smart-600' })
    ElMessage.success('知识库已创建')
    emit('created', result.id)
  } catch (e) {
    ElMessage.error(e instanceof Error ? e.message : '创建失败')
  }
}

const removeVisible = ref(false)
const removing = ref(false)
const removeConfirm = ref('')

const boundSummary = computed(() => {
  const kb = props.current
  const list = (label: string, items: Array<{ name: string }> = []) => ({
    label,
    total: items.length,
    names: items.slice(0, 5).map(i => i.name).join('、') + (items.length > 5 ? ' 等' : ''),
  })
  return [list('会话', kb?.boundConversations), list('AI 客服', kb?.boundAgents)].filter(g => g.total)
})

function openRemove() {
  removeConfirm.value = ''
  removeVisible.value = true
  const id = props.current?.id
  if (id) api.knowledge.get(id).then(d => emit('refreshDetail', d)).catch(() => {})
}

async function removeKb() {
  const kb = props.current
  if (!kb || removeConfirm.value.trim() !== kb.name || removing.value) return
  removing.value = true
  try {
    await api.knowledge.remove(kb.id).catch(e => {
      if (!(e instanceof ApiError && e.code === 'file_cleanup_pending')) throw e
    })
    removeVisible.value = false
    ElMessage.success(`已删除「${kb.name}」`)
    emit('removed')
  } catch (e) {
    ElMessage.error(e instanceof Error ? e.message : '删除失败')
  } finally {
    removing.value = false
  }
}

const importVisible = ref(false)
const importing = ref(false)
const importRatio = ref(0)
const importPicker = ref<HTMLInputElement>()
const importForm = reactive<{ file: File | null; name: string; embeddingProfileId: string }>({
  file: null,
  name: '',
  embeddingProfileId: '',
})

function fileSize(bytes: number) {
  return bytes >= 1048576 ? `${(bytes / 1048576).toFixed(1)} MB` : `${Math.max(1, Math.round(bytes / 1024))} KB`
}

function openImport() {
  Object.assign(importForm, {
    file: null,
    name: '',
    embeddingProfileId: importForm.embeddingProfileId || props.embeddingModels[0]?.id || '',
  })
  importRatio.value = 0
  importVisible.value = true
}

function pickImport(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  if (!file.name.toLowerCase().endsWith('.zip')) { ElMessage.error('请选择知识库导出的 .zip 文件'); return }
  if (file.size > 1024 ** 3) { ElMessage.error('文件超过 1 GB，无法导入'); return }
  importForm.file = file
}

async function runImport() {
  if (!importForm.file || !importForm.embeddingProfileId) return
  importing.value = true
  importRatio.value = 0
  try {
    const result = await api.knowledge.importArchive(importForm.file, importForm.embeddingProfileId, importForm.name, ratio => {
      importRatio.value = ratio
    })
    importVisible.value = false
    ElMessage.success(`已导入“${result.name}”：${result.documentCount} 篇文档、${result.entryCount} 条问答，正在后台索引`)
    emit('imported', result.id)
  } catch (e) {
    ElMessage.error(e instanceof Error ? e.message : '导入失败')
  } finally {
    importing.value = false
  }
}

const modelSwitchVisible = ref(false)
const modelSwitchId = ref('')
const modelSwitching = ref(false)

function openModelSwitch() {
  modelSwitchId.value = props.current?.embeddingProfileId || ''
  modelSwitchVisible.value = true
}

async function switchModel() {
  if (!props.current || !modelSwitchId.value) return
  modelSwitching.value = true
  try {
    await api.knowledge.changeModel(props.current.id, modelSwitchId.value)
    modelSwitchVisible.value = false
    ElMessage.success('已切换，正在重建索引')
    emit('modelSwitched')
  } catch (e) {
    ElMessage.error(e instanceof Error ? e.message : '切换失败')
  } finally {
    modelSwitching.value = false
  }
}

defineExpose({ openCreate, openRemove, openImport, openModelSwitch })
</script>

<style scoped>
.import-file { display: flex; align-items: center; gap: 10px; width: 100%; min-width: 0; height: 44px; padding: 0 8px 0 12px; border: 1px dashed var(--line-strong); border-radius: var(--radius-sm); color: var(--muted); font-size: 13px; }
.import-file > span { flex: 1; min-width: 0; }
.import-file.picked { border-style: solid; background: var(--surface-2); color: var(--text); }
.import-progress { display: flex; align-items: center; gap: 12px; height: 20px; margin-top: 12px; opacity: 0; transition: opacity var(--dur) var(--ease); }
.import-progress.active { opacity: 1; }
.import-progress .progress-line { flex: 1; }
.import-progress span { flex: none; min-width: 120px; color: var(--text-2); font-size: 12px; text-align: right; font-variant-numeric: tabular-nums; }
</style>
