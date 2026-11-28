<template>
  <div class="mission-topo-wrap">
    <!-- 顶部微信息条：三列角色提示 + 快捷视图控制 -->
    <div class="topo-toolbar">
      <div class="topo-legend">
        <span class="leg-item"><i class="dot conv" />群聊 / 私聊</span>
        <span class="leg-item"><i class="dot bot" />机器人</span>
        <span class="leg-item"><i class="dot mem" />记忆中枢</span>
        <span class="leg-item"><i class="dot kb" />知识库</span>
        <span class="leg-item"><i class="dot model" />大模型</span>
      </div>
      <div class="topo-ops">
        <button v-if="focusNodeId" type="button" class="topo-btn" @click="emit('focus', null)">
          取消聚焦
        </button>
        <button type="button" class="topo-btn" @click="fitNow">适配视图</button>
        <button
          v-if="canReplay"
          type="button"
          class="topo-btn"
          :class="{ active: isReplay }"
          @click="emit('toggleReplay')"
        >
          {{ isReplay ? '停止回放' : '回放最近轨迹' }}
        </button>
      </div>
    </div>

    <VueFlow
      class="mission-flow"
      :nodes="graph.nodes"
      :edges="graph.edges"
      :nodes-draggable="false"
      :nodes-connectable="false"
      :elements-selectable="false"
      :min-zoom="0.45"
      :max-zoom="1.65"
      @node-click="onNodeClick"
      @pane-click="emit('focus', null)"
      @init="onInit"
    >
      <Background :gap="26" :size="1.2" pattern-color="rgba(148, 163, 184, 0.16)" />
      <Controls position="bottom-right" :show-interactive="false" />

      <template #node-mission="nodeProps">
        <TopologyNode v-bind="nodeProps" />
      </template>

      <template #edge-beam="edgeProps">
        <AnimatedBeamEdge v-bind="edgeProps" />
      </template>
    </VueFlow>

    <div v-if="!topology?.bots?.length" class="topo-empty">
      <span>暂无接入的机器人，配置机器人与群聊后将自动生成实时神经拓扑</span>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, watch } from 'vue'
import { VueFlow, useVueFlow, type NodeMouseEvent } from '@vue-flow/core'
import { Background } from '@vue-flow/background'
import { Controls } from '@vue-flow/controls'
import '@vue-flow/core/dist/style.css'
import '@vue-flow/core/dist/theme-default.css'
import '@vue-flow/controls/dist/style.css'

import type { SystemTopology } from '@/types'
import { buildMissionGraph, type MissionFlow, type MissionNodeData } from '@/utils/mission-topology'
import TopologyNode from './TopologyNode.vue'
import AnimatedBeamEdge from './AnimatedBeamEdge.vue'

const props = defineProps<{
  topology?: SystemTopology
  flows: MissionFlow[]
  focusNodeId?: string | null
  canReplay?: boolean
  isReplay?: boolean
}>()

const emit = defineEmits<{
  focus: [nodeId: string | null]
  openMessage: [messageId: string]
  navigate: [path: string, query?: Record<string, string>]
  toggleReplay: []
}>()

const { fitView } = useVueFlow()

const graph = computed(() => buildMissionGraph(props.topology, props.flows, props.focusNodeId))

function fitNow() {
  void fitView({ padding: 0.12, duration: 280 })
}

function onInit() {
  nextTick(() => fitNow())
}

watch(
  () => [props.topology?.bots.length, props.topology?.conversations.length, props.topology?.knowledgeBases.length],
  () => {
    nextTick(() => fitNow())
  },
)

function onNodeClick(evt: NodeMouseEvent) {
  const node = evt.node
  const data = node.data as MissionNodeData | undefined
  if (!data) return
  if (data.flowId) {
    emit('openMessage', data.flowId)
    return
  }
  if (data.kind === 'bot') {
    emit('focus', props.focusNodeId === node.id ? null : node.id)
  } else if (data.kind === 'memory') {
    emit('navigate', '/memories')
  } else if (data.kind === 'kb') {
    emit('navigate', '/knowledge', { kb: data.rawId })
  } else if (data.kind === 'model') {
    emit('navigate', '/models')
  } else if (data.kind === 'conv') {
    emit('navigate', '/conversations', { id: data.rawId })
  }
}

defineExpose({ fitView: fitNow })
</script>

<style scoped>
.mission-topo-wrap {
  position: relative;
  width: 100%;
  height: 100%;
  min-height: 280px;
  border: 1px solid rgba(148, 163, 184, 0.16);
  border-radius: 14px;
  background: radial-gradient(circle at 50% 45%, rgba(14, 165, 233, 0.08), rgba(6, 11, 24, 0.94) 68%);
  overflow: hidden;
}

.topo-toolbar {
  position: absolute;
  top: 10px;
  left: 12px;
  right: 12px;
  z-index: 8;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  pointer-events: none;
}
.topo-legend, .topo-ops {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  padding: 4px 10px;
  border-radius: 999px;
  border: 1px solid rgba(148, 163, 184, 0.18);
  background: rgba(8, 14, 28, 0.8);
  backdrop-filter: blur(10px);
  pointer-events: auto;
}
.leg-item {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 11px;
  color: #94a3b8;
  white-space: nowrap;
}
.leg-item .dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
}
.dot.conv { background: #38bdf8; }
.dot.bot { background: #34d399; }
.dot.mem { background: #e879f9; }
.dot.kb { background: #34d399; box-shadow: 0 0 6px #34d399; }
.dot.model { background: #818cf8; }

.topo-btn {
  padding: 2px 9px;
  border: 1px solid transparent;
  border-radius: 999px;
  background: transparent;
  color: #cbd5e1;
  font-size: 11px;
  font-weight: 500;
  cursor: pointer;
  white-space: nowrap;
}
.topo-btn:hover { background: rgba(148, 163, 184, 0.16); color: #fff; }
.topo-btn.active {
  background: rgba(56, 189, 248, 0.18);
  border-color: rgba(56, 189, 248, 0.48);
  color: #7dd3fc;
}

.mission-flow {
  width: 100%;
  height: 100%;
}

.mission-flow :deep(.vue-flow__controls) {
  border: 1px solid rgba(148, 163, 184, 0.22);
  border-radius: 10px;
  background: rgba(9, 15, 30, 0.86);
  box-shadow: 0 6px 20px rgba(0, 0, 0, 0.45);
  overflow: hidden;
}
.mission-flow :deep(.vue-flow__controls-button) {
  background: transparent;
  border-bottom: 1px solid rgba(148, 163, 184, 0.14);
  color: #94a3b8;
  fill: #94a3b8;
}
.mission-flow :deep(.vue-flow__controls-button:hover) {
  background: rgba(56, 189, 248, 0.14);
  color: #f8fafc;
  fill: #f8fafc;
}

.topo-empty {
  position: absolute;
  inset: 0;
  display: grid;
  place-items: center;
  pointer-events: none;
  color: #64748b;
  font-size: 13px;
}

@media (max-width: 960px) {
  .topo-legend { display: none; }
}
</style>
