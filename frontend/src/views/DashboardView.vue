<template>
  <div class="mission-dashboard">
    <DashboardTelemetryBar
      :username="auth.username"
      :overview="overview"
      :stats="stats"
      :cost="cost"
      :avg-total="avgTotal"
      :busy="busy"
      :active-replay="activeReplay"
      :active-count="overview.active.length"
      :flow-count="missionFlows.length"
      :loading="loading"
      :dismissing="dismissing"
      :dismissing-id="dismissingId"
      @open-cost="costOpen = true"
      @navigate="path => router.push(path)"
      @refresh="load"
      @dismiss-all="dismissFailed"
      @dismiss-alert="dismissAlert"
      @open-alert="openAlert"
    />

    <div class="mission-grid">
      <aside class="mission-col col-left">
        <BotFleetPanel :bots="botList" :flows="missionFlows" :focus-node-id="focusNodeId" @toggle-focus="toggleBotFocus" />
        <section class="panel-box chart-box">
          <header class="box-head">
            <strong>12 小时吞吐与均时</strong>
            <span class="box-meta">按小时聚合</span>
          </header>
          <ThroughputChart :points="overview.hourlyTrend || []" />
        </section>
      </aside>

      <main class="mission-col col-center">
        <div class="topo-stage">
          <MissionFlowTopology
            ref="topoRef"
            :topology="overview.topology"
            :flows="missionFlows"
            :focus-node-id="focusNodeId"
            :can-replay="!busy && recent.length > 0"
            :is-replay="activeReplay"
            @focus="focusNodeId = $event"
            @open-message="openMessage"
            @navigate="onNavigate"
            @toggle-replay="activeReplay ? stopReplay() : startConcurrentReplay()"
          />
        </div>

        <LivePipelineTracker
          :is-live="isTrackingLive"
          :active-replay="activeReplay"
          :active-flow-total="activeFlowTotal"
          :active-index="activeIndex"
          :tracked="trackedMessage"
          :steps="liveSteps"
          @shift="shiftActive"
          @open-message="openMessage"
        />
      </main>

      <TraceAndLatencyColumn
        :recent="recent"
        :pipelines="overview.pipelines"
        v-model:trace-scope="traceScope"
        :replaying-ids="replayingIds"
        :shown-stages="shownStages"
        :shown-total="shownTotal"
        :row-total="rowTotal"
        :row-tone="rowTone"
        :outcome-of="outcomeOf"
        @view-all-messages="router.push('/messages')"
        @replay-row="startSingleReplay"
        @open-message="openMessage"
      />
    </div>

    <MessageDetailDrawer v-model="detailOpen" :message-id="detailId" />

    <el-drawer v-model="costOpen" title="消费明细（按当前价格估算）" size="min(880px, 94vw)" append-to-body>
      <CostPanel ref="costPanel" class="cost-detail" />
    </el-drawer>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { api } from '@/api'
import { agentApi, type LearningStats } from '@/api/agent'
import CostPanel from '@/components/CostPanel.vue'
import MessageDetailDrawer from '@/components/message/MessageDetailDrawer.vue'
import MissionFlowTopology from '@/components/dashboard/MissionFlowTopology.vue'
import ThroughputChart from '@/components/dashboard/ThroughputChart.vue'
import DashboardTelemetryBar from '@/components/dashboard/DashboardTelemetryBar.vue'
import BotFleetPanel from '@/components/dashboard/BotFleetPanel.vue'
import LivePipelineTracker, { type TrackedMessageView } from '@/components/dashboard/LivePipelineTracker.vue'
import TraceAndLatencyColumn from '@/components/dashboard/TraceAndLatencyColumn.vue'
import { useAdminEvents } from '@/composables/useAdminEvents'
import { useAuthStore } from '@/stores/auth'
import { useShellStore } from '@/stores/shell'
import type { AlertItem, CostSummary, PipelineRow, SystemOverview, TimingStage } from '@/types'
import type { MissionFlow } from '@/utils/mission-topology'
import { formatMentions as mentions } from '@/utils/mentions'
import { createEmptyOverview } from '@/utils/overview'
import { sortByFlow } from '@/utils/stage-meta'
import { buildLivePipelineSteps, type LivePipelineStep } from '@/utils/pipeline-steps'

interface ReplayItem {
  row: PipelineRow
  tick: number
  runnable: number[]
  baseSteps: LivePipelineStep[]
}

const router = useRouter()
const auth = useAuthStore()
const shell = useShellStore()

const topoRef = ref<InstanceType<typeof MissionFlowTopology>>()
const costPanel = ref<InstanceType<typeof CostPanel>>()
const overview = ref<SystemOverview>(createEmptyOverview())
const stats = ref<LearningStats | null>(null)
const cost = ref<CostSummary | null>(null)
const loading = ref(false)
const dismissing = ref(false)
const dismissingId = ref('')
const costOpen = ref(false)
const detailOpen = ref(false)
const detailId = ref('')
const activeIndex = ref(0)
const focusNodeId = ref<string | null>(null)
const traceScope = ref('average')

const lastFetchAt = ref(Date.now())
const nowMs = ref(Date.now())
let stopwatchTimer: ReturnType<typeof setInterval> | null = null
const busy = computed(() => overview.value.active.length > 0)

watch(
  busy,
  isBusy => {
    if (isBusy) {
      if (stopwatchTimer == null) {
        nowMs.value = Date.now()
        stopwatchTimer = setInterval(() => { nowMs.value = Date.now() }, 250)
      }
    } else if (stopwatchTimer != null) {
      clearInterval(stopwatchTimer)
      stopwatchTimer = null
    }
  },
  { immediate: true },
)

const replayItems = ref<ReplayItem[]>([])
let replayTimer: ReturnType<typeof setInterval> | null = null
const activeReplay = computed(() => !busy.value && replayItems.value.length > 0)
const replayingIds = computed(() => new Set(replayItems.value.map(item => item.row.id)))
const botList = computed(() => overview.value.topology?.bots || [])

function buildReplayEntry(row: PipelineRow, delayTicks = 0): ReplayItem {
  const baseSteps = buildLivePipelineSteps({ isLive: false, timeline: row.timeline, outcome: row.outcome })
  const nonSkipped = baseSteps.map((s, idx) => (s.status !== 'skipped' ? idx : -1)).filter(i => i >= 0)
  return { row, tick: -delayTicks, runnable: nonSkipped.length ? nonSkipped : baseSteps.map((_, idx) => idx), baseSteps }
}

function stopReplay() {
  if (replayTimer != null) { clearInterval(replayTimer); replayTimer = null }
  replayItems.value = []
}

function runReplayLoop() {
  if (replayTimer != null) clearInterval(replayTimer)
  replayTimer = setInterval(() => {
    let anyActive = false
    const next: ReplayItem[] = []
    for (const item of replayItems.value) {
      const nextTick = item.tick + 1
      if (nextTick < item.runnable.length) { anyActive = true; next.push({ ...item, tick: nextTick }) }
    }
    replayItems.value = next
    if (!anyActive) stopReplay()
  }, 950)
}

function startSingleReplay(row: PipelineRow) {
  if (busy.value) return
  stopReplay()
  activeIndex.value = 0
  replayItems.value = [buildReplayEntry(row, 0)]
  traceScope.value = row.id
  runReplayLoop()
}

function startConcurrentReplay() {
  if (busy.value) return
  stopReplay()
  const pool = recent.value.length ? recent.value : overview.value.pipelines
  if (!pool.length) return
  const picked: PipelineRow[] = []
  const seenConv = new Set<string>()
  for (const row of pool) {
    const key = row.conversationId || row.conversation || row.id
    if (seenConv.has(key)) continue
    seenConv.add(key)
    picked.push(row)
    if (picked.length >= 3) break
  }
  if (!picked.length) picked.push(pool[0])
  activeIndex.value = 0
  replayItems.value = picked.map((row, idx) => buildReplayEntry(row, idx * 2))
  traceScope.value = picked[0].id
  runReplayLoop()
}

watch(busy, isBusy => { if (isBusy) stopReplay() })
const activeFlowTotal = computed(() => (busy.value ? overview.value.active.length : activeReplay.value ? missionFlows.value.length : 0))
watch(activeFlowTotal, len => {
  if (len <= 0) activeIndex.value = 0
  else if (activeIndex.value >= len) activeIndex.value = len - 1
})
onBeforeUnmount(() => {
  stopReplay()
  if (stopwatchTimer != null) clearInterval(stopwatchTimer)
})

function toggleBotFocus(botId: string) {
  const id = `bot:${botId}`
  focusNodeId.value = focusNodeId.value === id ? null : id
}
function shiftActive(delta: number) {
  const len = activeFlowTotal.value
  if (len <= 1) return
  activeIndex.value = (activeIndex.value + delta + len) % len
}
function onNavigate(path: string, query?: Record<string, string>) { router.push(query ? { path, query } : { path }) }
function openMessage(id: string) { detailId.value = id; detailOpen.value = true }
function formatSec(ms?: number | null) { return ms == null ? '0.0s' : `${(Math.max(0, ms) / 1000).toFixed(1)}s` }

async function dismissFailed() {
  try { await ElMessageBox.confirm('把当前未处理的失败/告警任务全部清除？清除后不再计入失败或告警，也不会被“重试失败任务”重新执行，历史记录仍会保留。', '清除全部告警', { confirmButtonText: '全部清除', cancelButtonText: '取消', type: 'warning' }) } catch { return }
  dismissing.value = true
  try { const { dismissed } = await api.system.dismissFailed(); ElMessage.success(`已清除 ${dismissed} 条告警`); await load(true) }
  catch (e) { ElMessage.error(e instanceof Error ? e.message : '清除失败') }
  finally { dismissing.value = false }
}
async function dismissAlert(alert: AlertItem) {
  dismissingId.value = alert.id
  try { await api.system.dismissFailed(alert.id); ElMessage.success('已清除该条告警'); await load(true) }
  catch (e) { ElMessage.error(e instanceof Error ? e.message : '清除失败') }
  finally { dismissingId.value = '' }
}
function openAlert(a: AlertItem) {
  if (a.kind === 'document') router.push({ path: '/knowledge', query: a.knowledgeBaseId ? { kb: a.knowledgeBaseId } : {} })
  else if (a.messageId) openMessage(a.messageId)
  else router.push({ path: '/messages', query: { status: 'failed' } })
}

const activeIds = computed(() => new Set(overview.value.active.map(task => task.id)))
const recent = computed(() => overview.value.pipelines.filter(row => !activeIds.value.has(row.id)).slice(0, 20))
const latest = computed(() => recent.value[0] || overview.value.pipelines[0] || null)
const selected = computed(() => overview.value.pipelines.find(row => row.id === traceScope.value))

const trackedActive = computed(() =>
  overview.value.active.length ? overview.value.active[Math.min(activeIndex.value, overview.value.active.length - 1)] || null : null,
)
const isTrackingLive = computed(() => Boolean(trackedActive.value))
const activeReplayItems = computed(() => replayItems.value.filter(item => item.tick >= 0))
const trackedReplayItem = computed(() =>
  activeReplayItems.value.length ? activeReplayItems.value[Math.min(activeIndex.value, activeReplayItems.value.length - 1)] || activeReplayItems.value[0] : null,
)
const trackedStaticRow = computed(() => selected.value || latest.value)

const rowTotal = (row: PipelineRow) => (row.timeline ? row.timeline.totalMs ?? 0 : row.totalMs)
function rowFailed(row: PipelineRow) {
  return row.outcome ? row.outcome === 'failed' : !!row.timeline?.stages?.some(s => s.status === 'failed') || row.delivery.status === 'failed'
}
function rowTone(row: PipelineRow): 'success' | 'warning' | 'danger' | 'muted' {
  if (rowFailed(row)) return 'danger'
  if (row.outcome === 'handoff') return 'warning'
  if (row.outcome === 'skipped' || row.outcome === 'merged') return 'muted'
  if (rowTotal(row) > 5000) return 'warning'
  return 'success'
}
function outcomeOf(row: PipelineRow): { text: string; tone: string; title?: string } {
  switch (row.outcome) {
    case 'handoff': return { text: row.ticketNumber ? `转人工 #${row.ticketNumber}` : '转人工', tone: 'warn' }
    case 'skipped': return { text: '无需回复', tone: 'idle' }
    case 'merged': return { text: '已合并', tone: 'idle', title: '和同一人前后几条消息合在一起回复' }
    case 'processing': return { text: '处理中', tone: 'busy' }
    case 'failed': return { text: '失败', tone: 'bad', title: row.error }
    case 'replied': return { text: '已回复', tone: 'good' }
  }
  return rowFailed(row) ? { text: '失败', tone: 'bad' } : { text: '已完成', tone: 'good' }
}

const trackedMessage = computed((): TrackedMessageView | null => {
  if (trackedActive.value) {
    const t = trackedActive.value
    const liveMs = (t.elapsedMs ?? 0) + Math.max(0, nowMs.value - lastFetchAt.value)
    const whereParts = [t.conversation || (t.conversationType === 'private' ? '私聊' : ''), t.bot].filter(Boolean)
    return { id: t.id, sender: t.sender || '用户', where: whereParts.join(' · ') || '对话', question: mentions(t.question, t.mentionNames) || '（图片或表情消息）', msText: formatSec(liveMs), kbNames: (t.hitKnowledgeBases || []).map(h => `${h.name}(${h.hits})`), outcome: null }
  }
  const r = trackedReplayItem.value?.row || trackedStaticRow.value
  if (r) {
    const whereParts = [r.conversation || '私聊', r.bot, r.time].filter(Boolean)
    const total = rowTotal(r)
    return { id: r.id, sender: r.sender || '未知用户', where: whereParts.join(' · '), question: mentions(r.content, r.mentionNames) || '（没有文字内容）', msText: total ? `${(total / 1000).toFixed(1)}s` : '', kbNames: (r.hitKnowledgeBases || []).map(h => `${h.name}(${h.hits})`), outcome: outcomeOf(r) }
  }
  return null
})

function replayStepsFor(item: ReplayItem): LivePipelineStep[] {
  const activeTargetIdx = item.runnable[Math.min(item.tick, item.runnable.length - 1)] ?? 0
  return item.baseSteps.map((s, idx) => {
    if (s.status === 'skipped') return s
    if (idx < activeTargetIdx) return { ...s, status: 'done' }
    if (idx === activeTargetIdx) return { ...s, status: 'active' }
    return { ...s, status: 'pending' }
  })
}

const liveSteps = computed((): LivePipelineStep[] => {
  if (trackedActive.value) return buildLivePipelineSteps({ isLive: true, timeline: trackedActive.value.timeline, activeStage: trackedActive.value.stage })
  if (trackedReplayItem.value) return replayStepsFor(trackedReplayItem.value)
  if (trackedStaticRow.value) return buildLivePipelineSteps({ isLive: false, timeline: trackedStaticRow.value.timeline, outcome: trackedStaticRow.value.outcome })
  return []
})

const missionFlows = computed((): MissionFlow[] => {
  if (overview.value.active.length) {
    const delta = Math.max(0, nowMs.value - lastFetchAt.value)
    return overview.value.active.map(task => {
      const steps = buildLivePipelineSteps({ isLive: true, timeline: task.timeline, activeStage: task.stage })
      const activeStep = steps.find(s => s.status === 'active') || steps[0]
      return {
        id: task.id, botId: task.botId, botName: task.bot, serviceId: task.serviceId, serviceName: task.serviceName,
        conversationId: task.conversationId, conversationName: task.conversation, sender: task.sender || '用户',
        question: mentions(task.question, task.mentionNames) || '（图片或表情）', stage: task.stage,
        stepKey: activeStep.key, stepLabel: activeStep.label, stepSub: activeStep.subLabel,
        knowledgeBaseIds: task.knowledgeBaseIds, hitKnowledgeBases: task.hitKnowledgeBases,
        modelProfileId: task.modelProfileId, modelName: task.modelName, elapsedMs: (task.elapsedMs ?? 0) + delta,
      }
    })
  }
  if (activeReplayItems.value.length) {
    return activeReplayItems.value.map(item => {
      const r = item.row
      const steps = replayStepsFor(item)
      const activeStep = steps.find(s => s.status === 'active') || steps[0]
      return {
        id: r.id, botId: r.botId, botName: r.bot, serviceId: r.serviceId, serviceName: r.serviceName,
        conversationId: r.conversationId, conversationName: r.conversation, sender: r.sender || '用户',
        question: mentions(r.content, r.mentionNames) || '（没有文字内容）', stage: activeStep.label,
        stepKey: activeStep.key, stepLabel: activeStep.label, stepSub: activeStep.subLabel,
        knowledgeBaseIds: r.knowledgeBaseIds, hitKnowledgeBases: r.hitKnowledgeBases,
        modelProfileId: r.modelProfileId, modelName: r.model?.name, elapsedMs: (item.tick + 1) * 950,
        isReplay: true, outcome: r.outcome,
      }
    })
  }
  return []
})

function average(values: Array<number | null | undefined>) {
  const measured = values.filter((value): value is number => typeof value === 'number' && value > 0)
  return measured.length ? measured.reduce((sum, value) => sum + value, 0) / measured.length : null
}
const avgTotal = computed(() => average(overview.value.pipelines.map(rowTotal)) ?? 0)
function legacyStages(rows: PipelineRow[]): TimingStage[] {
  return [
    { label: '接收', ms: average(rows.map(r => r.eventMs)), status: 'success' },
    { label: '上下文', ms: average(rows.map(r => r.contextMs)), status: 'success' },
    { label: '知识检索', ms: average(rows.map(r => r.retrieval.ms)), status: 'success' },
    { label: '模型生成', ms: average(rows.map(r => r.model.ms)), status: 'success' },
    { label: '投递', ms: average(rows.map(r => r.delivery.ms)), status: 'success' },
  ]
}
const shownTotal = computed(() => (traceScope.value === 'average' ? avgTotal.value || null : selected.value ? rowTotal(selected.value) : null))
const shownStages = computed((): TimingStage[] => {
  if (selected.value) return selected.value.timeline?.stages || legacyStages([selected.value])
  const rows = overview.value.pipelines
  const samples = rows.flatMap(row => row.timeline?.stages || [])
  if (overview.value.stageAverages.length) return sortByFlow(overview.value.stageAverages, samples)
  if (!samples.length) return rows.length ? legacyStages(rows) : []
  const groups = new Map<string, TimingStage[]>()
  for (const stage of samples) groups.set(stage.label, [...(groups.get(stage.label) || []), stage])
  return sortByFlow(
    Array.from(groups, ([label, group]) => ({
      label,
      ms: average(group.map(s => s.ms)),
      elapsedMs: average(group.map(s => s.elapsedMs)),
      status: group.some(s => s.status === 'failed') ? 'failed' : group.some(s => s.status === 'processing') ? 'processing' : 'success',
    })),
    samples,
  )
})

async function load(background: unknown = false) {
  if (background !== true) loading.value = true
  const [overviewResult, statsResult, costResult] = await Promise.allSettled([api.overview(), agentApi.learning.stats(), api.system.costs('today')])
  if (overviewResult.status === 'fulfilled') {
    overview.value = overviewResult.value
    lastFetchAt.value = Date.now()
    nowMs.value = lastFetchAt.value
  }
  if (statsResult.status === 'fulfilled') stats.value = statsResult.value
  if (costResult.status === 'fulfilled') cost.value = costResult.value
  costPanel.value?.refresh(background !== true)
  shell.refreshCounts(true)
  loading.value = false
}

onMounted(() => { void load() })
useAdminEvents(['messages', 'system_alerts', 'inbox_tasks', 'outbox_tasks', 'model_calls', 'handoffs', 'knowledge_candidates', 'agent_runs', 'bots', 'message_stages', 'group_reviews', 'knowledge_documents'], () => load(true))
</script>

<style scoped>
.mission-dashboard { display: grid; grid-template-rows: auto minmax(0, 1fr); height: 100vh; height: 100dvh; padding: 12px 14px; gap: 12px; background: radial-gradient(circle at 50% 0%, rgba(14, 165, 233, 0.08), #040814 48%); color: #e2e8f0; overflow: hidden; }
.panel-box { border: 1px solid rgba(148, 163, 184, 0.18); border-radius: 14px; background: rgba(9, 15, 30, 0.82); box-shadow: 0 10px 30px rgba(0, 0, 0, 0.36), inset 0 1px 0 rgba(255, 255, 255, 0.06); backdrop-filter: blur(14px); }
.mission-grid { display: grid; grid-template-columns: 276px minmax(0, 1fr) 338px; gap: 12px; min-height: 0; overflow: hidden; }
.mission-col { display: flex; flex-direction: column; gap: 12px; min-height: 0; min-width: 0; }
.box-head { display: flex; align-items: center; justify-content: space-between; padding: 10px 13px 6px; font-size: 12.5px; }
.box-head strong { color: #f8fafc; font-weight: 600; }
.box-meta { color: #64748b; font-size: 11px; font-variant-numeric: tabular-nums; }
.chart-box { flex: none; padding-bottom: 6px; }
.topo-stage { flex: 1; min-height: 0; }
.cost-detail { margin: 0; padding: 0; border: 0; background: transparent; }
.cost-detail :deep(h2) { display: none; }
@media (max-width: 1280px) {
  .mission-grid { grid-template-columns: 240px minmax(0, 1fr) 300px; }
}
@media (max-width: 1024px) {
  .mission-dashboard { height: auto; min-height: 100vh; overflow-y: auto; }
  .mission-grid { grid-template-columns: 1fr; overflow: visible; }
  .topo-stage { min-height: 440px; }
}
</style>
