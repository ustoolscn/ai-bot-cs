<template>
  <header class="telemetry-bar">
    <div class="tele-left">
      <span class="tele-brand">
        <LiveDot :active="busy || activeReplay" :tone="busy || activeReplay ? 'primary' : 'success'" />
        <strong>{{ greeting }}，{{ username || '管理员' }}</strong>
        <em class="tele-state" :class="{ busy, replay: activeReplay }">
          {{ busy ? `LIVE · ${activeCount} 并发` : activeReplay ? `并发回放 · ${flowCount}` : 'STANDBY' }}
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
        <button type="button" class="tele-cost" title="查看消费明细" @click="$emit('openCost')">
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
          @click="node.to && $emit('navigate', node.to)"
        >
          <span>{{ node.label }}</span>
          <b>{{ node.count }}</b>
        </button>
      </div>

      <button v-for="todo in todos" :key="todo.label" type="button" class="tele-todo" :class="todo.tone" @click="$emit('navigate', todo.to)">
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
            <el-button text size="small" :loading="dismissing" @click="$emit('dismissAll')">全部清除</el-button>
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
                <el-button size="small" @click="$emit('openAlert', alert)">{{ alertAction(alert) }}</el-button>
                <el-button size="small" text type="info" :loading="dismissingId === alert.id" @click="$emit('dismissAlert', alert)">清除</el-button>
              </div>
            </li>
          </ul>
        </div>
      </el-popover>

      <div class="tele-links">
        <button type="button" class="tele-nav-btn" @click="$emit('navigate', '/knowledge')">知识全景</button>
        <button type="button" class="tele-nav-btn" @click="$emit('navigate', '/memories')">记忆星图</button>
        <el-tooltip content="刷新监控数据" placement="bottom">
          <button type="button" class="tele-icon-btn" :class="{ spinning: loading }" @click="$emit('refresh')">
            <el-icon><Refresh /></el-icon>
          </button>
        </el-tooltip>
      </div>
    </div>
  </header>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { Refresh } from '@element-plus/icons-vue'
import CountUp from '@/components/fx/CountUp.vue'
import LiveDot from '@/components/fx/LiveDot.vue'
import type { AlertItem, CostSummary, LearningStats, SystemOverview } from '@/types'

const props = defineProps<{
  username?: string
  overview: SystemOverview
  stats: LearningStats | null
  cost: CostSummary | null
  avgTotal: number
  busy: boolean
  activeReplay: boolean
  activeCount: number
  flowCount: number
  loading: boolean
  dismissing: boolean
  dismissingId: string
}>()

defineEmits<{
  (e: 'openCost'): void
  (e: 'navigate', path: string): void
  (e: 'refresh'): void
  (e: 'dismissAll'): void
  (e: 'dismissAlert', alert: AlertItem): void
  (e: 'openAlert', alert: AlertItem): void
}>()

const isBig = (v: number | null) => (v ?? 0) >= 10000
const wan = (v: number | null) => ((v ?? 0) / 10000).toFixed(1)
const exact = (v: number | null) => (v == null ? undefined : v.toLocaleString() + ' 条')
const money = (v?: number | null) => (v == null ? '—' : v >= 100 ? v.toFixed(0) : v.toFixed(2))

const greeting = computed(() => {
  const hour = new Date().getHours()
  return hour < 6 ? '夜深了' : hour < 12 ? '早上好' : hour < 14 ? '中午好' : hour < 18 ? '下午好' : '晚上好'
})
const successCount = computed(() => props.overview.repliedCount ?? props.overview.successfulCount)
const successRateHint = computed(() => {
  const total = props.overview.triggeredCount
  if (!total) return '24 小时内暂无已完结的处理任务'
  const ok = props.overview.successfulCount ?? 0
  const failed = props.overview.failedHandledCount ?? Math.max(0, total - ok)
  return `24 小时内正常处理 ${ok.toLocaleString()} / ${total.toLocaleString()} 条（含判断无需回复），业务失败 ${failed.toLocaleString()} 条`
})
const activeAlerts = computed(() => props.overview.alerts.filter(alert => !alert.recovered))
const todos = computed(() =>
  [
    { label: '人等人工', count: props.stats?.openHandoffs || 0, to: '/handoffs', tone: 'is-hot' },
    { label: '条待审核', count: props.stats?.pendingCandidates || 0, to: '/knowledge?tab=candidates', tone: 'is-info' },
    { label: '个没答上', count: props.stats?.openGaps || 0, to: '/knowledge?tab=gaps', tone: 'is-warn' },
  ].filter(todo => todo.count),
)
const queueNodes = computed(() => [
  { label: '排队', count: props.overview.queues.inbox },
  { label: '处理', count: props.overview.active.length },
  { label: '待发', count: props.overview.queues.outbox },
  {
    label: '失败',
    count: props.overview.queues.failed,
    tone: 'danger',
    to: props.overview.queues.failed ? '/messages?status=failed' : undefined,
  },
])

const alertTitle = (a: AlertItem) =>
  a.kind === 'document' ? '知识文档索引失败' : a.kind === 'outbox' ? '回复没有发出去' : a.kind === 'inbox' ? '消息处理失败' : a.content.split('：')[0] || '告警'
const alertReason = (a: AlertItem) => {
  const i = a.content.indexOf('：')
  return i >= 0 ? a.content.slice(i + 1) : a.content
}
const alertAction = (a: AlertItem) => (a.kind === 'document' ? '查看文档' : a.messageId ? '查看消息' : '查看失败消息')
</script>

<style scoped>
.telemetry-bar { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 10px; padding: 8px 14px; border: 1px solid rgba(148, 163, 184, 0.18); border-radius: 14px; background: rgba(9, 15, 30, 0.86); backdrop-filter: blur(14px); }
.tele-left, .tele-right { display: flex; flex-wrap: wrap; align-items: center; gap: 12px; }
.tele-brand { display: inline-flex; align-items: center; gap: 8px; font-size: 13.5px; color: #f8fafc; }
.tele-state { padding: 1px 8px; border-radius: 999px; background: rgba(52, 211, 153, 0.14); color: #6ee7b7; font-size: 10px; font-style: normal; font-weight: 700; letter-spacing: 0.05em; }
.tele-state.busy { background: rgba(56, 189, 248, 0.22); color: #7dd3fc; }
.tele-state.replay { background: rgba(192, 132, 252, 0.22); color: #e9d5ff; }
.tele-kpis { display: inline-flex; flex-wrap: wrap; align-items: center; gap: 12px; padding-left: 12px; border-left: 1px solid rgba(148, 163, 184, 0.18); font-size: 12px; color: #94a3b8; font-variant-numeric: tabular-nums; }
.tele-kpis b { color: #f8fafc; font-weight: 600; margin-right: 2px; }
.tele-cost { padding: 2px 9px; border: 1px solid rgba(251, 191, 36, 0.34); border-radius: 999px; background: rgba(251, 191, 36, 0.1); color: #fde68a; font-size: 11.5px; cursor: pointer; }
.tele-cost b { color: #fef3c7; margin: 0 0 0 2px; }
.tele-queues { display: inline-flex; align-items: center; gap: 4px; padding: 3px 7px; border-radius: 999px; background: rgba(15, 23, 42, 0.65); border: 1px solid rgba(148, 163, 184, 0.16); }
.tq-item { display: inline-flex; align-items: center; gap: 3px; padding: 1px 6px; border: 0; border-radius: 999px; background: transparent; color: #94a3b8; font-size: 11px; font-variant-numeric: tabular-nums; }
.tq-item b { color: #e2e8f0; }
.tq-item.warn b { color: #f87171; }
.tq-item.clickable { cursor: pointer; }
.tq-item.clickable:hover { background: rgba(248, 113, 113, 0.15); }
.tele-todo, .tele-alert, .tele-nav-btn { display: inline-flex; align-items: center; gap: 5px; height: 28px; padding: 0 10px; border: 1px solid rgba(148, 163, 184, 0.22); border-radius: 8px; background: rgba(15, 23, 42, 0.65); color: #cbd5e1; font-size: 12px; cursor: pointer; }
.tele-todo:hover, .tele-nav-btn:hover { border-color: rgba(56, 189, 248, 0.55); color: #fff; }
.tele-todo.is-hot strong { color: var(--danger); }
.tele-todo.is-info strong { color: var(--primary-text); }
.tele-todo.is-warn strong { color: var(--warning); }
.tele-alert { border-color: rgba(248, 113, 113, 0.45); color: #fca5a5; }
.alert-pulse { width: 7px; height: 7px; border-radius: 50%; background: #ef4444; box-shadow: 0 0 8px #ef4444; }
.tele-links { display: inline-flex; align-items: center; gap: 6px; }
.tele-icon-btn { display: grid; place-items: center; width: 28px; height: 28px; border: 1px solid rgba(148, 163, 184, 0.2); border-radius: 8px; background: rgba(15, 23, 42, 0.65); color: #94a3b8; cursor: pointer; }
.tele-icon-btn:hover { color: #fff; border-color: rgba(56, 189, 248, 0.5); }
.tele-icon-btn.spinning .el-icon { animation: spin 0.9s linear infinite; }
@keyframes spin { to { transform: rotate(360deg); } }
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
@media (max-width: 1024px) {
  .tele-queues { display: none; }
}
</style>
