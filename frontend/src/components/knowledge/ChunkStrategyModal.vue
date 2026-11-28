<template>
  <el-dialog
    :model-value="modelValue"
    :title="`分段策略 · ${kbName || '知识库'}`"
    width="min(760px, 92vw)"
    top="7vh"
    append-to-body
    class="chunk-strategy-dialog"
    @update:model-value="emit('update:modelValue', $event)"
  >
    <div class="dlg-tabs">
      <el-segmented v-model="activeTab" :options="tabOptions" />
    </div>

    <div class="cs-tab-body">
      <!-- Tab 1：分段模式与参数 -->
      <div v-if="activeTab === 'strategy'" class="dlg-stack">
        <div class="dlg-section">
          <div class="dlg-section-head">
            <strong>
              推荐预设
              <el-tooltip content="点击快速填入推荐参数；如需微调可在下方修改，并到第 3 页签试切验证。" placement="top" :show-after="100" popper-style="max-width: 300px">
                <el-icon class="cs-help-ico"><QuestionFilled /></el-icon>
              </el-tooltip>
            </strong>
          </div>
          <div class="cs-presets">
            <el-tooltip content="免费极速，按标题、段落与句号动态收尾（上限 600 字），适合常规手册与规范。" placement="top" :show-after="150" popper-style="max-width: 280px">
              <button type="button" class="cs-preset-btn" :class="{ active: isPreset('smart-600') }" @click="applyPreset('smart-600')">
                <strong>智能结构 · 600字</strong>
                <span class="cs-pill">免费推荐</span>
              </button>
            </el-tooltip>

            <el-tooltip content="通过 Embedding 句窗余弦距离识别话题转折，长篇无标题流水账也能在话题切换处自动断开。" placement="top" :show-after="150" popper-style="max-width: 280px">
              <button type="button" class="cs-preset-btn" :class="{ active: isPreset('semantic') }" @click="applyPreset('semantic')">
                <strong>AI 语义断点</strong>
                <span class="cs-pill is-blue">话题感知</span>
              </button>
            </el-tooltip>

            <el-tooltip content="以 240 字小块精准召回，检索命中时将所属 1200 字完整父块注入大模型上下文。" placement="top" :show-after="150" popper-style="max-width: 280px">
              <button type="button" class="cs-preset-btn" :class="{ active: isPreset('parent-child') }" @click="applyPreset('parent-child')">
                <strong>父子高精度 · 240/1200</strong>
                <span class="cs-pill is-green">小搜大答</span>
              </button>
            </el-tooltip>

            <el-tooltip content="AI 语义断点切分 + Anthropic 风格 AI 上下文摘要增强，适合复杂跨段指代的长文档。" placement="top" :show-after="150" popper-style="max-width: 280px">
              <button type="button" class="cs-preset-btn cs-preset-ai" :class="{ active: isPreset('ultimate-ai') }" @click="applyPreset('ultimate-ai')">
                <strong>终极 AI 增强</strong>
                <span class="cs-pill is-purple">断点 + 摘要</span>
              </button>
            </el-tooltip>
          </div>
        </div>

        <div class="dlg-section">
          <div class="dlg-section-head">
            <strong>分段模式与参数</strong>
            <span>{{ modeBadgeText }}</span>
          </div>

          <div class="cs-mode-wrap">
            <el-segmented v-model="form.mode" :options="modeOptions" class="cs-mode-seg" />
          </div>

          <div v-if="form.mode === 'parent_child'" class="cs-params-grid">
            <div class="cs-param-row">
              <div class="cs-param-head">
                <span class="cs-param-title">
                  父块上下文上限
                  <el-tooltip content="命中后提供给大模型的完整背景块上限，建议 900～1500 字。" placement="top" :show-after="100" popper-style="max-width: 260px">
                    <el-icon class="cs-help-ico"><QuestionFilled /></el-icon>
                  </el-tooltip>
                </span>
                <span class="cs-val-badge">{{ form.parentSize }} 字</span>
              </div>
              <el-slider v-model="form.parentSize" :min="400" :max="4000" :step="100" />
            </div>

            <div class="cs-param-row">
              <div class="cs-param-head">
                <span class="cs-param-title">
                  子块检索粒度
                  <el-tooltip content="专用于向量相似度匹配的小块上限，建议 200～300 字。" placement="top" :show-after="100" popper-style="max-width: 260px">
                    <el-icon class="cs-help-ico"><QuestionFilled /></el-icon>
                  </el-tooltip>
                </span>
                <span class="cs-val-badge">{{ form.childSize }} 字</span>
              </div>
              <el-slider v-model="form.childSize" :min="120" :max="600" :step="20" />
            </div>

            <div class="cs-param-row cs-param-full">
              <div class="cs-param-head">
                <span class="cs-param-title">
                  子块相邻重叠
                  <el-tooltip content="保留相邻子块边界少量重叠，防止句子衔接信息丢失，推荐 20～40 字。" placement="top" :show-after="100" popper-style="max-width: 260px">
                    <el-icon class="cs-help-ico"><QuestionFilled /></el-icon>
                  </el-tooltip>
                </span>
                <span class="cs-val-badge">{{ form.childOverlap }} 字</span>
              </div>
              <el-slider v-model="form.childOverlap" :min="0" :max="150" :step="10" />
            </div>
          </div>

          <div v-else-if="form.mode === 'semantic'" class="cs-params-stack">
            <div class="cs-param-row">
              <div class="cs-param-head">
                <span class="cs-param-title">
                  话题切换灵敏度（百分位阈值）
                  <el-tooltip content="计算相邻句窗的向量余弦距离并按该百分位切分：数值越低切得越细；越高仅在明显话题转换处才断开（推荐 80～90）。" placement="top" :show-after="100" popper-style="max-width: 300px">
                    <el-icon class="cs-help-ico"><QuestionFilled /></el-icon>
                  </el-tooltip>
                </span>
                <span class="cs-val-badge">第 {{ form.semanticThreshold }} 百分位</span>
              </div>
              <el-slider v-model="form.semanticThreshold" :min="50" :max="98" :step="1" />
            </div>

            <div class="cs-params-grid">
              <div class="cs-param-row">
                <div class="cs-param-head">
                  <span class="cs-param-title">
                    单块安全上限
                    <el-tooltip content="同一话题篇幅过长超过此上限时，在完整句末兜底收尾。" placement="top" :show-after="100" popper-style="max-width: 260px">
                      <el-icon class="cs-help-ico"><QuestionFilled /></el-icon>
                    </el-tooltip>
                  </span>
                  <span class="cs-val-badge">{{ form.chunkSize }} 字</span>
                </div>
                <el-slider v-model="form.chunkSize" :min="200" :max="3000" :step="50" />
              </div>

              <div class="cs-param-row">
                <div class="cs-param-head">
                  <span class="cs-param-title">
                    超长兜底重叠
                    <el-tooltip content="仅当触发单块安全上限被迫截断时，保留的句尾上下文重叠。" placement="top" :show-after="100" popper-style="max-width: 260px">
                      <el-icon class="cs-help-ico"><QuestionFilled /></el-icon>
                    </el-tooltip>
                  </span>
                  <span class="cs-val-badge">{{ form.chunkOverlap }} 字</span>
                </div>
                <el-slider v-model="form.chunkOverlap" :min="0" :max="Math.min(240, Math.floor(form.chunkSize / 2))" :step="10" />
              </div>
            </div>
          </div>

          <div v-else class="cs-params-stack">
            <div class="cs-params-grid">
              <div class="cs-param-row">
                <div class="cs-param-head">
                  <span class="cs-param-title">
                    单块长度上限
                    <el-tooltip content="单段最大允许字数（按章节、段落与句号动态收尾，不会硬切断句子），常规建议 400～800 字。" placement="top" :show-after="100" popper-style="max-width: 280px">
                      <el-icon class="cs-help-ico"><QuestionFilled /></el-icon>
                    </el-tooltip>
                  </span>
                  <span class="cs-val-badge">{{ form.chunkSize }} 字</span>
                </div>
                <el-slider v-model="form.chunkSize" :min="200" :max="2000" :step="50" />
              </div>

              <div class="cs-param-row">
                <div class="cs-param-head">
                  <span class="cs-param-title">
                    相邻重叠窗口
                    <el-tooltip content="相邻切片保留少许重叠句尾以维持语义连续性，推荐为单块上限的 10%～15%。" placement="top" :show-after="100" popper-style="max-width: 260px">
                      <el-icon class="cs-help-ico"><QuestionFilled /></el-icon>
                    </el-tooltip>
                  </span>
                  <span class="cs-val-badge">{{ form.chunkOverlap }} 字 · {{ Math.round((form.chunkOverlap / Math.max(1, form.chunkSize)) * 100) }}%</span>
                </div>
                <el-slider v-model="form.chunkOverlap" :min="0" :max="Math.min(400, Math.floor(form.chunkSize / 2))" :step="10" />
              </div>
            </div>

            <div v-if="form.mode === 'custom'" class="cs-custom-sep">
              <label class="cs-field-label">
                分隔符优先级
                <el-tooltip content="按从高到低优先级递归切分，支持 \n\n、\n、---、。 等，用逗号或换行分隔。" placement="top" :show-after="100" popper-style="max-width: 280px">
                  <el-icon class="cs-help-ico"><QuestionFilled /></el-icon>
                </el-tooltip>
              </label>
              <div class="cs-sep-bar">
                <el-input
                  v-model="separatorsText"
                  placeholder="例如：\n\n, \n, 。"
                  @change="syncSeparatorsFromText"
                />
                <div class="cs-sep-quick">
                  <button type="button" @click="appendSep('---')">+ ---</button>
                  <button type="button" @click="appendSep('\\n\\n')">+ \n\n</button>
                  <button type="button" @click="appendSep('。')">+ 。</button>
                </div>
              </div>
            </div>
          </div>

          <div class="cs-switches-grid">
            <div class="cs-switch-card">
              <span class="cs-switch-label">
                注入章节路径标题
                <el-tooltip content="在切片顶部自动加上【文档名 > 一级标题 > 二级标题】，避免脱离上下文丢失主语。" placement="top" :show-after="100" popper-style="max-width: 260px">
                  <el-icon class="cs-help-ico"><QuestionFilled /></el-icon>
                </el-tooltip>
              </span>
              <el-switch v-model="form.prependTitle" />
            </div>

            <div class="cs-switch-card">
              <span class="cs-switch-label">
                清理空行与表头保护
                <el-tooltip content="清除多余空行和不可见字符；保护代码块完整，表格跨块切分时自动重复表头。" placement="top" :show-after="100" popper-style="max-width: 260px">
                  <el-icon class="cs-help-ico"><QuestionFilled /></el-icon>
                </el-tooltip>
              </span>
              <el-switch v-model="form.cleanWhitespace" />
            </div>
          </div>
        </div>
      </div>

      <!-- Tab 2：AI 上下文与生效 -->
      <div v-else-if="activeTab === 'ai'" class="dlg-stack">
        <div class="dlg-section">
          <div class="dlg-section-head">
            <strong>
              AI 上下文摘要增强
              <el-tooltip content="Anthropic Contextual Retrieval 方案：入库时调用 Chat 模型结合全文生成 30～70 字背景定位并拼入切片顶部；父子模式下会按父块去重以节省 Token，不可用时自动优雅跳过。" placement="top" :show-after="100" popper-style="max-width: 320px">
                <el-icon class="cs-help-ico"><QuestionFilled /></el-icon>
              </el-tooltip>
            </strong>
            <span>{{ form.contextualEnrich ? '已开启' : '未开启' }}</span>
          </div>

          <div class="cs-switch-card is-featured">
            <span class="cs-switch-label">
              启用 AI 上下文定位摘要
              <el-tooltip content="大幅解决片段内出现“它 / 该套餐 / 上述规则”导致的语义漏召回问题。" placement="top" :show-after="100" popper-style="max-width: 260px">
                <el-icon class="cs-help-ico"><QuestionFilled /></el-icon>
              </el-tooltip>
            </span>
            <el-switch v-model="form.contextualEnrich" />
          </div>

          <div v-if="form.contextualEnrich" class="cs-model-picker">
            <label class="cs-field-label">摘要生成 Chat 模型</label>
            <el-select v-model="form.contextualProfileId" placeholder="自动使用系统辅助 / 默认 Chat 模型" clearable style="width: 100%">
              <el-option label="自动使用系统辅助 / 默认 Chat 模型" value="" />
              <el-option v-for="m in chatModels || []" :key="m.id" :label="`${m.name} · ${m.model}`" :value="m.id" />
            </el-select>
          </div>
        </div>

        <div class="dlg-section">
          <div class="dlg-section-head">
            <strong>策略生效范围</strong>
            <span>共 {{ documents.length }} 篇已有文档</span>
          </div>

          <div class="cs-scope-cards">
            <el-tooltip content="只保存配置供后续新上传文档使用，已有文档保持当前切片不变，零即时费用。" placement="top" :show-after="150" popper-style="max-width: 280px">
              <button type="button" class="cs-scope-card" :class="{ active: !reindexOnSave }" @click="reindexOnSave = false">
                <i class="cs-radio-dot" />
                <strong>仅对后续新文档生效</strong>
              </button>
            </el-tooltip>

            <el-tooltip :content="`将本库全部 ${documents.length} 篇已有文档重新切分并生成向量（若启用 AI 语义或上下文增强将产生相应调用开销）。`" placement="top" :show-after="150" popper-style="max-width: 280px">
              <button type="button" class="cs-scope-card is-warn" :class="{ active: reindexOnSave }" @click="reindexOnSave = true">
                <i class="cs-radio-dot" />
                <strong>保存并立即重建已有文档</strong>
              </button>
            </el-tooltip>
          </div>
        </div>
      </div>

      <!-- Tab 3：试切预览 -->
      <div v-else class="dlg-stack">
        <div class="dlg-section">
          <div class="cs-preview-toolbar">
            <el-segmented v-model="previewSource" :options="sourceOptions" size="small" />
            <el-select v-if="previewSource === 'doc'" v-model="previewDocId" size="small" placeholder="选择文档" style="flex: 1; min-width: 160px">
              <el-option v-for="d in documents" :key="d.id" :label="d.name" :value="d.id" />
            </el-select>
            <div v-else-if="previewSource === 'file'" class="cs-file-pick">
              <el-upload :show-file-list="false" :auto-upload="false" accept=".txt,.md,.pdf,.docx" :on-change="onPickPreviewFile">
                <el-button size="small">选择文件</el-button>
              </el-upload>
              <span class="muted">{{ previewFile?.name || 'TXT / MD / PDF / DOCX' }}</span>
            </div>
            <span v-else class="spacer" />
            <el-tooltip v-if="isAIModeEnabled" content="勾选后将在试切时真实请求 Embedding / Chat 模型（仅前 12 处生成摘要）" placement="top" :show-after="100" popper-style="max-width: 260px">
              <el-checkbox v-model="runAIPreview" size="small">真实调用 AI</el-checkbox>
            </el-tooltip>
            <el-button type="primary" size="small" :loading="previewing" @click="runPreview">立即试切</el-button>
          </div>

          <el-input
            v-if="previewSource === 'sample'"
            v-model="sampleText"
            type="textarea"
            :rows="4"
            resize="vertical"
            placeholder="输入或粘贴测试文本…"
            class="cs-sample-input"
          />
        </div>

        <div class="dlg-section">
          <div class="dlg-section-head">
            <strong>试切结果</strong>
            <span v-if="previewResult">{{ previewResult.documentName }} · {{ previewResult.totalChunks }} 段</span>
          </div>

          <div v-if="previewResult" class="cs-kpi-strip">
            <div><span>总片段</span><strong>{{ previewResult.totalChunks }}</strong></div>
            <div><span>均长</span><strong>{{ previewResult.avgChars }} 字</strong></div>
            <div><span>区间</span><strong>{{ previewResult.minChars }}～{{ previewResult.maxChars }} 字</strong></div>
            <div v-if="previewResult.parentCount"><span>父块</span><strong>{{ previewResult.parentCount }} 个</strong></div>
            <div v-else><span>模式</span><strong>{{ modeBadgeText }}</strong></div>
          </div>

          <div v-if="previewResult?.aiApplied?.note" class="cs-ai-note">
            {{ previewResult.aiApplied.note }}
          </div>

          <div v-loading="previewing" class="cs-preview-list">
            <template v-if="previewResult?.chunks?.length">
              <article v-for="item in previewResult.chunks" :key="item.index" class="cs-chunk-item">
                <div class="cs-chunk-head">
                  <div class="cs-chunk-badges">
                    <span class="cs-badge-idx">#{{ item.index + 1 }}</span>
                    <span v-if="item.mode === 'semantic'" class="cs-badge-sem">AI语义</span>
                    <span v-if="item.heading" class="cs-badge-head" :title="item.heading">{{ item.heading }}</span>
                    <span v-if="item.mode === 'parent_child'" class="cs-badge-pc">父块 #{{ (item.parentIndex ?? 0) + 1 }}</span>
                  </div>
                  <span class="cs-char-count">{{ item.charCount }} 字</span>
                </div>
                <div v-if="item.contextSummary" class="cs-ctx-box">
                  <strong>AI 上下文：</strong>{{ item.contextSummary }}
                </div>
                <pre class="cs-chunk-content">{{ item.content }}</pre>
                <div v-if="item.parentContent" class="cs-parent-wrap">
                  <button type="button" class="cs-parent-toggle" @click="toggleParent(item.index)">
                    {{ expandedParents.has(item.index) ? '▾ 收起父块上下文' : '▸ 查看完整父块（' + item.parentContent.length + ' 字）' }}
                  </button>
                  <pre v-if="expandedParents.has(item.index)" class="cs-parent-content">{{ item.parentContent }}</pre>
                </div>
              </article>
              <p v-if="previewResult.previewLimited" class="muted cs-limit-tip">仅展示前 120 个分块。</p>
            </template>
            <div v-else-if="!previewing" class="cs-empty-preview">
              点击上方「立即试切」查看分块结果
            </div>
          </div>
        </div>
      </div>
    </div>

    <template #footer>
      <div class="cs-footer">
        <span class="cs-footer-summary" :title="modeSummary">{{ modeSummary }}</span>
        <div class="cs-footer-actions">
          <el-button v-if="activeTab !== 'preview'" @click="activeTab = 'preview'">去试切</el-button>
          <el-button @click="emit('update:modelValue', false)">取消</el-button>
          <el-button type="primary" :loading="saving" @click="save">
            {{ reindexOnSave ? '保存并重建' : '保存策略' }}
          </el-button>
        </div>
      </div>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { QuestionFilled } from '@element-plus/icons-vue'
import { ElMessage, type UploadFile } from 'element-plus'
import { api, defaultChunkSettings } from '@/api'
import type { ChunkPreviewResponse, KnowledgeChunkSettings, KnowledgeDocument, ModelProfile } from '@/types'

const props = defineProps<{
  modelValue: boolean
  kbId: string
  kbName: string
  initialSettings?: KnowledgeChunkSettings
  documents: KnowledgeDocument[]
  chatModels?: ModelProfile[]
}>()

const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  saved: [payload: { chunkSettings: KnowledgeChunkSettings; requeuedDocuments: number }]
}>()

const activeTab = ref<'strategy' | 'ai' | 'preview'>('strategy')
const tabOptions = [
  { label: '1. 分段与参数', value: 'strategy' },
  { label: '2. AI 增强与生效', value: 'ai' },
  { label: '3. 试切预览', value: 'preview' },
]
const modeOptions = [
  { label: '智能结构', value: 'smart' },
  { label: 'AI 语义断点', value: 'semantic' },
  { label: '父子分段', value: 'parent_child' },
  { label: '自定义', value: 'custom' },
]

const form = reactive<KnowledgeChunkSettings>(defaultChunkSettings())
const separatorsText = ref('\\n\\n, \\n')
const reindexOnSave = ref(false)
const saving = ref(false)
const runAIPreview = ref(true)

const previewSource = ref<'sample' | 'doc' | 'file'>('sample')
const sourceOptions = computed(() => [
  { label: '示例文本', value: 'sample' },
  { label: `文档 (${props.documents.length})`, value: 'doc', disabled: !props.documents.length },
  { label: '本地文件', value: 'file' },
])
const previewDocId = ref('')
const previewFile = ref<File | null>(null)
const sampleText = ref(`用户购买基础版算力套餐后 7 个自然日内若未消耗任何额度，可在人工接管台提交工单申请全额退款。审核通过后资金将在 1～3 个工作日原路退回原支付渠道。如超过 48 小时未到账请提供支付交易流水号联系人工客服排查。
当调用开放接口返回 401 状态码时请先检查鉴权请求头配置。您需要确认 Authorization 请求头中是否完整携带了有效的 Bearer 密钥并核对有效期。若刷新应用密钥后依然接口报错建议重新生成访问令牌再试。

## 阶梯退费标准表
| 套餐类型 | 已消耗比例 | 可退比例 | 到账时效 |
| --- | --- | --- | --- |
| 基础版 | 0% | 100% | 1-3个工作日 |
| 专业版 | <30% | 70% | 1-3个工作日 |`)

const previewing = ref(false)
const previewResult = ref<ChunkPreviewResponse | null>(null)
const expandedParents = ref<Set<number>>(new Set())
const lastPreviewSignature = ref('')

const isAIModeEnabled = computed(() => form.mode === 'semantic' || form.contextualEnrich)

const escapeSep = (s: string) => s.replace(/\n/g, '\\n').replace(/\r/g, '\\r').replace(/\t/g, '\\t')
const unescapeSep = (s: string) => s.replace(/\\n/g, '\n').replace(/\\r/g, '\r').replace(/\\t/g, '\t')

function syncTextFromForm() {
  separatorsText.value = (form.separators || ['\n\n', '\n']).map(escapeSep).join(', ')
}
function syncSeparatorsFromText() {
  const parts = separatorsText.value.split(/[,\n]+/).map(s => unescapeSep(s.trim())).filter(Boolean)
  form.separators = parts.length ? parts : ['\n\n', '\n']
}

const modeBadgeText = computed(() => {
  if (form.mode === 'semantic') return 'AI 语义断点'
  if (form.mode === 'parent_child') return '父子分段'
  if (form.mode === 'custom') return '自定义'
  return '智能结构'
})

const modeSummary = computed(() => {
  const ctxSuffix = form.contextualEnrich ? ' + AI上下文' : ''
  if (form.mode === 'semantic') return `AI语义 (${form.semanticThreshold}%)${ctxSuffix}`
  if (form.mode === 'parent_child') return `父子 ${form.childSize}/${form.parentSize}字${ctxSuffix}`
  if (form.mode === 'custom') return `自定义 · ${form.chunkSize}字${ctxSuffix}`
  return `智能结构 · ${form.chunkSize}字${ctxSuffix}`
})

function isPreset(key: 'smart-600' | 'semantic' | 'parent-child' | 'ultimate-ai') {
  if (key === 'smart-600') return form.mode === 'smart' && !form.contextualEnrich && form.chunkSize === 600
  if (key === 'semantic') return form.mode === 'semantic' && !form.contextualEnrich
  if (key === 'parent-child') return form.mode === 'parent_child' && !form.contextualEnrich
  return form.mode === 'semantic' && form.contextualEnrich
}

function applyPreset(key: 'smart-600' | 'semantic' | 'parent-child' | 'ultimate-ai') {
  if (key === 'smart-600') {
    Object.assign(form, { ...defaultChunkSettings(), mode: 'smart', chunkSize: 600, chunkOverlap: 80, contextualEnrich: false })
  } else if (key === 'semantic') {
    Object.assign(form, { ...defaultChunkSettings(), mode: 'semantic', semanticThreshold: 85, chunkSize: 800, chunkOverlap: 40, contextualEnrich: false })
  } else if (key === 'parent-child') {
    Object.assign(form, { ...defaultChunkSettings(), mode: 'parent_child', parentSize: 1200, childSize: 240, childOverlap: 30, contextualEnrich: false })
  } else {
    Object.assign(form, { ...defaultChunkSettings(), mode: 'semantic', semanticThreshold: 85, chunkSize: 800, chunkOverlap: 40, contextualEnrich: true })
  }
  syncTextFromForm()
  ElMessage.success(`已套用「${modeBadgeText.value}」预设`)
}

function appendSep(token: string) {
  const cur = separatorsText.value.trim()
  separatorsText.value = cur ? `${cur}, ${token}` : token
  syncSeparatorsFromText()
}

function toggleParent(idx: number) {
  const next = new Set(expandedParents.value)
  if (next.has(idx)) next.delete(idx)
  else next.add(idx)
  expandedParents.value = next
}

function onPickPreviewFile(uploadFile: UploadFile) {
  if (uploadFile.raw) {
    previewFile.value = uploadFile.raw
    void runPreview()
  }
}

function currentSettingsPayload(): KnowledgeChunkSettings {
  if (form.mode === 'custom') syncSeparatorsFromText()
  return {
    mode: form.mode,
    chunkSize: form.chunkSize,
    chunkOverlap: form.chunkOverlap,
    parentSize: form.parentSize,
    childSize: form.childSize,
    childOverlap: form.childOverlap,
    semanticThreshold: form.semanticThreshold,
    separators: [...(form.separators || ['\n\n', '\n'])],
    prependTitle: form.prependTitle,
    cleanWhitespace: form.cleanWhitespace,
    contextualEnrich: form.contextualEnrich,
    contextualProfileId: form.contextualProfileId || '',
  }
}

async function runPreview() {
  if (!props.kbId) return
  if (previewSource.value === 'doc' && !previewDocId.value) {
    ElMessage.warning('请先选择一篇文档')
    return
  }
  if (previewSource.value === 'file' && !previewFile.value) {
    ElMessage.warning('请先选择本地文件')
    return
  }
  if (previewSource.value === 'sample' && !sampleText.value.trim()) {
    ElMessage.warning('请输入测试文本')
    return
  }
  previewing.value = true
  expandedParents.value = new Set()
  try {
    const chunkSettings = currentSettingsPayload()
    const runAI = isAIModeEnabled.value && runAIPreview.value
    lastPreviewSignature.value = JSON.stringify({ chunkSettings, previewSource: previewSource.value, previewDocId: previewDocId.value, runAI })
    if (previewSource.value === 'doc') {
      previewResult.value = await api.knowledge.previewChunks(props.kbId, { documentId: previewDocId.value, chunkSettings, runAI })
    } else if (previewSource.value === 'file' && previewFile.value) {
      previewResult.value = await api.knowledge.previewChunks(props.kbId, { file: previewFile.value, chunkSettings, runAI })
    } else {
      previewResult.value = await api.knowledge.previewChunks(props.kbId, { sampleText: sampleText.value, fileName: '示例文档.md', chunkSettings, runAI })
    }
  } catch (e) {
    ElMessage.error(e instanceof Error ? e.message : '试切预览失败')
  } finally {
    previewing.value = false
  }
}

watch(activeTab, (tab) => {
  if (tab !== 'preview') return
  const sig = JSON.stringify({ chunkSettings: currentSettingsPayload(), previewSource: previewSource.value, previewDocId: previewDocId.value, runAI: isAIModeEnabled.value && runAIPreview.value })
  if ((!isAIModeEnabled.value && sig !== lastPreviewSignature.value) || !previewResult.value) {
    if (previewSource.value !== 'file' || previewFile.value) void runPreview()
  }
})

async function save() {
  if (!props.kbId) return
  saving.value = true
  try {
    const payload = currentSettingsPayload()
    const res = await api.knowledge.updateChunkSettings(props.kbId, payload, reindexOnSave.value)
    ElMessage.success(reindexOnSave.value && res.requeuedDocuments > 0
      ? `分段策略已保存，已将 ${res.requeuedDocuments} 篇文档加入重建队列`
      : '分段策略已保存')
    emit('saved', { chunkSettings: res.chunkSettings, requeuedDocuments: res.requeuedDocuments })
    emit('update:modelValue', false)
  } catch (e) {
    ElMessage.error(e instanceof Error ? e.message : '保存失败')
  } finally {
    saving.value = false
  }
}

watch(() => props.modelValue, (open) => {
  if (!open) return
  activeTab.value = 'strategy'
  Object.assign(form, defaultChunkSettings(), props.initialSettings || {})
  syncTextFromForm()
  reindexOnSave.value = false
  previewResult.value = null
  lastPreviewSignature.value = ''
  previewDocId.value = props.documents[0]?.id || ''
  previewSource.value = props.documents.length ? 'doc' : 'sample'
})
</script>

<style scoped>
.cs-tab-body {
  max-height: 62vh;
  overflow-y: auto;
  padding-right: 4px;
}

.cs-help-ico {
  font-size: 13.5px;
  color: #64748b;
  cursor: help;
  vertical-align: -2px;
  transition: color 0.15s ease;
}
.cs-help-ico:hover { color: #7dd3fc; }

.cs-presets {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px;
}
.cs-preset-btn {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 11px 14px;
  border: 1px solid rgba(148, 163, 184, 0.2);
  border-radius: 10px;
  background: rgba(15, 23, 42, 0.65);
  text-align: left;
  cursor: pointer;
  transition: border-color 0.16s ease, background 0.16s ease, box-shadow 0.16s ease;
}
.cs-preset-btn:hover { border-color: rgba(56, 189, 248, 0.55); background: rgba(14, 116, 144, 0.12); }
.cs-preset-btn.active { border-color: #38bdf8; background: rgba(56, 189, 248, 0.12); box-shadow: 0 0 0 1px rgba(56, 189, 248, 0.35); }
.cs-preset-ai.active { border-color: #a78bfa; background: rgba(139, 92, 246, 0.14); box-shadow: 0 0 0 1px rgba(167, 139, 250, 0.35); }
.cs-preset-btn strong { color: #f1f5f9; font-size: 13px; font-weight: 600; }
.cs-preset-btn.active strong { color: #7dd3fc; }
.cs-preset-ai.active strong { color: #ddd6fe; }
.cs-pill {
  flex: none;
  padding: 2px 8px;
  border-radius: 999px;
  background: rgba(148, 163, 184, 0.16);
  color: #cbd5e1;
  font-size: 11px;
  font-weight: 500;
}
.cs-pill.is-blue { background: rgba(56, 189, 248, 0.16); color: #7dd3fc; }
.cs-pill.is-green { background: rgba(52, 211, 153, 0.16); color: #6ee7b7; }
.cs-pill.is-purple { background: rgba(167, 139, 250, 0.2); color: #ddd6fe; }

.cs-mode-wrap { margin-bottom: 14px; }
.cs-mode-seg { width: 100%; }

.cs-params-stack { display: flex; flex-direction: column; gap: 12px; }
.cs-params-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; }
.cs-param-full { grid-column: 1 / -1; }
.cs-param-row {
  padding: 10px 14px 6px;
  border-radius: 10px;
  border: 1px solid rgba(148, 163, 184, 0.14);
  background: rgba(8, 14, 28, 0.55);
}
.cs-param-head { display: flex; align-items: center; justify-content: space-between; gap: 10px; margin-bottom: 2px; }
.cs-param-title { display: inline-flex; align-items: center; gap: 6px; font-size: 13px; color: #e2e8f0; font-weight: 600; }
.cs-val-badge {
  padding: 2px 8px;
  border-radius: 999px;
  background: rgba(56, 189, 248, 0.14);
  color: #7dd3fc;
  font-size: 12px;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
}

.cs-custom-sep { display: flex; flex-direction: column; gap: 6px; }
.cs-field-label { display: inline-flex; align-items: center; gap: 6px; font-size: 12.5px; font-weight: 600; color: #cbd5e1; margin-bottom: 4px; }
.cs-sep-bar { display: flex; align-items: center; gap: 8px; }
.cs-sep-quick { display: flex; align-items: center; gap: 6px; flex: none; }
.cs-sep-quick button {
  padding: 5px 9px;
  border-radius: 6px;
  border: 1px solid rgba(148, 163, 184, 0.28);
  background: rgba(15, 23, 42, 0.8);
  color: #7dd3fc;
  font-size: 12px;
  cursor: pointer;
  white-space: nowrap;
}
.cs-sep-quick button:hover { border-color: #38bdf8; }

.cs-switches-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px;
  margin-top: 12px;
}
.cs-switch-card {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 10px 14px;
  border-radius: 10px;
  border: 1px solid rgba(148, 163, 184, 0.16);
  background: rgba(8, 14, 28, 0.55);
}
.cs-switch-label { display: inline-flex; align-items: center; gap: 6px; font-size: 13px; color: #e2e8f0; font-weight: 500; }
.cs-switch-card.is-featured { border-color: rgba(167, 139, 250, 0.28); background: rgba(139, 92, 246, 0.08); }
.cs-switch-card.is-featured .cs-switch-label { color: #ddd6fe; font-weight: 600; }
.cs-model-picker { margin-top: 12px; }

.cs-scope-cards { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px; }
.cs-scope-card {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 12px 14px;
  border-radius: 10px;
  border: 1px solid rgba(148, 163, 184, 0.2);
  background: rgba(10, 17, 32, 0.72);
  text-align: left;
  cursor: pointer;
  transition: all 0.16s ease;
}
.cs-scope-card:hover { border-color: rgba(56, 189, 248, 0.45); }
.cs-scope-card.active { border-color: #38bdf8; background: rgba(56, 189, 248, 0.1); }
.cs-scope-card.is-warn.active { border-color: #fbbf24; background: rgba(251, 191, 36, 0.08); }
.cs-scope-card strong { font-size: 13px; color: #f1f5f9; }
.cs-radio-dot {
  width: 14px;
  height: 14px;
  border-radius: 50%;
  border: 2px solid rgba(148, 163, 184, 0.45);
  flex: none;
}
.cs-scope-card.active .cs-radio-dot { border-color: #38bdf8; background: radial-gradient(circle, #38bdf8 45%, transparent 50%); }
.cs-scope-card.is-warn.active .cs-radio-dot { border-color: #fbbf24; background: radial-gradient(circle, #fbbf24 45%, transparent 50%); }

.cs-preview-toolbar { display: flex; flex-wrap: wrap; align-items: center; gap: 10px; }
.spacer { flex: 1; }
.cs-file-pick { display: flex; align-items: center; gap: 8px; flex: 1; font-size: 12px; }
.cs-sample-input { margin-top: 10px; }
.cs-sample-input :deep(textarea) { font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace; font-size: 12.5px; }

.cs-kpi-strip {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  border: 1px solid rgba(56, 189, 248, 0.22);
  border-radius: 10px;
  background: rgba(10, 17, 32, 0.72);
  margin-bottom: 10px;
  overflow: hidden;
}
.cs-kpi-strip > div { padding: 8px 12px; border-left: 1px solid rgba(148, 163, 184, 0.14); }
.cs-kpi-strip > div:first-child { border-left: 0; }
.cs-kpi-strip span { display: block; font-size: 11px; color: #94a3b8; }
.cs-kpi-strip strong { display: block; margin-top: 2px; font-size: 14px; color: #7dd3fc; font-variant-numeric: tabular-nums; }

.cs-ai-note { margin-bottom: 10px; padding: 7px 11px; border-radius: 8px; background: rgba(56, 189, 248, 0.08); border: 1px solid rgba(56, 189, 248, 0.24); color: #bae6fd; font-size: 12px; }

.cs-preview-list { display: flex; flex-direction: column; gap: 10px; min-height: 180px; }
.cs-chunk-item {
  padding: 12px 14px;
  border-radius: 10px;
  border: 1px solid rgba(148, 163, 184, 0.2);
  background: rgba(8, 14, 28, 0.85);
}
.cs-chunk-head { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 8px; margin-bottom: 8px; }
.cs-chunk-badges { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; min-width: 0; }
.cs-badge-idx { padding: 2px 8px; border-radius: 999px; background: rgba(56, 189, 248, 0.16); color: #7dd3fc; font-size: 11px; font-weight: 700; }
.cs-badge-sem { padding: 2px 8px; border-radius: 6px; background: rgba(14, 165, 233, 0.2); color: #38bdf8; font-size: 11px; font-weight: 600; }
.cs-badge-head { padding: 2px 8px; border-radius: 6px; background: rgba(167, 139, 250, 0.16); color: #ddd6fe; font-size: 11px; max-width: 280px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.cs-badge-pc { padding: 2px 8px; border-radius: 6px; background: rgba(52, 211, 153, 0.16); color: #6ee7b7; font-size: 11px; }
.cs-char-count { font-size: 12px; color: #94a3b8; font-variant-numeric: tabular-nums; flex: none; }
.cs-ctx-box {
  margin-bottom: 8px;
  padding: 7px 10px;
  border-radius: 7px;
  background: rgba(139, 92, 246, 0.12);
  border: 1px solid rgba(167, 139, 250, 0.3);
  color: #e9d5ff;
  font-size: 12px;
  line-height: 1.5;
}
.cs-ctx-box strong { color: #c4b5fd; }
.cs-chunk-content {
  margin: 0;
  white-space: pre-wrap;
  word-break: break-word;
  font-family: inherit;
  font-size: 12.5px;
  line-height: 1.6;
  color: #e2e8f0;
}
.cs-parent-wrap { margin-top: 8px; padding-top: 8px; border-top: 1px dashed rgba(148, 163, 184, 0.18); }
.cs-parent-toggle { padding: 0; border: 0; background: none; color: #34d399; font-size: 12px; cursor: pointer; }
.cs-parent-toggle:hover { text-decoration: underline; }
.cs-parent-content {
  margin: 8px 0 0;
  padding: 9px 11px;
  border-radius: 8px;
  background: rgba(16, 185, 129, 0.08);
  border: 1px solid rgba(52, 211, 153, 0.25);
  white-space: pre-wrap;
  word-break: break-word;
  font-family: inherit;
  font-size: 12px;
  line-height: 1.55;
  color: #a7f3d0;
}
.cs-empty-preview, .cs-limit-tip { text-align: center; padding: 28px 12px; color: #94a3b8; font-size: 12.5px; }

.cs-footer { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 12px; width: 100%; }
.cs-footer-summary { color: #94a3b8; font-size: 12px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; max-width: 380px; }
.cs-footer-actions { display: flex; align-items: center; gap: 8px; margin-left: auto; }

@media (max-width: 700px) {
  .cs-presets, .cs-params-grid, .cs-switches-grid, .cs-scope-cards, .cs-kpi-strip { grid-template-columns: 1fr; }
}
</style>
