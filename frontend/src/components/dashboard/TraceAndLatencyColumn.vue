<template>
  <aside ref="rightColRef" class="mission-col col-right panel-box" :class="{ 'is-resizing': isDraggingSplit }">
    <section class="right-split-top" :style="{ flex: `0 0 ${rightTopRatio}%` }">
      <header class="right-head">
        <div class="right-title">
          <strong>实时 Trace</strong>
          <span class="box-meta">{{ recent.length }} 条</span>
        </div>
        <el-button link type="primary" size="small" @click="$emit('viewAllMessages')">全部</el-button>
      </header>

      <div class="trace-scroll">
        <TransitionGroup name="live" tag="ul" class="trace-list">
          <li
            v-for="row in recent"
            :key="row.id"
            class="trace-item"
            :class="{ selected: traceScope === row.id || replayingIds.has(row.id) }"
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
                    <button type="button" class="trace-btn" @click.stop="$emit('replayRow', row)">
                      <el-icon><VideoPlay /></el-icon>
                    </button>
                  </el-tooltip>
                  <button type="button" class="trace-btn" title="查看详情" @click.stop="$emit('openMessage', row.id)">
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
      @pointerdown="startSplitDrag"
      @dblclick="resetSplit"
    >
      <span class="splitter-grip" />
    </div>

    <section class="right-split-bottom">
      <header class="right-head">
        <div class="right-title">
          <strong>耗时分析</strong>
          <span class="box-meta">{{ traceScope === 'average' ? '24h 平均' : '单条瀑布' }}</span>
        </div>
        <el-button v-if="traceScope !== 'average'" link type="primary" size="small" @click="$emit('update:traceScope', 'average')">
          切回平均
        </el-button>
      </header>

      <div class="stages-pane">
        <el-select :model-value="traceScope" size="small" style="width: 100%" @update:model-value="(v: string) => $emit('update:traceScope', String(v))">
          <el-option label="最近消息平均用时" value="average" />
          <el-option
            v-for="row in pipelines"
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
</template>

<script setup lang="ts">
import { onBeforeUnmount, ref } from 'vue'
import { ArrowRight, VideoPlay } from '@element-plus/icons-vue'
import EmptyState from '@/components/EmptyState.vue'
import LiveDot from '@/components/fx/LiveDot.vue'
import StageBars from '@/components/fx/StageBars.vue'
import { formatMentions as mentions } from '@/utils/mentions'
import type { PipelineRow, TimingStage } from '@/types'

const RIGHT_SPLIT_KEY = 'dashboard-right-split-ratio'
const DEFAULT_RIGHT_TOP_RATIO = 42

function clampRightRatio(val: number) {
  return Math.min(78, Math.max(22, val))
}

function loadRightSplitRatio(): number {
  try {
    const raw = Number(localStorage.getItem(RIGHT_SPLIT_KEY))
    if (Number.isFinite(raw) && raw > 0) return clampRightRatio(raw)
  } catch { /* ignore */ }
  return DEFAULT_RIGHT_TOP_RATIO
}

function persistRightSplitRatio(val: number) {
  try { localStorage.setItem(RIGHT_SPLIT_KEY, String(Math.round(val))) } catch { /* ignore */ }
}

const props = defineProps<{
  recent: PipelineRow[]
  pipelines: PipelineRow[]
  traceScope: string
  replayingIds: Set<string>
  shownStages: TimingStage[]
  shownTotal: number | null
  rowTotal: (row: PipelineRow) => number
  rowTone: (row: PipelineRow) => 'success' | 'warning' | 'danger' | 'muted'
  outcomeOf: (row: PipelineRow) => { text: string; tone: string; title?: string }
}>()

const emit = defineEmits<{
  (e: 'update:traceScope', value: string): void
  (e: 'viewAllMessages'): void
  (e: 'replayRow', row: PipelineRow): void
  (e: 'openMessage', id: string): void
}>()

const rightColRef = ref<HTMLElement | null>(null)
const rightTopRatio = ref<number>(loadRightSplitRatio())
const isDraggingSplit = ref(false)
let stopDragCleanup: (() => void) | null = null

function pickRow(id: string) {
  emit('update:traceScope', props.traceScope === id ? 'average' : id)
}

function startSplitDrag(e: PointerEvent) {
  if (e.button !== 0 || !rightColRef.value) return
  e.preventDefault()
  stopDragCleanup?.()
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
    rightTopRatio.value = clampRightRatio(((ev.clientY - rect.top) / rect.height) * 100)
  }
  const cleanup = () => {
    window.removeEventListener('pointermove', onMove)
    window.removeEventListener('pointerup', onEnd)
    window.removeEventListener('pointercancel', onEnd)
    document.body.style.cursor = prevCursor
    document.body.style.userSelect = prevSelect
    isDraggingSplit.value = false
    stopDragCleanup = null
  }
  const onEnd = () => {
    cleanup()
    persistRightSplitRatio(rightTopRatio.value)
  }
  stopDragCleanup = cleanup
  window.addEventListener('pointermove', onMove)
  window.addEventListener('pointerup', onEnd)
  window.addEventListener('pointercancel', onEnd)
}

function resetSplit() {
  rightTopRatio.value = DEFAULT_RIGHT_TOP_RATIO
  persistRightSplitRatio(DEFAULT_RIGHT_TOP_RATIO)
}

onBeforeUnmount(() => {
  stopDragCleanup?.()
})
</script>

<style scoped>
.panel-box { border: 1px solid rgba(148, 163, 184, 0.18); border-radius: 14px; background: rgba(9, 15, 30, 0.82); box-shadow: 0 10px 30px rgba(0, 0, 0, 0.36), inset 0 1px 0 rgba(255, 255, 255, 0.06); backdrop-filter: blur(14px); }
.box-meta { color: #64748b; font-size: 11px; font-variant-numeric: tabular-nums; }
.col-right { display: flex; flex-direction: column; gap: 0; overflow: hidden; min-height: 0; min-width: 0; }
.col-right.is-resizing .trace-scroll, .col-right.is-resizing .stage-scroll { pointer-events: none; }
.right-split-top { flex: 0 0 42%; min-height: 0; display: flex; flex-direction: column; overflow: hidden; }
.right-splitter { flex: none; height: 10px; display: flex; align-items: center; justify-content: center; cursor: row-resize; touch-action: none; user-select: none; background: rgba(15, 23, 42, 0.72); border-top: 1px solid rgba(148, 163, 184, 0.16); border-bottom: 1px solid rgba(148, 163, 184, 0.12); transition: background 0.15s ease; }
.splitter-grip { width: 38px; height: 3px; border-radius: 999px; background: rgba(148, 163, 184, 0.42); transition: background 0.15s ease, width 0.15s ease, box-shadow 0.15s ease; }
.right-splitter:hover, .right-splitter.dragging { background: rgba(14, 165, 233, 0.14); }
.right-splitter:hover .splitter-grip, .right-splitter.dragging .splitter-grip { width: 54px; background: #38bdf8; box-shadow: 0 0 8px rgba(56, 189, 248, 0.65); }
.right-split-bottom { flex: 1 1 0; min-height: 0; display: flex; flex-direction: column; overflow: hidden; background: rgba(6, 11, 24, 0.45); }
.right-head { flex: none; display: flex; align-items: center; justify-content: space-between; padding: 9px 12px; border-bottom: 1px solid rgba(148, 163, 184, 0.12); }
.right-title { display: inline-flex; align-items: center; gap: 7px; font-size: 12.5px; }
.right-title strong { color: #f8fafc; font-weight: 600; }
.trace-scroll { flex: 1; min-height: 0; overflow-y: auto; }
.trace-list { margin: 0; padding: 0; list-style: none; }
.trace-item { display: flex; flex-direction: column; gap: 4px; padding: 8px 12px; border-bottom: 1px solid var(--line); cursor: pointer; }
.trace-item:hover { background: rgba(56, 189, 248, 0.07); }
.trace-item.selected { background: rgba(56, 189, 248, 0.14); border-left: 2px solid #38bdf8; }
.trace-top { display: flex; align-items: center; gap: 7px; font-size: 11.5px; }
.trace-who { flex: 1; min-width: 0; color: var(--muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.trace-who b { color: var(--text-2); }
.trace-time { color: var(--muted); font-size: 11px; font-variant-numeric: tabular-nums; }
.trace-q { font-size: 12px; font-weight: 500; color: var(--text); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.trace-foot { display: flex; align-items: center; justify-content: space-between; gap: 6px; flex-wrap: nowrap; min-width: 0; }
.trace-foot-meta { flex: 1 1 auto; min-width: 0; display: flex; align-items: center; gap: 5px; overflow: hidden; }
.trace-bot { flex: 0 1 auto; max-width: 88px; min-width: 32px; font-size: 10.5px; color: #7dd3fc; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.trace-kb { flex: 0 1 auto; min-width: 0; max-width: 100%; padding: 0 6px; border-radius: 999px; background: rgba(52, 211, 153, 0.12); color: #6ee7b7; font-size: 10px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.trace-foot-right { flex: none; display: inline-flex; align-items: center; gap: 5px; white-space: nowrap; }
.trace-foot-right .pill { flex: none; white-space: nowrap; }
.trace-ms { flex: none; font-size: 11px; color: var(--text-2); font-variant-numeric: tabular-nums; }
.trace-ms.slow { color: var(--danger); }
.trace-ops { display: inline-flex; align-items: center; gap: 2px; }
.trace-btn { display: grid; place-items: center; width: 22px; height: 22px; border: 0; border-radius: 6px; background: none; color: var(--faint); cursor: pointer; }
.trace-btn:hover { background: var(--surface-3); color: var(--primary-text); }
.stages-pane { flex: 1; min-height: 0; display: flex; flex-direction: column; gap: 8px; padding: 9px 12px 10px; }
.stage-scroll { flex: 1; min-height: 0; overflow-y: auto; }
.total-line { flex: none; margin: 0; padding-top: 6px; border-top: 1px solid rgba(148, 163, 184, 0.14); text-align: right; color: var(--muted); font-size: 12px; }
.total-line strong { margin-left: 4px; color: var(--text); font-size: 13.5px; font-variant-numeric: tabular-nums; }
@media (max-width: 1024px) {
  .col-right { min-height: 540px; max-height: 680px; }
}
</style>
