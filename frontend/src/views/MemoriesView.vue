<template>
  <div class="memory-universe-page">
    <!-- 1. 全屏沉浸 3D 记忆星图主舞台 -->
    <MemoryConstellation3D
      ref="constellationRef"
      :subjects="subjects"
      :selected-id="selectedSubject?.id"
      @select="selectSubject"
    />

    <!-- 2. 左上角 HUD 浮岛 -->
    <div class="hud-top-left">
      <div class="hud-card mem-brand-bar">
        <span class="mem-brand-title">
          <i class="mem-dot" />
          <strong>记忆星图</strong>
        </span>
        <div class="mem-top-actions">
          <el-tooltip content="刷新人物星图" placement="bottom">
            <button type="button" class="hud-icon-btn" :class="{ spinning: subjectsLoading }" @click="loadSubjects">
              <el-icon><Refresh /></el-icon>
            </button>
          </el-tooltip>
        </div>
      </div>

      <div class="hud-card mem-stats-strip">
        <span><b>{{ subjects.length }}</b> 人物</span>
        <span><b>{{ closeOrFamiliarCount }}</b> 老铁/熟人</span>
        <span><b>{{ unionCount }}</b> UnionID</span>
        <span><b>{{ crossBotCount }}</b> 跨Bot</span>
      </div>
    </div>

    <!-- 3. 顶部居中 HUD 搜索与关系筛选舱 -->
    <div class="hud-top-center">
      <div class="hud-card filter-capsule">
        <el-input
          v-model="subjectQuery"
          placeholder="搜索人物昵称 / 档案 / OpenID…"
          :prefix-icon="Search"
          clearable
          size="small"
          class="capsule-search"
          @change="loadSubjects"
        />
        <span class="capsule-sep" />
        <el-select v-model="stageFilter" size="small" class="capsule-select" @change="loadSubjects">
          <el-option v-for="opt in stageOptions" :key="opt.value" :value="opt.value" :label="opt.label" />
        </el-select>
        <el-select v-model="botFilter" clearable placeholder="全部机器人" size="small" class="capsule-select" @change="loadSubjects">
          <el-option v-for="b in catalog.bots" :key="b.id" :label="b.name" :value="b.id" />
        </el-select>
      </div>
    </div>

    <!-- 4. 左下角轨道图例条 -->
    <aside class="hud-card hud-bottom-left">
      <span><i style="background: #fbbf24" />老铁内环</span>
      <span><i style="background: #34d399" />熟人</span>
      <span><i style="background: #38bdf8" />脸熟</span>
      <span><i style="background: #818cf8" />初识外环</span>
      <span><i class="ring-dot" />金环 UnionID</span>
    </aside>

    <!-- 5. 右侧全息人物检视舱 -->
    <Transition name="hud-slide-right">
      <aside v-if="selectedSubject && inspectorOpen" class="hud-inspector">
        <header class="inspector-head">
          <div class="inspector-title">
            <strong>{{ selectedSubject.displayName || '未命名用户' }}</strong>
            <span class="stage-pill" :class="'stage-' + selectedSubject.relationshipStage">{{ stageLabel[selectedSubject.relationshipStage] }}</span>
          </div>
          <div class="inspector-actions">
            <el-button size="small" :loading="reflecting" @click="reflectNow">反思</el-button>
            <el-button size="small" :disabled="subjects.length < 2" @click="openMergeDialog">合并</el-button>
            <el-button size="small" type="danger" plain @click="clearSubjectProfile">清空</el-button>
            <el-button size="small" text @click="inspectorOpen = false">收起</el-button>
          </div>
        </header>

        <div class="inspector-body">
          <SubjectProfileSection
            compact
            :subject="selectedSubject"
            v-model:profile-tab="profileTab"
            v-model:profile-draft="profileDraft"
            :profile-saved="profileSaved"
            :profile-saving="profileSaving"
            :profile-tokens="profileTokens"
            @save-profile="saveProfile"
            @unlink="unlinkIdentity"
          />
          <SubjectMemoriesTable
            compact
            :memories="memories"
            :loading="memoriesLoading"
            v-model:query="memoryQuery"
            :selected-ids="selectedIds"
            :deleting="deleting"
            @search="loadSubjectMemories"
            @selection-change="selectRows"
            @bulk-delete="deleteSelected('memories', '用户记忆')"
            @edit="editMemory"
            @remove="removeMemory"
          />
        </div>
      </aside>
    </Transition>

    <!-- 6. 底部居中 HUD Dock -->
    <div class="hud-bottom-dock">
      <div class="hud-card dock-bar">
        <div class="dock-seg">
          <button type="button" class="dock-btn" @click="constellationRef?.resetCamera()">重置视角</button>
          <button
            v-if="selectedSubject"
            type="button"
            class="dock-btn"
            :class="{ active: inspectorOpen }"
            @click="inspectorOpen = !inspectorOpen"
          >
            {{ inspectorOpen ? '收起档案' : `档案 · ${selectedSubject.displayName || '当前人物'}` }}
          </button>
        </div>
        <span class="dock-sep" />
        <div class="dock-seg">
          <button type="button" class="dock-btn" :class="{ active: drawerOpen && drawerTab === 'table' }" @click="openDrawer('table')">
            人物表格
            <em v-if="subjects.length" class="dock-badge soft">{{ subjects.length }}</em>
          </button>
          <button type="button" class="dock-btn" :class="{ active: drawerOpen && drawerTab === 'group' }" @click="openDrawer('group')">
            群情景记忆
          </button>
          <button type="button" class="dock-btn" :class="{ active: drawerOpen && drawerTab === 'proactive' }" @click="openDrawer('proactive')">
            主动关怀
            <em v-if="pendingProactiveCount" class="dock-badge">{{ pendingProactiveCount }}</em>
          </button>
        </div>
      </div>
    </div>

    <!-- 7. 全息管理抽屉 -->
    <el-drawer v-model="drawerOpen" title="记忆中枢 · 明细管理" size="min(1020px, 94vw)" append-to-body>
      <div class="drawer-shell">
        <div class="drawer-top-bar">
          <el-segmented v-model="drawerTab" :options="drawerTabOptions" @change="onDrawerTabChange" />
          <span class="spacer" />
          <el-button :icon="Refresh" :loading="isDrawerLoading" @click="onDrawerTabChange">刷新</el-button>
        </div>

        <div v-if="drawerTab === 'table'" class="drawer-tab-pane">
          <div class="toolbar">
            <el-input v-model="subjectQuery" placeholder="搜索人物昵称、档案或 OpenID" :prefix-icon="Search" clearable style="width: 240px" @change="loadSubjects" />
            <el-select v-model="stageFilter" style="width: 144px" @change="loadSubjects">
              <el-option v-for="opt in stageOptions" :key="opt.value" :value="opt.value" :label="opt.label" />
            </el-select>
            <el-select v-model="botFilter" clearable placeholder="全部机器人" style="width: 164px" @change="loadSubjects">
              <el-option v-for="b in catalog.bots" :key="b.id" :label="b.name" :value="b.id" />
            </el-select>
            <span class="spacer" />
            <el-button type="danger" plain :style="{ visibility: selectedIds.length ? 'visible' : 'hidden' }" :loading="deleting" @click="deleteSelected('memories', '用户记忆')">
              删除选中的 {{ selectedIds.length }} 条
            </el-button>
          </div>

          <div class="subject-layout fill">
            <aside class="panel subject-list" v-loading="subjectsLoading">
              <EmptyState v-if="!subjects.length" compact mood="sleepy" title="还没有人物档案" description="机器人和群友互动后，会自动沉淀全局人物与记忆。" />
              <ul v-else class="subject-items">
                <li v-for="s in subjects" :key="s.id" :class="{ active: selectedSubject?.id === s.id }" @click="selectSubject(s, false)">
                  <div class="subject-item-top">
                    <strong>{{ s.displayName || '未命名用户' }}</strong>
                    <span class="stage-pill" :class="'stage-' + s.relationshipStage">{{ stageLabel[s.relationshipStage] || s.relationshipStage }}</span>
                  </div>
                  <div class="subject-item-meta">
                    <span>{{ s.interactionTurns }} 轮 · {{ s.memoryCount }} 条记忆</span>
                    <span v-if="s.moodState?.currentMood && s.moodState.currentMood !== '平静'" class="mood-chip">{{ s.moodState.currentMood }}</span>
                  </div>
                  <div class="subject-item-links">
                    <span v-for="bName in uniqueLinkBots(s)" :key="bName" class="tiny-tag">{{ bName }}</span>
                    <span v-if="s.links.some(l => l.identityType === 'qq_union_id')" class="tiny-tag union">UnionID 已通</span>
                  </div>
                </li>
              </ul>
            </aside>

            <div v-if="selectedSubject" class="subject-detail">
              <section class="panel profile-panel">
                <header class="detail-head">
                  <div>
                    <h2>{{ selectedSubject.displayName || '未命名用户' }}</h2>
                    <div class="head-sub">
                      <span class="stage-pill" :class="'stage-' + selectedSubject.relationshipStage">{{ stageLabel[selectedSubject.relationshipStage] }}</span>
                      <span>互动 {{ selectedSubject.interactionTurns }} 轮 / {{ selectedSubject.interactionDays }} 天</span>
                      <span v-if="selectedSubject.moodState?.currentMood">· 最近情绪：{{ selectedSubject.moodState.currentMood }}</span>
                      <span v-if="selectedSubject.lastReflectedAt">· 上次反思 {{ formatTime(selectedSubject.lastReflectedAt) }}</span>
                    </div>
                  </div>
                  <span class="spacer" />
                  <el-button size="small" :loading="reflecting" @click="reflectNow">立即反思</el-button>
                  <el-button size="small" :disabled="subjects.length < 2" @click="openMergeDialog">合并人物</el-button>
                  <el-button size="small" type="danger" plain @click="clearSubjectProfile">清空画像</el-button>
                </header>

                <SubjectProfileSection
                  :subject="selectedSubject"
                  v-model:profile-tab="profileTab"
                  v-model:profile-draft="profileDraft"
                  :profile-saved="profileSaved"
                  :profile-saving="profileSaving"
                  :profile-tokens="profileTokens"
                  @save-profile="saveProfile"
                  @unlink="unlinkIdentity"
                />
              </section>

              <SubjectMemoriesTable
                :memories="memories"
                :loading="memoriesLoading"
                v-model:query="memoryQuery"
                :selected-ids="selectedIds"
                :deleting="deleting"
                @search="loadSubjectMemories"
                @selection-change="selectRows"
                @bulk-delete="deleteSelected('memories', '用户记忆')"
                @edit="editMemory"
                @remove="removeMemory"
              />
            </div>

            <section v-else class="panel empty-detail">
              <EmptyState mood="thinking" title="选择左侧一位人物" description="查看他在所有机器人与群聊/私聊中共享的档案、人格画像、关系进度和长期记忆。" />
            </section>
          </div>
        </div>

        <GroupMemoriesPane v-else-if="drawerTab === 'group'" ref="groupPaneRef" />

        <ProactiveTriggersPane
          v-else
          v-model:status="proactiveStatus"
          :loading="proactiveLoading"
          :items="proactiveList"
          @reload="loadProactive"
          @cancel="cancelTrigger"
        />
      </div>
    </el-drawer>

    <MemoryDialogs
      v-model:memory-dialog="memoryDialog"
      :memory-form="memoryForm"
      v-model:merge-dialog="mergeDialog"
      v-model:merge-target-id="mergeTargetId"
      :merging="merging"
      :selected-subject="selectedSubject"
      :subjects="subjects"
      @save-memory="saveMemory"
      @confirm-merge="confirmMerge"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, reactive, ref, watch } from 'vue'
import { Refresh, Search } from '@element-plus/icons-vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import EmptyState from '@/components/EmptyState.vue'
import MemoryConstellation3D from '@/components/three/MemoryConstellation3D.vue'
import SubjectProfileSection from '@/components/memory/SubjectProfileSection.vue'
import SubjectMemoriesTable from '@/components/memory/SubjectMemoriesTable.vue'
import GroupMemoriesPane from '@/components/memory/GroupMemoriesPane.vue'
import ProactiveTriggersPane from '@/components/memory/ProactiveTriggersPane.vue'
import MemoryDialogs, { type MemoryEditForm } from '@/components/memory/MemoryDialogs.vue'
import { stageLabel, stageOptions } from '@/components/memory/constants'
import { useBulkDelete } from '@/composables/useBulkDelete'
import { useAdminEvents } from '@/composables/useAdminEvents'
import { useCatalogStore } from '@/stores/catalog'
import { agentApi, formatTime, type Memory, type ProactiveTrigger, type SubjectSummary } from '@/api/agent'

type DrawerTab = 'table' | 'group' | 'proactive'

const catalog = useCatalogStore()
const drawerOpen = ref(false)
const drawerTab = ref<DrawerTab>('table')
const inspectorOpen = ref(false)
const constellationRef = ref<InstanceType<typeof MemoryConstellation3D> | null>(null)
const groupPaneRef = ref<InstanceType<typeof GroupMemoriesPane> | null>(null)

const subjects = ref<SubjectSummary[]>([])
const subjectsLoading = ref(false)
const subjectQuery = ref('')
const stageFilter = ref('all')
const botFilter = ref('')
const selectedSubject = ref<SubjectSummary | null>(null)
const profileTab = ref<'persona' | 'text'>('persona')
const profileDraft = ref('')
const profileSaved = ref('')
const profileSaving = ref(false)
const reflecting = ref(false)

const memories = ref<Memory[]>([])
const memoriesLoading = ref(false)
const memoryQuery = ref('')

const proactiveStatus = ref('all')
const proactiveLoading = ref(false)
const proactiveList = ref<ProactiveTrigger[]>([])

const profileTokens = computed(() => {
  const text = profileDraft.value
  const cjk = (text.match(/[\u3400-\u9fff]/g) || []).length
  return Math.round(cjk + (text.length - cjk) / 4)
})
const closeOrFamiliarCount = computed(() => subjects.value.filter(s => s.relationshipStage === 'close_friend' || s.relationshipStage === 'familiar').length)
const unionCount = computed(() => subjects.value.filter(s => s.links.some(l => l.identityType === 'qq_union_id')).length)
const crossBotCount = computed(() => subjects.value.filter(s => new Set(s.links.map(l => l.botId)).size > 1).length)
const pendingProactiveCount = computed(() => proactiveList.value.filter(p => p.status === 'pending').length)
const drawerTabOptions = computed(() => [
  { label: `人物分栏表格 (${subjects.value.length})`, value: 'table' },
  { label: '群情景记忆', value: 'group' },
  { label: pendingProactiveCount.value ? `主动关怀 (${pendingProactiveCount.value})` : '主动关怀队列', value: 'proactive' },
])
const isDrawerLoading = computed(() =>
  drawerTab.value === 'table' ? subjectsLoading.value : drawerTab.value === 'group' ? Boolean(groupPaneRef.value?.loading) : proactiveLoading.value,
)

function uniqueLinkBots(s: SubjectSummary) {
  return Array.from(new Set(s.links.map(l => l.botName).filter(Boolean))).slice(0, 3)
}

function applySubject(s: SubjectSummary) {
  selectedSubject.value = s
  profileDraft.value = s.profileContent || ''
  profileSaved.value = s.profileContent || ''
}

async function loadSubjects() {
  subjectsLoading.value = true
  try {
    const list = await agentApi.subjects.list({
      q: subjectQuery.value || undefined,
      stage: stageFilter.value,
      botId: botFilter.value || undefined,
    })
    subjects.value = list
    if (selectedSubject.value) {
      const updated = list.find(x => x.id === selectedSubject.value!.id)
      if (updated) applySubject(updated)
      else {
        selectedSubject.value = list[0] || null
        if (selectedSubject.value) applySubject(selectedSubject.value)
      }
    } else if (list.length) {
      applySubject(list[0])
    }
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : '加载人物列表失败')
  } finally {
    subjectsLoading.value = false
  }
}

async function selectSubject(s: SubjectSummary, openInspector = true) {
  applySubject(s)
  if (openInspector) inspectorOpen.value = true
  await loadSubjectMemories()
}

async function loadSubjectMemories() {
  if (!selectedSubject.value) { memories.value = []; return }
  memoriesLoading.value = true
  try {
    memories.value = await agentApi.memories.list({ subjectId: selectedSubject.value.id, q: memoryQuery.value || undefined })
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : '加载记忆失败')
  } finally {
    memoriesLoading.value = false
  }
}

watch(() => selectedSubject.value?.id, (id, prev) => {
  if (id && id !== prev) loadSubjectMemories()
})

async function saveProfile() {
  if (!selectedSubject.value) return
  profileSaving.value = true
  try {
    await agentApi.subjects.update(selectedSubject.value.id, { profileContent: profileDraft.value })
    profileSaved.value = profileDraft.value
    selectedSubject.value.profileContent = profileDraft.value
    ElMessage.success('档案已保存')
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : '保存失败')
  } finally {
    profileSaving.value = false
  }
}

async function clearSubjectProfile() {
  if (!selectedSubject.value) return
  try {
    await ElMessageBox.confirm('清空这位人物的人格画像和文字档案？AI 之后会从后续对话重新沉淀。', '清空画像', { type: 'warning', confirmButtonText: '清空', cancelButtonText: '取消' })
  } catch { return }
  await agentApi.subjects.remove(selectedSubject.value.id, 'clear_profile')
  ElMessage.success('已清空画像')
  await loadSubjects()
}

async function reflectNow() {
  if (!selectedSubject.value) return
  reflecting.value = true
  try {
    await agentApi.subjects.reflect(selectedSubject.value.id)
    ElMessage.success('已完成深度反思整理')
    await loadSubjects()
    await loadSubjectMemories()
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : '反思失败')
  } finally {
    reflecting.value = false
  }
}

const mergeDialog = ref(false)
const mergeTargetId = ref('')
const merging = ref(false)
function openMergeDialog() { mergeTargetId.value = ''; mergeDialog.value = true }
async function confirmMerge() {
  if (!selectedSubject.value || !mergeTargetId.value) return
  merging.value = true
  try {
    await agentApi.subjects.merge(selectedSubject.value.id, mergeTargetId.value)
    mergeDialog.value = false
    ElMessage.success('已合并人物及全部跨会话记忆')
    await loadSubjects()
    await loadSubjectMemories()
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : '合并失败')
  } finally {
    merging.value = false
  }
}

async function unlinkIdentity(linkId: string) {
  if (!selectedSubject.value) return
  try {
    await ElMessageBox.confirm('将这条身份拆分为独立人物？对应机器人的记忆会一并迁出。', '拆分身份', { type: 'warning', confirmButtonText: '拆分', cancelButtonText: '取消' })
  } catch { return }
  await agentApi.subjects.unlink(selectedSubject.value.id, linkId)
  ElMessage.success('已拆分为独立人物')
  await loadSubjects()
  await loadSubjectMemories()
}

const { selectedIds, deleting, deleteSelected } = useBulkDelete(async () => { await loadSubjectMemories(); await loadSubjects() })
function selectRows(rows: { id: string }[]) {
  const visible = new Set(memories.value.map(row => row.id))
  selectedIds.value = rows.filter(row => visible.has(row.id)).map(row => row.id)
}

const memoryDialog = ref(false)
const memoryForm = reactive<MemoryEditForm>({ id: '', content: '', kind: 'fact', importance: 5, emotionTag: '', pinned: false, resolved: false })
function editMemory(row: Memory) {
  Object.assign(memoryForm, {
    id: row.id, content: row.content, kind: row.kind, importance: row.importance ?? 5,
    emotionTag: row.emotionTag || '', pinned: row.pinned, resolved: Boolean(row.resolvedAt),
  })
  memoryDialog.value = true
}
async function saveMemory() {
  await agentApi.memories.update(memoryForm.id, {
    content: memoryForm.content, kind: memoryForm.kind, pinned: memoryForm.pinned,
    importance: memoryForm.importance, emotionTag: memoryForm.emotionTag, resolved: memoryForm.resolved,
  })
  memoryDialog.value = false
  await loadSubjectMemories()
}
async function removeMemory(row: Memory) {
  try { await ElMessageBox.confirm('删除这条记忆？删除后不能恢复。', '删除记忆', { type: 'warning', confirmButtonText: '删除', cancelButtonText: '取消' }) } catch { return }
  await agentApi.memories.remove(row.id)
  await loadSubjectMemories()
  await loadSubjects()
}

async function loadProactive() {
  proactiveLoading.value = true
  try { proactiveList.value = await agentApi.proactive.list(proactiveStatus.value) }
  finally { proactiveLoading.value = false }
}
async function cancelTrigger(id: string) {
  await agentApi.proactive.cancel(id)
  ElMessage.success('已取消该主动关怀')
  await loadProactive()
}

function openDrawer(tab: DrawerTab) {
  drawerTab.value = tab
  drawerOpen.value = true
  void nextTick(() => onDrawerTabChange())
}

async function onDrawerTabChange() {
  if (drawerTab.value === 'table') {
    await loadSubjects()
    await loadSubjectMemories()
  } else if (drawerTab.value === 'group') {
    await nextTick()
    await groupPaneRef.value?.load()
  } else {
    await loadProactive()
  }
}

onMounted(async () => {
  const [, proactiveRows] = await Promise.all([
    catalog.fetchBots().catch(() => []),
    agentApi.proactive.list('pending').catch(() => []),
  ])
  proactiveList.value = proactiveRows
  await loadSubjects()
  await loadSubjectMemories()
})

useAdminEvents(['memory_subjects', 'user_identity_links', 'user_memories', 'group_memories', 'proactive_triggers'], () => {
  if (profileDraft.value === profileSaved.value) {
    loadSubjects()
    loadSubjectMemories()
  }
  if (drawerOpen.value && drawerTab.value === 'group') groupPaneRef.value?.loadGroupMemories()
  if (drawerOpen.value && drawerTab.value === 'proactive') loadProactive()
})
</script>

<style scoped>
.memory-universe-page { position: relative; width: 100%; height: 100vh; height: 100dvh; min-height: 540px; overflow: hidden; background: #040814; }
.hud-card { border: 1px solid rgba(148, 163, 184, 0.22); border-radius: 14px; background: rgba(9, 15, 30, 0.78); box-shadow: 0 12px 36px rgba(0, 0, 0, 0.48), inset 0 1px 0 rgba(255, 255, 255, 0.08); backdrop-filter: blur(16px); color: #e2e8f0; }
.hud-top-left { position: absolute; top: 16px; left: 16px; z-index: 12; display: flex; flex-direction: column; gap: 8px; }
.mem-brand-bar { display: flex; align-items: center; justify-content: space-between; gap: 10px; padding: 6px 10px 6px 14px; }
.mem-brand-title { display: inline-flex; align-items: center; gap: 8px; font-size: 14px; font-weight: 600; color: #f8fafc; }
.mem-dot { width: 8px; height: 8px; border-radius: 50%; background: #38bdf8; box-shadow: 0 0 10px #38bdf8; }
.mem-top-actions { display: flex; align-items: center; gap: 4px; border-left: 1px solid rgba(148, 163, 184, 0.18); padding-left: 8px; }
.hud-icon-btn { display: grid; place-items: center; width: 30px; height: 30px; border: 0; border-radius: 8px; background: transparent; color: #94a3b8; cursor: pointer; transition: background var(--dur-fast) var(--ease), color var(--dur-fast) var(--ease); }
.hud-icon-btn:hover { background: rgba(148, 163, 184, 0.16); color: #f8fafc; }
.hud-icon-btn.spinning .el-icon { animation: spin 0.9s linear infinite; }
@keyframes spin { to { transform: rotate(360deg); } }
.mem-stats-strip { display: flex; flex-wrap: wrap; align-items: center; gap: 12px; padding: 7px 14px; font-size: 12px; color: #94a3b8; font-variant-numeric: tabular-nums; }
.mem-stats-strip b { color: #f1f5f9; font-weight: 600; margin-right: 2px; }
.hud-top-center { position: absolute; top: 16px; left: 50%; transform: translateX(-50%); z-index: 12; max-width: calc(100vw - 440px); }
.filter-capsule { display: flex; align-items: center; gap: 8px; padding: 6px 10px; border-radius: 999px; }
.capsule-search { width: 200px; }
.capsule-search :deep(.el-input__wrapper) { background: transparent; box-shadow: none !important; }
.capsule-sep { width: 1px; height: 18px; background: rgba(148, 163, 184, 0.22); flex: none; }
.capsule-select { width: 130px; }
.capsule-select :deep(.el-select__wrapper) { background: rgba(15, 23, 42, 0.65); box-shadow: none !important; border-radius: 999px; }
.hud-bottom-left { position: absolute; left: 16px; bottom: 18px; z-index: 11; display: flex; flex-wrap: wrap; align-items: center; gap: 12px; padding: 8px 14px; font-size: 11.5px; color: var(--text-2); }
.hud-bottom-left span { display: inline-flex; align-items: center; gap: 5px; }
.hud-bottom-left i { width: 8px; height: 8px; border-radius: 50%; display: inline-block; }
.hud-bottom-left .ring-dot { border: 2px solid #fbbf24; background: transparent; }
.hud-inspector { position: absolute; top: 16px; right: 16px; bottom: 76px; z-index: 12; width: min(420px, calc(100vw - 32px)); display: flex; flex-direction: column; border: 1px solid rgba(56, 189, 248, 0.28); border-radius: 16px; background: rgba(8, 14, 28, 0.88); backdrop-filter: blur(22px); box-shadow: 0 24px 60px rgba(0, 0, 0, 0.72); overflow: hidden; }
.inspector-head { display: flex; align-items: center; justify-content: space-between; gap: 8px; padding: 12px 16px; border-bottom: 1px solid var(--line); }
.inspector-title { display: flex; align-items: center; gap: 8px; min-width: 0; }
.inspector-title strong { font-size: 15px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.inspector-actions { display: flex; align-items: center; gap: 4px; flex: none; }
.inspector-actions .el-button + .el-button { margin-left: 0; }
.inspector-body { flex: 1; min-height: 0; overflow-x: hidden; overflow-y: auto; padding: 14px 16px; display: flex; flex-direction: column; gap: 12px; }
.hud-bottom-dock { position: absolute; bottom: 16px; left: 50%; transform: translateX(-50%); z-index: 12; max-width: calc(100vw - 32px); }
.dock-bar { display: flex; align-items: center; gap: 8px; padding: 6px 10px; border-radius: 16px; overflow-x: auto; scrollbar-width: none; }
.dock-bar::-webkit-scrollbar { display: none; }
.dock-seg { display: flex; align-items: center; gap: 6px; flex: none; }
.dock-sep { width: 1px; height: 20px; background: rgba(148, 163, 184, 0.22); flex: none; }
.dock-btn { position: relative; display: inline-flex; align-items: center; gap: 6px; height: 30px; padding: 0 13px; border: 1px solid transparent; border-radius: 10px; background: transparent; color: #cbd5e1; font-size: 12px; font-weight: 500; white-space: nowrap; cursor: pointer; transition: all var(--dur-fast) var(--ease); }
.dock-btn:hover { background: rgba(148, 163, 184, 0.14); color: #ffffff; }
.dock-btn.active { background: rgba(56, 189, 248, 0.18); border-color: rgba(56, 189, 248, 0.42); color: #7dd3fc; font-weight: 600; }
.dock-badge { padding: 0 6px; border-radius: 999px; background: #ef4444; color: #fff; font-size: 10px; font-style: normal; font-weight: 700; line-height: 15px; }
.dock-badge.soft { background: rgba(56, 189, 248, 0.22); color: #7dd3fc; }
.drawer-shell { display: flex; flex-direction: column; gap: 14px; height: 100%; min-height: 0; }
.drawer-top-bar { display: flex; flex-wrap: wrap; align-items: center; gap: 12px; }
.drawer-tab-pane { flex: 1; min-height: 0; display: flex; flex-direction: column; gap: 12px; }
.drawer-tab-pane .toolbar { margin-bottom: 0; }
.subject-layout { display: grid; grid-template-columns: 290px minmax(0, 1fr); gap: 14px; flex: 1; min-height: 0; }
.subject-list { padding: 10px; overflow-y: auto; min-height: 0; }
.subject-items { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 6px; }
.subject-items li { padding: 10px 12px; border: 1px solid var(--line); border-radius: var(--radius-sm); cursor: pointer; transition: background .12s var(--ease), border-color .12s var(--ease); }
.subject-items li:hover { background: var(--surface-2); }
.subject-items li.active { border-color: var(--primary); background: var(--primary-light); }
.subject-item-top { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.subject-item-top strong { font-size: 14px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.subject-item-meta { display: flex; align-items: center; justify-content: space-between; margin-top: 4px; font-size: 12px; color: var(--muted); }
.subject-item-links { display: flex; flex-wrap: wrap; gap: 4px; margin-top: 6px; }
.tiny-tag { padding: 1px 6px; border-radius: var(--radius-xs); background: var(--surface-3); font-size: 11px; color: var(--text-2); }
.tiny-tag.union { background: var(--success-light); color: var(--success); }
.mood-chip { padding: 1px 6px; border-radius: var(--radius-xs); background: var(--warning-light); color: var(--warning); font-size: 11px; }
.stage-pill { flex: none; padding: 2px 8px; border-radius: 999px; font-size: 11px; font-weight: 600; background: var(--surface-3); color: var(--text-2); }
.stage-pill.stage-acquaintance { background: rgba(56, 189, 248, 0.16); color: var(--primary-text); }
.stage-pill.stage-familiar { background: var(--success-light); color: var(--success); }
.stage-pill.stage-close_friend { background: var(--warning-light); color: var(--warning); }
.subject-detail { display: flex; flex-direction: column; gap: 14px; min-height: 0; overflow-y: auto; overflow-x: hidden; }
.empty-detail { display: flex; align-items: center; justify-content: center; }
.profile-panel { flex: none; display: flex; flex-direction: column; gap: 12px; padding: 16px 18px; }
.detail-head { display: flex; align-items: flex-start; gap: 10px; flex-wrap: wrap; }
.detail-head h2 { margin: 0; font-size: 17px; }
.head-sub { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; margin-top: 4px; font-size: 12px; color: var(--muted); }
.hud-slide-right-enter-active, .hud-slide-right-leave-active { transition: opacity 220ms var(--ease), transform 220ms var(--ease); }
.hud-slide-right-enter-from, .hud-slide-right-leave-to { opacity: 0; transform: translateX(24px); }
@media (max-width: 1180px) {
  .hud-top-center { top: 96px; left: 16px; transform: none; max-width: calc(100vw - 32px); }
  .hud-bottom-left { display: none; }
}
@media (max-width: 1000px) {
  .subject-layout { grid-template-columns: 1fr; }
  .subject-list { max-height: 240px; }
}
</style>
