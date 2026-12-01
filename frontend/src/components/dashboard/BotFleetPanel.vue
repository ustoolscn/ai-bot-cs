<template>
  <section class="panel-box fleet-box">
    <header class="box-head">
      <strong>机器人实时矩阵</strong>
      <span class="box-meta">{{ bots.length }} 台在线</span>
    </header>
    <div class="fleet-list">
      <button
        v-for="bot in bots"
        :key="bot.id"
        type="button"
        class="bot-card"
        :class="{ working: flowsFor(bot.id, bot.name).length > 0, focused: focusNodeId === `bot:${bot.id}`, off: !bot.enabled }"
        @click="$emit('toggleFocus', bot.id)"
      >
        <div class="bot-card-top">
          <span class="bot-name">
            <i class="b-dot" :class="{ busy: flowsFor(bot.id, bot.name).length > 0, off: !bot.enabled }" />
            <b>{{ bot.name }}</b>
          </span>
          <span v-if="flowsFor(bot.id, bot.name).length" class="bot-timer">
            <template v-if="flowsFor(bot.id, bot.name).length > 1">{{ flowsFor(bot.id, bot.name).length }} 并发 · </template>
            {{ formatSec(flowsFor(bot.id, bot.name)[0].elapsedMs) }}
          </span>
          <span v-else class="bot-idle">{{ bot.enabled ? '待命' : '停用' }}</span>
        </div>

        <div v-if="flowsFor(bot.id, bot.name).length" class="bot-card-live">
          <span class="bot-step-tag">{{ flowsFor(bot.id, bot.name)[0].stepLabel }}</span>
          <span class="bot-msg">
            {{ flowsFor(bot.id, bot.name)[0].sender }}：{{ flowsFor(bot.id, bot.name)[0].question }}
          </span>
        </div>
        <div v-else class="bot-card-meta">
          <span>{{ bot.conversationCount }} 个会话</span>
          <span>24h · {{ bot.messages24h }} 条</span>
        </div>
      </button>
      <EmptyState v-if="!bots.length" compact title="还没有机器人" description="前往“机器人”页添加机器人后即可实时观测。" />
    </div>
  </section>
</template>

<script setup lang="ts">
import EmptyState from '@/components/EmptyState.vue'
import type { TopologyBot } from '@/types'
import type { MissionFlow } from '@/utils/mission-topology'

const props = defineProps<{
  bots: TopologyBot[]
  flows: MissionFlow[]
  focusNodeId: string | null
}>()

defineEmits<{
  (e: 'toggleFocus', botId: string): void
}>()

function flowsFor(botId: string, botName: string): MissionFlow[] {
  return props.flows.filter(f => (f.botId && f.botId === botId) || (!f.botId && f.botName === botName))
}

function formatSec(ms?: number | null) {
  if (ms == null) return '0.0s'
  return `${(Math.max(0, ms) / 1000).toFixed(1)}s`
}
</script>

<style scoped>
.panel-box { border: 1px solid rgba(148, 163, 184, 0.18); border-radius: 14px; background: rgba(9, 15, 30, 0.82); box-shadow: 0 10px 30px rgba(0, 0, 0, 0.36), inset 0 1px 0 rgba(255, 255, 255, 0.06); backdrop-filter: blur(14px); }
.box-head { display: flex; align-items: center; justify-content: space-between; padding: 10px 13px 6px; font-size: 12.5px; }
.box-head strong { color: #f8fafc; font-weight: 600; }
.box-meta { color: #64748b; font-size: 11px; font-variant-numeric: tabular-nums; }
.fleet-box { flex: 1; min-height: 0; display: flex; flex-direction: column; }
.fleet-list { flex: 1; min-height: 0; overflow-y: auto; padding: 4px 10px 10px; display: flex; flex-direction: column; gap: 7px; }
.bot-card { display: flex; flex-direction: column; gap: 5px; width: 100%; padding: 9px 11px; border: 1px solid rgba(148, 163, 184, 0.18); border-radius: 10px; background: rgba(15, 23, 42, 0.56); text-align: left; cursor: pointer; transition: border-color 0.18s ease, background 0.18s ease; }
.bot-card:hover { border-color: rgba(56, 189, 248, 0.5); background: rgba(20, 31, 56, 0.8); }
.bot-card.focused { border-color: rgba(56, 189, 248, 0.82); background: rgba(14, 165, 233, 0.12); }
.bot-card.working { border-color: rgba(56, 189, 248, 0.65); box-shadow: 0 0 18px rgba(56, 189, 248, 0.16); }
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
.bot-step-tag { flex: none; padding: 1px 6px; border-radius: 999px; background: rgba(56, 189, 248, 0.2); color: #7dd3fc; font-size: 10.5px; font-weight: 600; }
.bot-msg { font-size: 11px; color: #cbd5e1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
</style>
