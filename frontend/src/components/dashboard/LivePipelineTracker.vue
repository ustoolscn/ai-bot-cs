<template>
  <section class="panel-box tracker-box" :class="{ 'is-live': isLive || activeReplay }">
    <header class="tracker-head">
      <div class="tracker-info">
        <span class="tracker-badge" :class="{ live: isLive, replay: activeReplay }">
          <LiveDot :active="isLive || activeReplay" :tone="isLive || activeReplay ? 'primary' : 'success'" />
          <b>{{ isLive ? '实时处理中' : activeReplay ? '并发回放中' : (tracked ? '处理链路详情' : 'AI 中枢待命') }}</b>
        </span>

        <div v-if="activeFlowTotal > 1" class="tracker-pager">
          <button type="button" @click="$emit('shift', -1)"><el-icon><ArrowLeft /></el-icon></button>
          <span>{{ activeIndex + 1 }}/{{ activeFlowTotal }}</span>
          <button type="button" @click="$emit('shift', 1)"><el-icon><ArrowRight /></el-icon></button>
        </div>

        <template v-if="tracked">
          <span class="tracker-who"><b>{{ tracked.sender }}</b> · {{ tracked.where }}</span>
          <el-tooltip :content="tracked.question" placement="top" :show-after="200">
            <strong class="tracker-q">{{ tracked.question }}</strong>
          </el-tooltip>
        </template>
        <span v-else class="tracker-empty">收到 @ 或私聊消息后，全链路处理步骤与真实知识库命中将在此实时展开</span>
      </div>

      <div v-if="tracked" class="tracker-ops">
        <span v-if="tracked.kbNames.length" class="tracker-kb" :title="tracked.kbNames.join('、')">
          命中：{{ tracked.kbNames.join(' · ') }}
        </span>
        <span v-if="!isLive && !activeReplay && tracked.outcome" class="pill" :class="tracked.outcome.tone">
          {{ tracked.outcome.text }}
        </span>
        <span v-if="tracked.msText" class="tracker-ms" :class="{ live: isLive || activeReplay }">
          {{ tracked.msText }}
        </span>
        <button type="button" class="tracker-detail-btn" @click="$emit('openMessage', tracked.id)">
          详情 <el-icon><ArrowRight /></el-icon>
        </button>
      </div>
    </header>

    <div v-if="tracked" class="tracker-steps">
      <template v-for="(step, idx) in steps" :key="step.key">
        <div v-if="idx > 0" class="step-link" :class="stepLinkClass(idx)" />
        <el-tooltip placement="top" :show-after="150" :disabled="!step.detail">
          <template #content><div class="step-tip">{{ step.detail }}</div></template>
          <button type="button" class="step-chip" :class="`is-${step.status}`" @click="$emit('openMessage', tracked.id)">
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
              <template v-else-if="step.ms != null">
                {{ stageSeconds(step.ms) }}<template v-if="step.subLabel"> · {{ step.subLabel }}</template>
              </template>
              <template v-else>{{ step.subLabel || (step.status === 'pending' ? '待执行' : '—') }}</template>
            </span>
          </button>
        </el-tooltip>
      </template>
    </div>
  </section>
</template>

<script setup lang="ts">
import { ArrowLeft, ArrowRight, Check, Close, Loading, Minus } from '@element-plus/icons-vue'
import LiveDot from '@/components/fx/LiveDot.vue'
import { stageSeconds } from '@/utils/stage-meta'
import type { LivePipelineStep } from '@/utils/pipeline-steps'

export interface TrackedMessageView {
  id: string
  sender: string
  where: string
  question: string
  msText: string
  kbNames: string[]
  outcome: { text: string; tone: string; title?: string } | null
}

const props = defineProps<{
  isLive: boolean
  activeReplay: boolean
  activeFlowTotal: number
  activeIndex: number
  tracked: TrackedMessageView | null
  steps: LivePipelineStep[]
}>()

defineEmits<{
  (e: 'shift', delta: number): void
  (e: 'openMessage', id: string): void
}>()

function stepLinkClass(idx: number) {
  const cur = props.steps[idx]
  const prev = props.steps[idx - 1]
  if (!cur || !prev) return 'is-idle'
  if (cur.status === 'active') return 'is-flowing'
  if (cur.status === 'failed' || prev.status === 'failed') return 'is-failed'
  if ((prev.status === 'done' || prev.status === 'skipped') && (cur.status === 'done' || cur.status === 'skipped')) {
    return 'is-done'
  }
  return 'is-idle'
}
</script>

<style scoped>
.panel-box { border: 1px solid rgba(148, 163, 184, 0.18); border-radius: 14px; background: rgba(9, 15, 30, 0.82); box-shadow: 0 10px 30px rgba(0, 0, 0, 0.36), inset 0 1px 0 rgba(255, 255, 255, 0.06); backdrop-filter: blur(14px); }
.tracker-box { flex: none; display: flex; flex-direction: column; gap: 9px; padding: 10px 14px; }
.tracker-box.is-live { border-color: rgba(56, 189, 248, 0.5); box-shadow: 0 0 24px rgba(14, 165, 233, 0.14); }
.tracker-head { display: flex; align-items: center; justify-content: space-between; gap: 10px; min-width: 0; }
.tracker-info { flex: 1; min-width: 0; display: flex; align-items: center; gap: 8px; }
.tracker-badge { flex: none; display: inline-flex; align-items: center; gap: 6px; padding: 2px 9px; border-radius: 999px; background: rgba(52, 211, 153, 0.14); border: 1px solid rgba(52, 211, 153, 0.3); font-size: 11px; color: #6ee7b7; }
.tracker-badge.live { background: rgba(56, 189, 248, 0.18); border-color: rgba(56, 189, 248, 0.45); color: #7dd3fc; }
.tracker-badge.replay { background: rgba(192, 132, 252, 0.18); border-color: rgba(192, 132, 252, 0.45); color: #e9d5ff; }
.tracker-pager { flex: none; display: inline-flex; align-items: center; gap: 3px; padding: 1px 5px; border-radius: 999px; background: rgba(15, 23, 42, 0.75); border: 1px solid rgba(148, 163, 184, 0.24); font-size: 10.5px; color: #cbd5e1; }
.tracker-pager button { display: grid; place-items: center; width: 16px; height: 16px; border: 0; background: transparent; color: #94a3b8; cursor: pointer; }
.tracker-who { flex: none; max-width: 210px; font-size: 12px; color: #94a3b8; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.tracker-who b { color: #f8fafc; }
.tracker-q { flex: 1; min-width: 0; font-size: 13px; color: #f8fafc; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.tracker-empty { font-size: 12px; color: #64748b; }
.tracker-ops { flex: none; display: flex; align-items: center; gap: 7px; }
.tracker-kb { max-width: 180px; padding: 2px 7px; border-radius: 999px; background: rgba(52, 211, 153, 0.14); border: 1px solid rgba(52, 211, 153, 0.3); color: #6ee7b7; font-size: 10.5px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.tracker-ms { font-size: 12px; font-weight: 600; color: #cbd5e1; font-variant-numeric: tabular-nums; }
.tracker-ms.live { color: #7dd3fc; }
.tracker-detail-btn { display: inline-flex; align-items: center; gap: 2px; padding: 2px 9px; border: 1px solid rgba(56, 189, 248, 0.34); border-radius: 999px; background: rgba(56, 189, 248, 0.12); color: #7dd3fc; font-size: 11px; cursor: pointer; }
.tracker-detail-btn:hover { background: rgba(56, 189, 248, 0.24); color: #fff; }
.tracker-steps { display: flex; align-items: center; overflow-x: auto; scrollbar-width: none; }
.tracker-steps::-webkit-scrollbar { display: none; }
.step-link { flex: 1 0 8px; min-width: 6px; height: 2px; background: rgba(148, 163, 184, 0.18); }
.step-link.is-done { background: rgba(52, 211, 153, 0.65); }
.step-link.is-failed { background: rgba(248, 113, 113, 0.7); }
.step-link.is-flowing { height: 3px; background: linear-gradient(90deg, rgba(52, 211, 153, 0.65) 0%, #38bdf8 50%, rgba(56, 189, 248, 0.2) 100%); background-size: 200% 100%; animation: pipeFlow 1.1s linear infinite; }
@keyframes pipeFlow { from { background-position: 100% 0; } to { background-position: -100% 0; } }
@keyframes spin { to { transform: rotate(360deg); } }
.step-chip { flex: 1.2 0 auto; min-width: 82px; display: flex; flex-direction: column; align-items: flex-start; gap: 1px; padding: 5px 8px; border: 1px solid rgba(148, 163, 184, 0.16); border-radius: 9px; background: rgba(15, 23, 42, 0.56); text-align: left; cursor: pointer; }
.step-chip:hover { border-color: rgba(148, 163, 184, 0.42); }
.step-head { display: flex; align-items: center; gap: 5px; width: 100%; }
.step-icon { display: grid; place-items: center; width: 14px; height: 14px; border-radius: 50%; font-size: 9px; flex: none; background: rgba(148, 163, 184, 0.14); color: #64748b; }
.step-dot { width: 4px; height: 4px; border-radius: 50%; background: #475569; }
.step-name { font-size: 11.5px; font-weight: 600; color: #cbd5e1; white-space: nowrap; }
.step-sub { padding-left: 19px; font-size: 10px; color: #64748b; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; max-width: 100%; font-variant-numeric: tabular-nums; }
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
</style>
