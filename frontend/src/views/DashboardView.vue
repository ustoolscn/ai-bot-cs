<template>
  <div class="mission-dashboard">
    <!-- 1. 顶部实时遥测顶栏 -->
    <header class="telemetry-bar">
      <div class="tele-left">
        <span class="tele-brand">
          <LiveDot :active="busy || activeReplay" :tone="busy || activeReplay ? 'primary' : 'success'" />
          <strong>{{ greeting }}，{{ auth.username || '管理员' }}</strong>
          <em class="tele-state" :class="{ busy, replay: activeReplay }">
            {{ busy ? `LIVE · ${overview.active.length} 并发` : activeReplay ? `并发回放 · ${missionFlows.length}` : 'STANDBY' }}
          </em>
        </span>

        <div class="tele-kpis">
          <span :title="exact(overview.messages24h)">
            <b><CountUp v-if="!isBig(overview.messages24h)" :value="overview.messages24h" /><template v-else>{{ wan(overview.messages24h) }}万</template></b> 消息
          </span>
          <span :title="exact(successCount)">
            <b><CountUp v-if="!isBig(successCount)" :value="successCount" /><template v-else>{{ wan(successCount) }}万</template></b> 回复
          </span>
          <span :title="successRateHint">
            <b><CountUp :value="overview.successRate" :decimals="1" suffix="%" /></b> 成功率
          </span>
          <span><b>{{ avgTotal ? (avgTotal / 1000).toFixed(1) + 's' : '—' }}</b> 均时</span>
          <button type="button" class="tele-cost" title="查看消费明细" @click="costOpen = true">
            今日 <b>¥{{ money(cost?.today) }}</b>
          </button>
        </div>
      </div>

      <div class="tele-right">
        <div class="tele-queues">
          <button
            v-for="node in queueNodes"
            :key="node.label"
            type="button"
            class="tq-item"
            :class="{ warn: node.tone === 'danger' && node.count > 0, clickable: !!node.to }"
            @click="node.to && $router.push(node.to)"
          >
            <span>{{ node.label }}</span>
            <b>{{ node.count }}</b>
          </button>
        </div>

        <button v-for="todo in todos" :key="todo.label" type="button" class="tele-todo" :class="todo.tone" @click="$router.push(todo.to)">
          <strong>{{ todo.count }}</strong>{{ todo.label }}
        </button>

        <el-popover v-if="activeAlerts.length" placement="bottom-end" :width="400" trigger="click" popper-class="alert-popover">
          <template #reference>
            <button type="button" class="tele-alert">
              <i class="alert-pulse" />
              <strong>{{ activeAlerts.length }} 告警</strong>
            </button>
          </template>
          <div class="alert-pop">
            <div class="alert-pop-head">
              <p class="alert-pop-title">{{ activeAlerts.length }} 条未处理的告警</p>
              <el-button text size="small" :loading="dismissing" @click="dismissFailed">全部清除</el-button>
            </div>
            <ul class="alert-list">
              <li v-for="alert in activeAlerts" :key="alert.id" :class="'is-' + alert.level">
                <i class="alert-dot" />
                <div class="alert-main">
                  <strong>{{ alertTitle(alert) }}</strong>
                  <p>{{ $at(alertReason(alert)) }}</p>
                  <code v-if="alert.detail" class="alert-detail" :title="alert.detail">{{ alert.detail }}</code>
                  <span class="alert-meta">{{ alert.impact }} · {{ alert.bot }} · {{ alert.time }}</span>
                </div>
                <div class="alert-actions">
                  <el-button size="small" @click="openAlert(alert)">{{ alertAction(alert) }}</el-button>
                  <el-button size="small" text type="info" :loading="dismissingId === alert.id" @click="dismissAlert(alert)">清除</el-button>
                </div>
              </li>
            </ul>
          </div>
        </el-popover>

        <div class="tele-links">
          <button type="button" class="tele-nav-btn" @click="$router.push('/knowledge')">知识全景</button>
          <button type="button" class="tele-nav-btn" @click="$router.push('/memories')">记忆星图</button>
          <el-tooltip content="刷新监控数据" placement="bottom">
            <button type="button" class="tele-icon-btn" :class="{ spinning: loading }" @click="load">
              <el-icon><Refresh /></el-icon>
            </button>
          </el-tooltip>
        </div>
      </div>
    </header>

    <!-- 2. 三栏作战室主体 -->
    <div class="mission-grid">
      <!-- 左栏：多机器人实时矩阵 + 12h 吞吐耗时波形 -->
      <aside class="mission-col col-left">
        <section class="panel-box fleet-box">
          <header class="box-head">
            <strong>机器人实时矩阵</strong>
            <span class="box-meta">{{ botList.length }} 台在线</span>
          </header>
          <div class="fleet-list">
            <button
              v-for="bot in botList"
              :key="bot.id"
              type="button"
              class="bot-card"
              :class="{ working: botFlowsFor(bot.id, bot.name).length > 0, focused: focusNodeId === `bot:${bot.id}`, off: !bot.enabled }"
              @click="toggleBotFocus(bot.id)"
            >
              <div class="bot-card-top">
                <span class="bot-name">
                  <i class="b-dot" :class="{ busy: botFlowsFor(bot.id, bot.name).length > 0, off: !bot.enabled }" />
                  <b>{{ bot.name }}</b>
                </span>
                <span v-if="botFlowsFor(bot.id, bot.name).length" class="bot-timer">
                  <template v-if="botFlowsFor(bot.id, bot.name).length > 1">
                    {{ botFlowsFor(bot.id, bot.name).length }} 并发 ·
                  </template>
                  {{ formatSec(botFlowsFor(bot.id, bot.name)[0].elapsedMs) }}
                </span>
                <span v-else class="bot-idle">{{ bot.enabled ? '待命' : '停用' }}</span>
              </div>

              <div v-if="botFlowsFor(bot.id, bot.name).length" class="bot-card-live">
                <span class="bot-step-tag">{{ botFlowsFor(bot.id, bot.name)[0].stepLabel }}</span>
                <span class="bot-msg">
                  {{ botFlowsFor(bot.id, bot.name)[0].sender }}：{{ botFlowsFor(bot.id, bot.name)[0].question }}
                </span>
              </div>
              <div v-else class="bot-card-meta">
                <span>{{ bot.conversationCount }} 个会话</span>
                <span>24h · {{ bot.messages24h }} 条</span>
              </div>
            </button>
            <EmptyState v-if="!botList.length" compact title="还没有机器人" description="前往“机器人”页添加机器人后即可实时观测。" />
          </div>
        </section>

        <section class="panel-box chart-box">
          <header class="box-head">
            <strong>12 小时吞吐与均时</strong>
            <span class="box-meta">按小时聚合</span>
          </header>
          <ThroughputChart :points="overview.hourlyTrend || []" />
        </section>
      </aside>

      <!-- 中栏：Vue Flow SVG 渐变光束拓扑 + 底部 8 步实时进度条 -->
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

        <section class="panel-box tracker-box" :class="{ 'is-live': isTrackingLive || activeReplay }">
          <header class="tracker-head">
            <div class="tracker-info">
              <span class="tracker-badge" :class="{ live: isTrackingLive, replay: activeReplay }">
                <LiveDot :active="isTrackingLive || activeReplay" :tone="isTrackingLive || activeReplay ? 'primary' : 'success'" />
                <b>{{ isTrackingLive ? '实时处理中' : activeReplay ? '并发回放中' : (trackedMessage ? '处理链路详情' : 'AI 中枢待命') }}</b>
              </span>

              <div v-if="activeFlowTotal > 1" class="tracker-pager">
                <button type="button" @click="shiftActive(-1)"><el-icon><ArrowLeft /></el-icon></button>
                <span>{{ activeIndex + 1 }}/{{ activeFlowTotal }}</span>
                <button type="button" @click="shiftActive(1)"><el-icon><ArrowRight /></el-icon></button>
              </div>

              <template v-if="trackedMessage">
                <span class="tracker-who"><b>{{ trackedMessage.sender }}</b> · {{ trackedMessage.where }}</span>
                <el-tooltip :content="trackedMessage.question" placement="top" :show-after="200">
                  <strong class="tracker-q">{{ trackedMessage.question }}</strong>
                </el-tooltip>
              </template>
              <span v-else class="tracker-empty">收到 @ 或私聊消息后，全链路处理步骤与真实知识库命中将在此实时展开</span>
            </div>

            <div v-if="trackedMessage" class="tracker-ops">
              <span v-if="trackedMessage.kbNames.length" class="tracker-kb" :title="trackedMessage.kbNames.join('、')">
                命中：{{ trackedMessage.kbNames.join(' · ') }}
              </span>
              <span v-if="!isTrackingLive && !activeReplay && trackedMessage.outcome" class="pill" :class="trackedMessage.outcome.tone">
                {{ trackedMessage.outcome.text }}
              </span>
              <span v-if="trackedMessage.msText" class="tracker-ms" :class="{ live: isTrackingLive || activeReplay }">
                {{ trackedMessage.msText }}
              </span>
              <button type="button" class="tracker-detail-btn" @click="openMessage(trackedMessage.id)">
                详情 <el-icon><ArrowRight /></el-icon>
              </button>
            </div>
          </header>

          <div v-if="trackedMessage" class="tracker-steps">
            <template v-for="(step, idx) in liveSteps" :key="step.key">
              <div v-if="idx > 0" class="step-link" :class="stepLinkClass(idx)" />
              <el-tooltip placement="top" :show-after="150" :disabled="!step.detail">
                <template #content><div class="step-tip">{{ step.detail }}</div></template>
                <button type="button" class="step-chip" :class="`is-${step.status}`" @click="openMessage(trackedMessage.id)">
                  <span class="step-head">
                    <i class="step-icon">
                      <el-icon v-if="step.status === 'done'"><Check /></el-icon>
                      <el-icon v-else-if="step.status === 'active'" class="is-spin"><Loading /></el-icon>
                      <el-icon v-else-if="step.status === 'failed'"><Close /></el-icon>
                      <el-icon v-else-if="step.status === 'skipped'"><Minus /></el-icon>
                      <span v-else class="step-dot" />
                    </i>
                    <strong class="step-name">{{ step.label }}</strong>
                  </span>
                  <span class="step-sub">
                    <template v-if="step.status === 'active'">{{ step.subLabel || '进行中' }}</template>
                    <template v-else-if="step.ms != null">{{ stageSeconds(step.ms) }}<template v-if="step.subLabel"> · {{ step.subLabel }}</template></template>
                    <template v-else>{{ step.subLabel || (step.status === 'pending' ? '待执行' : '—') }}</template>
                  </span>
                </button>
              </el-tooltip>
            </template>
          </div>
        </section>
      </main>

      <!-- 右栏：上下同屏分栏（可拖拽调比：上半实时 Trace 流，下半耗时分析瀑布图） -->
      <aside ref="rightColRef" class="mission-col col-right panel-box" :class="{ 'is-resizing': isDraggingSplit }">
        <section class="right-split-top" :style="{ flex: `0 0 ${rightTopRatio}%` }">
          <header class="right-head">
            <div class="right-title">
              <strong>实时 Trace</strong>
              <span class="box-meta">{{ recent.length }} 条</span>
            </div>
            <el-button link type="primary" size="small" @click="$router.push('/messages')">全部</el-button>
          </header>

          <div class="trace-scroll">
            <TransitionGroup name="live" tag="ul" class="trace-list">
              <li
                v-for="row in recent"
                :key="row.id"
                class="trace-item"
                :class="{ selected: traceScope === row.id || isReplayingRow(row.id) }"
                @click="pickRow(row.id)"
              >
                <div class="trace-top">
                  <LiveDot :tone="rowTone(row)" />
                  <span class="trace-who"><b>{{ row.sender || '未知用户' }}</b> · {{ row.conversation || '私聊' }}</span>
                  <span class="trace-time">{{ row.time }}</span>
                </div>
                <strong class="trace-q">{{ mentions(row.content, row.mentionNames) || '（没有文字内容）' }}</strong>
                <div class="trace-foot">
                  <div class="trace-foot-meta">
                    <span class="trace-bot" :title="row.bot">{{ row.bot }}</span>
                    <span
                      v-if="row.hitKnowledgeBases?.length"
                      class="trace-kb"
                      :title="row.hitKnowledgeBases.map(k => `${k.name}(${k.hits})`).join(' · ')"
                    >
                      {{ row.hitKnowledgeBases.map(k => `${k.name}(${k.hits})`).join(' · ') }}
                    </span>
                  </div>
                  <div class="trace-foot-right">
                    <span class="pill" :class="outcomeOf(row).tone" :title="outcomeOf(row).title">{{ outcomeOf(row).text }}</span>
                    <span class="trace-ms" :class="{ slow: rowTotal(row) > 5000 }">
                      {{ rowTotal(row) ? (rowTotal(row) / 1000).toFixed(1) + 's' : '—' }}
                    </span>
                    <div class="trace-ops">
                      <el-tooltip content="在拓扑上回放光束轨迹" placement="left" :show-after="200">
                        <button type="button" class="trace-btn" @click.stop="startSingleReplay(row)">
                          <el-icon><VideoPlay /></el-icon>
                        </button>
                      </el-tooltip>
                      <button type="button" class="trace-btn" title="查看详情" @click.stop="openMessage(row.id)">
                        <el-icon><ArrowRight /></el-icon>
                      </button>
                    </div>
                  </div>
                </div>
              </li>
            </TransitionGroup>
            <EmptyState v-if="!recent.length" compact title="暂无消息流水" description="机器人被 @ 或收到私聊后会实时滚动呈现在此。" />
          </div>
        </section>

        <div
          class="right-splitter"
          :class="{ dragging: isDraggingSplit }"
          role="separator"
          aria-orientation="horizontal"
          title="上下拖拽调整实时 Trace 与耗时分析高度，双击恢复默认"
          @pointerdown="startRightSplitDrag"
          @dblclick="resetRightSplit"
        >
          <span class="splitter-grip" />
        </div>

        <section class="right-split-bottom">
          <header class="right-head">
            <div class="right-title">
              <strong>耗时分析</strong>
              <span class="box-meta">{{ traceScope === 'average' ? '24h 平均' : '单条瀑布' }}</span>
            </div>
            <el-button v-if="traceScope !== 'average'" link type="primary" size="small" @click="traceScope = 'average'">
              切回平均
            </el-button>
          </header>

          <div class="stages-pane">
            <el-select v-model="traceScope" size="small" style="width: 100%">
              <el-option label="最近消息平均用时" value="average" />
              <el-option
                v-for="row in overview.pipelines"
                :key="row.id"
                :value="row.id"
                :label="row.time + ' · ' + (row.sender ? row.sender + '：' : '') + (mentions(row.content, row.mentionNames) || '群消息')"
              />
            </el-select>
            <div class="stage-scroll">
              <StageBars :stages="shownStages" :waterfall="traceScope !== 'average'" />
            </div>
            <p class="total-line">
              {{ traceScope === 'average' ? '平均总用时' : '总用时' }}
              <strong>{{ shownTotal == null ? '—' : (shownTotal / 1000).toFixed(2) + ' 秒' }}</strong>
            </p>
          </div>
        </section>
      </aside>
    </div>

    <!-- 3. 详情与消费抽屉 -->
    <MessageDetailDrawer v-model="detailOpen" :message-id="detailId" />

    <el-drawer v-model="costOpen" title="消费明细（按当前价格估算）" size="min(880px, 94vw)" append-to-body>
      <CostPanel ref="costPanel" class="cost-detail" />
    </el-drawer>
  </div>
</template>

<script setup lang="ts">
import { useAdminEvents } from '@/composables/useAdminEvents'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { ArrowLeft, ArrowRight, Check, Close, Loading, Minus, Refresh, VideoPlay } from '@element-plus/icons-vue'
import { api } from '@/api'
import { agentApi, type LearningStats } from '@/api/agent'
import EmptyState from '@/components/EmptyState.vue'
import CostPanel from '@/components/CostPanel.vue'
import MessageDetailDrawer from '@/components/message/MessageDetailDrawer.vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import CountUp from '@/components/fx/CountUp.vue'
import LiveDot from '@/components/fx/LiveDot.vue'
import StageBars from '@/components/fx/StageBars.vue'
import MissionFlowTopology from '@/components/dashboard/MissionFlowTopology.vue'
import ThroughputChart from '@/components/dashboard/ThroughputChart.vue'
import type { AlertItem, CostSummary, PipelineRow, SystemOverview, TimingStage } from '@/types'
import type { MissionFlow } from '@/utils/mission-topology'
import { formatMentions as mentions } from '@/utils/mentions'
import { useRouter } from 'vue-router'
import { createEmptyOverview } from '@/utils/overview'
import { sortByFlow, stageSeconds } from '@/utils/stage-meta'
import { buildLivePipelineSteps, type LivePipelineStep } from '@/utils/pipeline-steps'
import { useAuthStore } from '@/stores/auth'
import { useShellStore } from '@/stores/shell'

interface ReplayItem {
  row: PipelineRow
  tick: number // < 0 表示延迟交错入场
  runnable: number[]
  baseSteps: LivePipelineStep[]
}

const topoRef = ref<InstanceType<typeof MissionFlowTopology>>()
const activeIndex = ref(0)
const focusNodeId = ref<string | null>(null)

const RIGHT_SPLIT_KEY = 'dashboard-right-split-ratio'
const DEFAULT_RIGHT_TOP_RATIO = 42

function clampRightRatio(val: number) {
  return Math.min(78, Math.max(22, val))
}

function loadRightSplitRatio(): number {
  try {
    const raw = Number(localStorage.getItem(RIGHT_SPLIT_KEY))
    if (Number.isFinite(raw) && raw > 0) return clampRightRatio(raw)
  } catch { /* ignore storage errors */ }
  return DEFAULT_RIGHT_TOP_RATIO
}

const rightColRef = ref<HTMLElement | null>(null)
const rightTopRatio = ref<number>(loadRightSplitRatio())
const isDraggingSplit = ref(false)
let stopSplitDragCleanup: (() => void) | null = null

function persistRightSplitRatio(val: number) {
  try {
    localStorage.setItem(RIGHT_SPLIT_KEY, String(Math.round(val)))
  } catch { /* ignore storage errors */ }
}

function startRightSplitDrag(e: PointerEvent) {
  if (e.button !== 0 || !rightColRef.value) return
  e.preventDefault()
  stopSplitDragCleanup?.()
  isDraggingSplit.value = true
  const prevCursor = document.body.style.cursor
  const prevSelect = document.body.style.userSelect
  document.body.style.cursor = 'row-resize'
  document.body.style.userSelect = 'none'

  const onMove = (ev: PointerEvent) => {
    const el = rightColRef.value
    if (!el) return
    const rect = el.getBoundingClientRect()
    if (rect.height <= 0) return
    const ratio = ((ev.clientY - rect.top) / rect.height) * 100
    rightTopRatio.value = clampRightRatio(ratio)
  }

  const cleanup = () => {
    window.removeEventListener('pointermove', onMove)
    window.removeEventListener('pointerup', onEnd)
    window.removeEventListener('pointercancel', onEnd)
    document.body.style.cursor = prevCursor
    document.body.style.userSelect = prevSelect
    isDraggingSplit.value = false
    stopSplitDragCleanup = null
  }

  const onEnd = () => {
    cleanup()
    persistRightSplitRatio(rightTopRatio.value)
  }

  stopSplitDragCleanup = cleanup
  window.addEventListener('pointermove', onMove)
  window.addEventListener('pointerup', onEnd)
  window.addEventListener('pointercancel', onEnd)
}

function resetRightSplit() {
  rightTopRatio.value = DEFAULT_RIGHT_TOP_RATIO
  persistRightSplitRatio(DEFAULT_RIGHT_TOP_RATIO)
}

const overview = ref<SystemOverview>(createEmptyOverview())
const stats = ref<LearningStats | null>(null)
const loading = ref(false)
const dismissing = ref(false)
const dismissingId = ref('')
const costPanel = ref<InstanceType<typeof CostPanel>>()

// 实时递增秒表（仅在有活跃任务时运行）
const lastFetchAt = ref(Date.now())
const nowMs = ref(Date.now())
let stopwatchTimer: ReturnType<typeof setInterval> | null = null

const busy = computed(() => overview.value.active.length > 0)

watch(busy, (isBusy) => {
  if (isBusy) {
    if (stopwatchTimer == null) {
      nowMs.value = Date.now()
      stopwatchTimer = setInterval(() => {
        nowMs.value = Date.now()
      }, 250)
    }
  } else if (stopwatchTimer != null) {
    clearInterval(stopwatchTimer)
    stopwatchTimer = null
  }
}, { immediate: true })

// 多群并发轨迹回放引擎
const replayItems = ref<ReplayItem[]>([])
let replayTimer: ReturnType<typeof setInterval> | null = null

const activeReplay = computed(() => !busy.value && replayItems.value.length > 0)
const botList = computed(() => overview.value.topology?.bots || [])

function buildReplayEntry(row: PipelineRow, delayTicks = 0): ReplayItem {
  const baseSteps = buildLivePipelineSteps({
    isLive: false,
    timeline: row.timeline,
    outcome: row.outcome,
  })
  const nonSkipped = baseSteps.map((s, idx) => (s.status !== 'skipped' ? idx : -1)).filter(i => i >= 0)
  return {
    row,
    tick: -delayTicks,
    runnable: nonSkipped.length ? nonSkipped : baseSteps.map((_, idx) => idx),
    baseSteps,
  }
}

function stopReplay() {
  if (replayTimer != null) {
    clearInterval(replayTimer)
    replayTimer = null
  }
  replayItems.value = []
}

function runReplayLoop() {
  if (replayTimer != null) clearInterval(replayTimer)
  replayTimer = setInterval(() => {
    let anyActive = false
    const next: ReplayItem[] = []
    for (const item of replayItems.value) {
      const nextTick = item.tick + 1
      if (nextTick < item.runnable.length) {
        anyActive = true
        next.push({ ...item, tick: nextTick })
      }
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
  // 挑选最多 3 条不同会话的最新记录并发交错回放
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

function isReplayingRow(id: string) {
  return replayItems.value.some(item => item.row.id === id)
}

watch(busy, (isBusy) => {
  if (isBusy) stopReplay()
})

const activeFlowTotal = computed(() =>
  busy.value ? overview.value.active.length : activeReplay.value ? missionFlows.value.length : 0,
)

watch(activeFlowTotal, (len) => {
  if (len <= 0) activeIndex.value = 0
  else if (activeIndex.value >= len) activeIndex.value = len - 1
})

onBeforeUnmount(() => {
  stopReplay()
  stopSplitDragCleanup?.()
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

function onNavigate(path: string, query?: Record<string, string>) {
  router.push(query ? { path, query } : { path })
}

function formatSec(ms?: number | null) {
  if (ms == null) return '0.0s'
  return `${(Math.max(0, ms) / 1000).toFixed(1)}s`
}

async function dismissFailed() {
  try { await ElMessageBox.confirm('把当前未处理的失败/告警任务全部清除？清除后不再计入失败或告警，也不会被“重试失败任务”重新执行，历史记录仍会保留。', '清除全部告警', { confirmButtonText: '全部清除', cancelButtonText: '取消', type: 'warning' }) } catch { return }
  dismissing.value = true
  try { const { dismissed } = await api.system.dismissFailed(); ElMessage.success(`已清除 ${dismissed} 条告警`); await load(true) }
  catch (e) { ElMessage.error(e instanceof Error ? e.message : '清除失败') }
  finally { dismissing.value = false }
}
async function dismissAlert(alert: AlertItem) {
  dismissingId.value = alert.id
  try {
    await api.system.dismissFailed(alert.id)
    ElMessage.success('已清除该条告警')
    await load(true)
  } catch (e) {
    ElMessage.error(e instanceof Error ? e.message : '清除失败')
  } finally {
    dismissingId.value = ''
  }
}

const shell = useShellStore()
const router = useRouter()
const detailOpen = ref(false)
const detailId = ref('')
function openMessage(id: string) { detailId.value = id; detailOpen.value = true }

const cost = ref<CostSummary | null>(null)
const costOpen = ref(false)
const isBig = (v: number | null) => (v ?? 0) >= 10000
const wan = (v: number | null) => ((v ?? 0) / 10000).toFixed(1)
const exact = (v: number | null) => v == null ? undefined : v.toLocaleString() + ' 条'
const money = (v?: number | null) => v == null ? '—' : v >= 100 ? v.toFixed(0) : v.toFixed(2)

const alertTitle = (a: AlertItem) => a.kind === 'document' ? '知识文档索引失败' : a.kind === 'outbox' ? '回复没有发出去' : a.kind === 'inbox' ? '消息处理失败' : a.content.split('：')[0] || '告警'
const alertReason = (a: AlertItem) => { const i = a.content.indexOf('：'); return i >= 0 ? a.content.slice(i + 1) : a.content }
const alertAction = (a: AlertItem) => a.kind === 'document' ? '查看文档' : a.messageId ? '查看消息' : '查看失败消息'
function openAlert(a: AlertItem) {
  if (a.kind === 'document') router.push({ path: '/knowledge', query: a.knowledgeBaseId ? { kb: a.knowledgeBaseId } : {} })
  else if (a.messageId) openMessage(a.messageId)
  else router.push({ path: '/messages', query: { status: 'failed' } })
}
const auth = useAuthStore()

const greeting = computed(() => {
  const hour = new Date().getHours()
  return hour < 6 ? '夜深了' : hour < 12 ? '早上好' : hour < 14 ? '中午好' : hour < 18 ? '下午好' : '晚上好'
})
const activeAlerts = computed(() => overview.value.alerts.filter(alert => !alert.recovered))
const todos = computed(() => [
  { label: '人等人工', count: stats.value?.openHandoffs || 0, to: '/handoffs', tone: 'is-hot' },
  { label: '条待审核', count: stats.value?.pendingCandidates || 0, to: '/knowledge?tab=candidates', tone: 'is-info' },
  { label: '个没答上', count: stats.value?.openGaps || 0, to: '/knowledge?tab=gaps', tone: 'is-warn' },
].filter(todo => todo.count))
const queueNodes = computed(() => [
  { label: '排队', count: overview.value.queues.inbox },
  { label: '处理', count: overview.value.active.length },
  { label: '待发', count: overview.value.queues.outbox },
  { label: '失败', count: overview.value.queues.failed, tone: 'danger', to: overview.value.queues.failed ? '/messages?status=failed' : undefined },
])
const activeIds = computed(() => new Set(overview.value.active.map(task => task.id)))
const recent = computed(() => overview.value.pipelines.filter(row => !activeIds.value.has(row.id)).slice(0, 20))
const latest = computed(() => recent.value[0] || overview.value.pipelines[0] || null)

const traceScope = ref('average')
const selected = computed(() => overview.value.pipelines.find(row => row.id === traceScope.value))

const trackedActive = computed(() => {
  if (!overview.value.active.length) return null
  return overview.value.active[Math.min(activeIndex.value, overview.value.active.length - 1)] || null
})
const isTrackingLive = computed(() => Boolean(trackedActive.value))

const activeReplayItems = computed(() => replayItems.value.filter(item => item.tick >= 0))
const trackedReplayItem = computed(() => {
  if (!activeReplayItems.value.length) return null
  return activeReplayItems.value[Math.min(activeIndex.value, activeReplayItems.value.length - 1)] || activeReplayItems.value[0]
})

const trackedStaticRow = computed(() => selected.value || latest.value)

const trackedMessage = computed(() => {
  if (trackedActive.value) {
    const t = trackedActive.value
    const liveMs = (t.elapsedMs ?? 0) + Math.max(0, nowMs.value - lastFetchAt.value)
    const whereParts = [t.conversation || (t.conversationType === 'private' ? '私聊' : ''), t.bot].filter(Boolean)
    return {
      id: t.id,
      sender: t.sender || '用户',
      where: whereParts.join(' · ') || '对话',
      question: mentions(t.question, t.mentionNames) || '（图片或表情消息）',
      msText: formatSec(liveMs),
      kbNames: (t.hitKnowledgeBases || []).map(h => `${h.name}(${h.hits})`),
      outcome: null,
    }
  }
  const r = trackedReplayItem.value?.row || trackedStaticRow.value
  if (r) {
    const whereParts = [r.conversation || '私聊', r.bot, r.time].filter(Boolean)
    const total = rowTotal(r)
    return {
      id: r.id,
      sender: r.sender || '未知用户',
      where: whereParts.join(' · '),
      question: mentions(r.content, r.mentionNames) || '（没有文字内容）',
      msText: total ? `${(total / 1000).toFixed(1)}s` : '',
      kbNames: (r.hitKnowledgeBases || []).map(h => `${h.name}(${h.hits})`),
      outcome: outcomeOf(r),
    }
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
  if (trackedActive.value) {
    return buildLivePipelineSteps({
      isLive: true,
      timeline: trackedActive.value.timeline,
      activeStage: trackedActive.value.stage,
    })
  }
  if (trackedReplayItem.value) {
    return replayStepsFor(trackedReplayItem.value)
  }
  if (trackedStaticRow.value) {
    return buildLivePipelineSteps({
      isLive: false,
      timeline: trackedStaticRow.value.timeline,
      outcome: trackedStaticRow.value.outcome,
    })
  }
  return []
})

const missionFlows = computed((): MissionFlow[] => {
  if (overview.value.active.length) {
    const delta = Math.max(0, nowMs.value - lastFetchAt.value)
    return overview.value.active.map((task) => {
      const steps = buildLivePipelineSteps({
        isLive: true,
        timeline: task.timeline,
        activeStage: task.stage,
      })
      const activeStep = steps.find(s => s.status === 'active') || steps[0]
      return {
        id: task.id,
        botId: task.botId,
        botName: task.bot,
        serviceId: task.serviceId,
        serviceName: task.serviceName,
        conversationId: task.conversationId,
        conversationName: task.conversation,
        sender: task.sender || '用户',
        question: mentions(task.question, task.mentionNames) || '（图片或表情）',
        stage: task.stage,
        stepKey: activeStep.key,
        stepLabel: activeStep.label,
        stepSub: activeStep.subLabel,
        knowledgeBaseIds: task.knowledgeBaseIds,
        hitKnowledgeBases: task.hitKnowledgeBases,
        modelProfileId: task.modelProfileId,
        modelName: task.modelName,
        elapsedMs: (task.elapsedMs ?? 0) + delta,
      }
    })
  }
  if (activeReplayItems.value.length) {
    return activeReplayItems.value.map((item) => {
      const r = item.row
      const steps = replayStepsFor(item)
      const activeStep = steps.find(s => s.status === 'active') || steps[0]
      return {
        id: r.id,
        botId: r.botId,
        botName: r.bot,
        serviceId: r.serviceId,
        serviceName: r.serviceName,
        conversationId: r.conversationId,
        conversationName: r.conversation,
        sender: r.sender || '用户',
        question: mentions(r.content, r.mentionNames) || '（没有文字内容）',
        stage: activeStep.label,
        stepKey: activeStep.key,
        stepLabel: activeStep.label,
        stepSub: activeStep.subLabel,
        knowledgeBaseIds: r.knowledgeBaseIds,
        hitKnowledgeBases: r.hitKnowledgeBases,
        modelProfileId: r.modelProfileId,
        modelName: r.model?.name,
        elapsedMs: (item.tick + 1) * 950,
        isReplay: true,
        outcome: r.outcome,
      }
    })
  }
  return []
})

function botFlowsFor(botId: string, botName: string): MissionFlow[] {
  return missionFlows.value.filter(f => (f.botId && f.botId === botId) || (!f.botId && f.botName === botName))
}

function stepLinkClass(idx: number) {
  const cur = liveSteps.value[idx]
  const prev = liveSteps.value[idx - 1]
  if (!cur || !prev) return 'is-idle'
  if (cur.status === 'active') return 'is-flowing'
  if (cur.status === 'failed' || prev.status === 'failed') return 'is-failed'
  if ((prev.status === 'done' || prev.status === 'skipped') && (cur.status === 'done' || cur.status === 'skipped')) {
    return 'is-done'
  }
  return 'is-idle'
}

const successCount = computed(() => overview.value.repliedCount ?? overview.value.successfulCount)
const successRateHint = computed(() => {
  const total = overview.value.triggeredCount
  if (!total) return '24 小时内暂无已完结的处理任务'
  const ok = overview.value.successfulCount ?? 0
  const failed = overview.value.failedHandledCount ?? Math.max(0, total - ok)
  return `24 小时内正常处理 ${ok.toLocaleString()} / ${total.toLocaleString()} 条（含判断无需回复），业务失败 ${failed.toLocaleString()} 条`
})

const rowTotal = (row: PipelineRow) => row.timeline ? row.timeline.totalMs ?? 0 : row.totalMs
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
function pickRow(id: string) {
  traceScope.value = traceScope.value === id ? 'average' : id
}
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
const shownTotal = computed(() => traceScope.value === 'average' ? avgTotal.value || null : selected.value ? rowTotal(selected.value) : null)
const shownStages = computed((): TimingStage[] => {
  if (selected.value) return selected.value.timeline?.stages || legacyStages([selected.value])
  const rows = overview.value.pipelines
  const samples = rows.flatMap(row => row.timeline?.stages || [])
  if (overview.value.stageAverages.length) return sortByFlow(overview.value.stageAverages, samples)
  if (!samples.length) return rows.length ? legacyStages(rows) : []
  const groups = new Map<string, TimingStage[]>()
  for (const stage of samples) groups.set(stage.label, [...(groups.get(stage.label) || []), stage])
  return sortByFlow(Array.from(groups, ([label, group]) => ({
    label,
    ms: average(group.map(s => s.ms)),
    elapsedMs: average(group.map(s => s.elapsedMs)),
    status: group.some(s => s.status === 'failed') ? 'failed' : group.some(s => s.status === 'processing') ? 'processing' : 'success',
  })), samples)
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
useAdminEvents(['messages','system_alerts','inbox_tasks','outbox_tasks','model_calls','handoffs','knowledge_candidates','agent_runs','bots','message_stages','group_reviews','knowledge_documents'], () => load(true))
</script>

<style scoped>
.mission-dashboard {
  display: grid;
  grid-template-rows: auto minmax(0, 1fr);
  height: 100vh;
  height: 100dvh;
  padding: 12px 14px;
  gap: 12px;
  background: radial-gradient(circle at 50% 0%, rgba(14, 165, 233, 0.08), #040814 48%);
  color: #e2e8f0;
  overflow: hidden;
}

.panel-box {
  border: 1px solid rgba(148, 163, 184, 0.18);
  border-radius: 14px;
  background: rgba(9, 15, 30, 0.82);
  box-shadow: 0 10px 30px rgba(0, 0, 0, 0.36), inset 0 1px 0 rgba(255, 255, 255, 0.06);
  backdrop-filter: blur(14px);
}

/* 1. 顶部遥测栏 */
.telemetry-bar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 8px 14px;
  border: 1px solid rgba(148, 163, 184, 0.18);
  border-radius: 14px;
  background: rgba(9, 15, 30, 0.86);
  backdrop-filter: blur(14px);
}
.tele-left, .tele-right {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 12px;
}
.tele-brand {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  font-size: 13.5px;
  color: #f8fafc;
}
.tele-state {
  padding: 1px 8px;
  border-radius: 999px;
  background: rgba(52, 211, 153, 0.14);
  color: #6ee7b7;
  font-size: 10px;
  font-style: normal;
  font-weight: 700;
  letter-spacing: 0.05em;
}
.tele-state.busy { background: rgba(56, 189, 248, 0.22); color: #7dd3fc; }
.tele-state.replay { background: rgba(192, 132, 252, 0.22); color: #e9d5ff; }

.tele-kpis {
  display: inline-flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 12px;
  padding-left: 12px;
  border-left: 1px solid rgba(148, 163, 184, 0.18);
  font-size: 12px;
  color: #94a3b8;
  font-variant-numeric: tabular-nums;
}
.tele-kpis b { color: #f8fafc; font-weight: 600; margin-right: 2px; }
.tele-cost {
  padding: 2px 9px;
  border: 1px solid rgba(251, 191, 36, 0.34);
  border-radius: 999px;
  background: rgba(251, 191, 36, 0.1);
  color: #fde68a;
  font-size: 11.5px;
  cursor: pointer;
}
.tele-cost b { color: #fef3c7; margin: 0 0 0 2px; }

.tele-queues {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 3px 7px;
  border-radius: 999px;
  background: rgba(15, 23, 42, 0.65);
  border: 1px solid rgba(148, 163, 184, 0.16);
}
.tq-item {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  padding: 1px 6px;
  border: 0;
  border-radius: 999px;
  background: transparent;
  color: #94a3b8;
  font-size: 11px;
  font-variant-numeric: tabular-nums;
}
.tq-item b { color: #e2e8f0; }
.tq-item.warn b { color: #f87171; }
.tq-item.clickable { cursor: pointer; }
.tq-item.clickable:hover { background: rgba(248, 113, 113, 0.15); }

.tele-todo, .tele-alert, .tele-nav-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 28px;
  padding: 0 10px;
  border: 1px solid rgba(148, 163, 184, 0.22);
  border-radius: 8px;
  background: rgba(15, 23, 42, 0.65);
  color: #cbd5e1;
  font-size: 12px;
  cursor: pointer;
}
.tele-todo:hover, .tele-nav-btn:hover { border-color: rgba(56, 189, 248, 0.55); color: #fff; }
.tele-todo.is-hot strong { color: var(--danger); }
.tele-todo.is-info strong { color: var(--primary-text); }
.tele-todo.is-warn strong { color: var(--warning); }
.tele-alert { border-color: rgba(248, 113, 113, 0.45); color: #fca5a5; }
.alert-pulse { width: 7px; height: 7px; border-radius: 50%; background: #ef4444; box-shadow: 0 0 8px #ef4444; }
.tele-links { display: inline-flex; align-items: center; gap: 6px; }
.tele-icon-btn {
  display: grid;
  place-items: center;
  width: 28px;
  height: 28px;
  border: 1px solid rgba(148, 163, 184, 0.2);
  border-radius: 8px;
  background: rgba(15, 23, 42, 0.65);
  color: #94a3b8;
  cursor: pointer;
}
.tele-icon-btn:hover { color: #fff; border-color: rgba(56, 189, 248, 0.5); }
.tele-icon-btn.spinning .el-icon { animation: spin 0.9s linear infinite; }
@keyframes spin { to { transform: rotate(360deg); } }

/* 2. 三栏作战室主体 */
.mission-grid {
  display: grid;
  grid-template-columns: 276px minmax(0, 1fr) 338px;
  gap: 12px;
  min-height: 0;
  overflow: hidden;
}
.mission-col {
  display: flex;
  flex-direction: column;
  gap: 12px;
  min-height: 0;
  min-width: 0;
}

.box-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 10px 13px 6px;
  font-size: 12.5px;
}
.box-head strong { color: #f8fafc; font-weight: 600; }
.box-meta { color: #64748b; font-size: 11px; font-variant-numeric: tabular-nums; }

/* 左栏：机器人舰队 */
.fleet-box {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
}
.fleet-list {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 4px 10px 10px;
  display: flex;
  flex-direction: column;
  gap: 7px;
}
.bot-card {
  display: flex;
  flex-direction: column;
  gap: 5px;
  width: 100%;
  padding: 9px 11px;
  border: 1px solid rgba(148, 163, 184, 0.18);
  border-radius: 10px;
  background: rgba(15, 23, 42, 0.56);
  text-align: left;
  cursor: pointer;
  transition: border-color 0.18s ease, background 0.18s ease;
}
.bot-card:hover { border-color: rgba(56, 189, 248, 0.5); background: rgba(20, 31, 56, 0.8); }
.bot-card.focused { border-color: rgba(56, 189, 248, 0.82); background: rgba(14, 165, 233, 0.12); }
.bot-card.working {
  border-color: rgba(56, 189, 248, 0.65);
  box-shadow: 0 0 18px rgba(56, 189, 248, 0.16);
}
.bot-card.off { opacity: 0.55; }
.bot-card-top { display: flex; align-items: center; justify-content: space-between; gap: 6px; }
.bot-name { display: inline-flex; align-items: center; gap: 6px; min-width: 0; font-size: 13px; color: #f8fafc; }
.bot-name b { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.b-dot { width: 7px; height: 7px; border-radius: 50%; flex: none; background: #34d399; }
.b-dot.busy { background: #38bdf8; box-shadow: 0 0 8px #38bdf8; }
.b-dot.off { background: #64748b; }
.bot-timer { font-size: 11.5px; font-weight: 700; color: #7dd3fc; font-variant-numeric: tabular-nums; white-space: nowrap; }
.bot-idle { font-size: 11px; color: #64748b; }
.bot-card-meta { display: flex; justify-content: space-between; font-size: 11px; color: #94a3b8; font-variant-numeric: tabular-nums; }
.bot-card-live { display: flex; align-items: center; gap: 6px; min-width: 0; }
.bot-step-tag {
  flex: none;
  padding: 1px 6px;
  border-radius: 999px;
  background: rgba(56, 189, 248, 0.2);
  color: #7dd3fc;
  font-size: 10.5px;
  font-weight: 600;
}
.bot-msg { font-size: 11px; color: #cbd5e1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }

.chart-box {
  flex: none;
  padding-bottom: 6px;
}

/* 中栏：拓扑 + 焦点 8 步追踪条 */
.topo-stage {
  flex: 1;
  min-height: 0;
}
.tracker-box {
  flex: none;
  display: flex;
  flex-direction: column;
  gap: 9px;
  padding: 10px 14px;
}
.tracker-box.is-live {
  border-color: rgba(56, 189, 248, 0.5);
  box-shadow: 0 0 24px rgba(14, 165, 233, 0.14);
}
.tracker-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  min-width: 0;
}
.tracker-info { flex: 1; min-width: 0; display: flex; align-items: center; gap: 8px; }
.tracker-badge {
  flex: none;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 2px 9px;
  border-radius: 999px;
  background: rgba(52, 211, 153, 0.14);
  border: 1px solid rgba(52, 211, 153, 0.3);
  font-size: 11px;
  color: #6ee7b7;
}
.tracker-badge.live { background: rgba(56, 189, 248, 0.18); border-color: rgba(56, 189, 248, 0.45); color: #7dd3fc; }
.tracker-badge.replay { background: rgba(192, 132, 252, 0.18); border-color: rgba(192, 132, 252, 0.45); color: #e9d5ff; }

.tracker-pager {
  flex: none;
  display: inline-flex;
  align-items: center;
  gap: 3px;
  padding: 1px 5px;
  border-radius: 999px;
  background: rgba(15, 23, 42, 0.75);
  border: 1px solid rgba(148, 163, 184, 0.24);
  font-size: 10.5px;
  color: #cbd5e1;
}
.tracker-pager button {
  display: grid;
  place-items: center;
  width: 16px;
  height: 16px;
  border: 0;
  background: transparent;
  color: #94a3b8;
  cursor: pointer;
}
.tracker-who { flex: none; max-width: 210px; font-size: 12px; color: #94a3b8; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.tracker-who b { color: #f8fafc; }
.tracker-q { flex: 1; min-width: 0; font-size: 13px; color: #f8fafc; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.tracker-empty { font-size: 12px; color: #64748b; }

.tracker-ops { flex: none; display: flex; align-items: center; gap: 7px; }
.tracker-kb {
  max-width: 180px;
  padding: 2px 7px;
  border-radius: 999px;
  background: rgba(52, 211, 153, 0.14);
  border: 1px solid rgba(52, 211, 153, 0.3);
  color: #6ee7b7;
  font-size: 10.5px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.tracker-ms { font-size: 12px; font-weight: 600; color: #cbd5e1; font-variant-numeric: tabular-nums; }
.tracker-ms.live { color: #7dd3fc; }
.tracker-detail-btn {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  padding: 2px 9px;
  border: 1px solid rgba(56, 189, 248, 0.34);
  border-radius: 999px;
  background: rgba(56, 189, 248, 0.12);
  color: #7dd3fc;
  font-size: 11px;
  cursor: pointer;
}
.tracker-detail-btn:hover { background: rgba(56, 189, 248, 0.24); color: #fff; }

.tracker-steps {
  display: flex;
  align-items: center;
  overflow-x: auto;
  scrollbar-width: none;
}
.tracker-steps::-webkit-scrollbar { display: none; }
.step-link { flex: 1 0 8px; min-width: 6px; height: 2px; background: rgba(148, 163, 184, 0.18); }
.step-link.is-done { background: rgba(52, 211, 153, 0.65); }
.step-link.is-failed { background: rgba(248, 113, 113, 0.7); }
.step-link.is-flowing {
  height: 3px;
  background: linear-gradient(90deg, rgba(52, 211, 153, 0.65) 0%, #38bdf8 50%, rgba(56, 189, 248, 0.2) 100%);
  background-size: 200% 100%;
  animation: pipeFlow 1.1s linear infinite;
}
@keyframes pipeFlow { from { background-position: 100% 0; } to { background-position: -100% 0; } }

.step-chip {
  flex: 1.2 0 auto;
  min-width: 82px;
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 1px;
  padding: 5px 8px;
  border: 1px solid rgba(148, 163, 184, 0.16);
  border-radius: 9px;
  background: rgba(15, 23, 42, 0.56);
  text-align: left;
  cursor: pointer;
}
.step-chip:hover { border-color: rgba(148, 163, 184, 0.42); }
.step-head { display: flex; align-items: center; gap: 5px; width: 100%; }
.step-icon {
  display: grid;
  place-items: center;
  width: 14px;
  height: 14px;
  border-radius: 50%;
  font-size: 9px;
  flex: none;
  background: rgba(148, 163, 184, 0.14);
  color: #64748b;
}
.step-dot { width: 4px; height: 4px; border-radius: 50%; background: #475569; }
.step-name { font-size: 11.5px; font-weight: 600; color: #cbd5e1; white-space: nowrap; }
.step-sub {
  padding-left: 19px;
  font-size: 10px;
  color: #64748b;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  max-width: 100%;
  font-variant-numeric: tabular-nums;
}
.step-chip.is-done { border-color: rgba(52, 211, 153, 0.34); background: rgba(16, 185, 129, 0.08); }
.step-chip.is-done .step-icon { background: rgba(52, 211, 153, 0.22); color: #34d399; }
.step-chip.is-done .step-name { color: #ecfdf5; }
.step-chip.is-done .step-sub { color: #6ee7b7; }
.step-chip.is-active { border-color: rgba(56, 189, 248, 0.78); background: rgba(14, 165, 233, 0.18); box-shadow: 0 0 16px rgba(56, 189, 248, 0.24); }
.step-chip.is-active .step-icon { background: rgba(56, 189, 248, 0.3); color: #7dd3fc; }
.step-chip.is-active .step-name { color: #fff; }
.step-chip.is-active .step-sub { color: #7dd3fc; font-weight: 600; }
.is-spin { animation: spin 1.1s linear infinite; }
.step-chip.is-skipped { border-style: dashed; opacity: 0.68; }
.step-chip.is-failed { border-color: rgba(248, 113, 113, 0.65); background: rgba(239, 68, 68, 0.14); }
.step-tip { max-width: 340px; white-space: pre-line; line-height: 1.55; font-size: 12px; }

/* 右栏：上下双栏同屏（可拖拽调整实时 Trace 与耗时分析高度比例） */
.col-right {
  display: flex;
  flex-direction: column;
  gap: 0;
  overflow: hidden;
}
.col-right.is-resizing .trace-scroll,
.col-right.is-resizing .stage-scroll {
  pointer-events: none;
}
.right-split-top {
  flex: 0 0 42%;
  min-height: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}
.right-splitter {
  flex: none;
  height: 10px;
  display: flex;
  align-items: center;
  justify-content: center;
  cursor: row-resize;
  touch-action: none;
  user-select: none;
  background: rgba(15, 23, 42, 0.72);
  border-top: 1px solid rgba(148, 163, 184, 0.16);
  border-bottom: 1px solid rgba(148, 163, 184, 0.12);
  transition: background 0.15s ease;
}
.splitter-grip {
  width: 38px;
  height: 3px;
  border-radius: 999px;
  background: rgba(148, 163, 184, 0.42);
  transition: background 0.15s ease, width 0.15s ease, box-shadow 0.15s ease;
}
.right-splitter:hover,
.right-splitter.dragging {
  background: rgba(14, 165, 233, 0.14);
}
.right-splitter:hover .splitter-grip,
.right-splitter.dragging .splitter-grip {
  width: 54px;
  background: #38bdf8;
  box-shadow: 0 0 8px rgba(56, 189, 248, 0.65);
}
.right-split-bottom {
  flex: 1 1 0;
  min-height: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  background: rgba(6, 11, 24, 0.45);
}
.right-head {
  flex: none;
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 9px 12px;
  border-bottom: 1px solid rgba(148, 163, 184, 0.12);
}
.right-title {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  font-size: 12.5px;
}
.right-title strong { color: #f8fafc; font-weight: 600; }

.trace-scroll { flex: 1; min-height: 0; overflow-y: auto; }
.trace-list { margin: 0; padding: 0; list-style: none; }
.trace-item {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 8px 12px;
  border-bottom: 1px solid var(--line);
  cursor: pointer;
}
.trace-item:hover { background: rgba(56, 189, 248, 0.07); }
.trace-item.selected { background: rgba(56, 189, 248, 0.14); border-left: 2px solid #38bdf8; }
.trace-top { display: flex; align-items: center; gap: 7px; font-size: 11.5px; }
.trace-who { flex: 1; min-width: 0; color: var(--muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.trace-who b { color: var(--text-2); }
.trace-time { color: var(--muted); font-size: 11px; font-variant-numeric: tabular-nums; }
.trace-q { font-size: 12px; font-weight: 500; color: var(--text); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.trace-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  flex-wrap: nowrap;
  min-width: 0;
}
.trace-foot-meta {
  flex: 1 1 auto;
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 5px;
  overflow: hidden;
}
.trace-bot {
  flex: 0 1 auto;
  max-width: 88px;
  min-width: 32px;
  font-size: 10.5px;
  color: #7dd3fc;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.trace-kb {
  flex: 0 1 auto;
  min-width: 0;
  max-width: 100%;
  padding: 0 6px;
  border-radius: 999px;
  background: rgba(52, 211, 153, 0.12);
  color: #6ee7b7;
  font-size: 10px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.trace-foot-right {
  flex: none;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  white-space: nowrap;
}
.trace-foot-right .pill {
  flex: none;
  white-space: nowrap;
}
.trace-ms { flex: none; font-size: 11px; color: var(--text-2); font-variant-numeric: tabular-nums; }
.trace-ms.slow { color: var(--danger); }
.trace-ops { display: inline-flex; align-items: center; gap: 2px; }
.trace-btn {
  display: grid;
  place-items: center;
  width: 22px;
  height: 22px;
  border: 0;
  border-radius: 6px;
  background: none;
  color: var(--faint);
  cursor: pointer;
}
.trace-btn:hover { background: var(--surface-3); color: var(--primary-text); }

.stages-pane {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 9px 12px 10px;
}
.stage-scroll { flex: 1; min-height: 0; overflow-y: auto; }
.total-line { flex: none; margin: 0; padding-top: 6px; border-top: 1px solid rgba(148, 163, 184, 0.14); text-align: right; color: var(--muted); font-size: 12px; }
.total-line strong { margin-left: 4px; color: var(--text); font-size: 13.5px; font-variant-numeric: tabular-nums; }

.cost-detail { margin: 0; padding: 0; border: 0; background: transparent; }
.cost-detail :deep(h2) { display: none; }
.alert-pop-head { display: flex; align-items: center; justify-content: space-between; margin-bottom: 8px; }
.alert-pop-title { margin: 0; color: var(--muted); font-size: 12px; }
.alert-actions { display: flex; align-items: center; gap: 4px; flex-shrink: 0; }
.alert-list { display: flex; flex-direction: column; gap: 4px; max-height: min(60vh, 420px); margin: 0 -12px; padding: 0; overflow-y: auto; list-style: none; }
.alert-list li { display: grid; grid-template-columns: 8px minmax(0, 1fr) auto; align-items: start; gap: 10px; padding: 10px 12px; border-radius: var(--radius-sm); }
.alert-list li:hover { background: var(--surface-2); }
.alert-dot { width: 8px; height: 8px; margin-top: 6px; border-radius: 50%; background: var(--warning); }
.is-critical .alert-dot { background: var(--danger); }
.alert-main { display: flex; flex-direction: column; gap: 2px; min-width: 0; }
.alert-main strong { font-size: 14px; font-weight: 600; }
.alert-main p { margin: 0; color: var(--text-2); font-size: 13px; line-height: 1.5; }
.alert-meta { color: var(--muted); font-size: 12px; }
.alert-detail { display: -webkit-box; overflow: hidden; color: var(--muted); font-size: 12px; line-height: 1.5; -webkit-box-orient: vertical; -webkit-line-clamp: 2; }

@media (max-width: 1280px) {
  .mission-grid { grid-template-columns: 240px minmax(0, 1fr) 300px; }
}
@media (max-width: 1024px) {
  .mission-dashboard { height: auto; min-height: 100vh; overflow-y: auto; }
  .mission-grid { grid-template-columns: 1fr; overflow: visible; }
  .topo-stage { min-height: 440px; }
  .col-right { min-height: 540px; max-height: 680px; }
  .tele-queues { display: none; }
}
</style>
