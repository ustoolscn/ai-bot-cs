<template>
  <div
    class="m-node"
    :class="[
      `kind-${data.kind}`,
      `state-${data.state}`,
      {
        'is-dimmed': data.dimmed,
        'is-focused': data.focused,
        'is-off': data.enabled === false,
      },
    ]"
  >
    <Handle
      v-if="data.kind !== 'conv'"
      id="left"
      type="target"
      :position="Position.Left"
      class="m-handle"
    />
    <Handle
      v-if="data.kind === 'conv' || data.kind === 'bot'"
      id="right"
      type="source"
      :position="Position.Right"
      class="m-handle"
    />

    <!-- 节点主头部 -->
    <div class="m-node-head">
      <i class="m-node-dot" :class="[data.kind, data.state]" />
      <span v-if="data.kind === 'conv'" class="m-kind-tag" :class="data.convType">
        {{ data.convType === 'private' ? '私' : '群' }}
      </span>
      <strong class="m-node-title" :title="data.title">{{ data.title }}</strong>

      <em v-if="data.hitLabel" class="m-pill green">{{ data.hitLabel }}</em>
      <em v-else-if="data.badgeText" class="m-pill active">{{ data.badgeText }}</em>
      <em v-else-if="data.isDefault" class="m-pill muted">默认</em>
      <span v-else-if="data.meta" class="m-meta">{{ data.meta }}</span>
    </div>

    <!-- 次要信息行 -->
    <div class="m-node-sub" :title="data.subtitle">
      {{ data.subtitle }}
    </div>

    <!-- 实时来信预览（仅在活跃消息经过该会话/机器人时呈现） -->
    <div v-if="data.liveMessage" class="m-live-msg" :title="data.liveMessage">
      {{ data.liveMessage }}
    </div>
  </div>
</template>

<script setup lang="ts">
import { Handle, Position, type NodeProps } from '@vue-flow/core'
import type { MissionNodeData } from '@/utils/mission-topology'

defineProps<NodeProps<MissionNodeData>>()
</script>

<style scoped>
.m-node {
  position: relative;
  width: 222px;
  padding: 9px 12px;
  border-radius: 11px;
  border: 1px solid rgba(148, 163, 184, 0.24);
  background: rgba(10, 17, 34, 0.9);
  box-shadow: 0 8px 22px rgba(0, 0, 0, 0.42), inset 0 1px 0 rgba(255, 255, 255, 0.06);
  color: #e2e8f0;
  cursor: pointer;
  transition: border-color 0.2s ease, box-shadow 0.2s ease, opacity 0.2s ease;
}
.m-node.kind-bot {
  width: 220px;
  padding: 11px 13px;
  border-color: rgba(99, 102, 241, 0.36);
  background: linear-gradient(160deg, rgba(16, 26, 54, 0.95), rgba(9, 15, 30, 0.94));
}
.m-node.kind-memory,
.m-node.kind-kb,
.m-node.kind-model {
  width: 236px;
}

.m-node:hover {
  border-color: rgba(56, 189, 248, 0.65);
}
.m-node.is-dimmed {
  opacity: 0.26;
}
.m-node.is-off {
  opacity: 0.52;
}
.m-node.is-focused {
  border-color: rgba(56, 189, 248, 0.85);
  box-shadow: 0 0 20px rgba(56, 189, 248, 0.25);
}

/* 正在执行：旋转流光外框（Border Beam） */
.m-node.state-running {
  border-color: rgba(56, 189, 248, 0.88);
  box-shadow: 0 0 26px rgba(56, 189, 248, 0.28), inset 0 0 14px rgba(56, 189, 248, 0.1);
}
.m-node.kind-memory.state-running {
  border-color: rgba(232, 121, 249, 0.88);
  box-shadow: 0 0 26px rgba(232, 121, 249, 0.28);
}
.m-node.kind-kb.state-running {
  border-color: rgba(52, 211, 153, 0.9);
  box-shadow: 0 0 26px rgba(52, 211, 153, 0.3);
}
.m-node.kind-model.state-running {
  border-color: rgba(129, 140, 248, 0.9);
  box-shadow: 0 0 26px rgba(129, 140, 248, 0.3);
}
.m-node.state-done {
  border-color: rgba(52, 211, 153, 0.55);
}
.m-node.state-error {
  border-color: rgba(248, 113, 113, 0.65);
}

.m-handle {
  width: 7px;
  height: 7px;
  border: 1.5px solid #0b1326;
  background: rgba(148, 163, 184, 0.55);
}
.m-node.state-running .m-handle {
  background: #38bdf8;
}

.m-node-head {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}
.m-node-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  flex: none;
  background: #64748b;
}
.m-node-dot.conv { background: #38bdf8; }
.m-node-dot.bot { background: #34d399; }
.m-node-dot.memory { background: #e879f9; }
.m-node-dot.kb { background: #34d399; }
.m-node-dot.model { background: #818cf8; }
.m-node-dot.running {
  box-shadow: 0 0 10px currentColor;
  animation: dotPulse 1.2s ease-in-out infinite;
}
@keyframes dotPulse {
  0%, 100% { transform: scale(1); opacity: 1; }
  50% { transform: scale(1.35); opacity: 0.7; }
}

.m-kind-tag {
  flex: none;
  padding: 0 5px;
  border-radius: 4px;
  font-size: 10px;
  font-weight: 700;
  background: rgba(56, 189, 248, 0.16);
  color: #7dd3fc;
}
.m-kind-tag.private {
  background: rgba(192, 132, 252, 0.18);
  color: #e9d5ff;
}

.m-node-title {
  flex: 1;
  min-width: 0;
  font-size: 12.5px;
  font-weight: 600;
  color: #f8fafc;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.m-meta {
  flex: none;
  font-size: 10.5px;
  color: #64748b;
  font-variant-numeric: tabular-nums;
}

.m-pill {
  flex: none;
  padding: 1px 6px;
  border-radius: 999px;
  font-size: 10px;
  font-style: normal;
  font-weight: 600;
}
.m-pill.active { background: rgba(56, 189, 248, 0.22); color: #7dd3fc; }
.m-pill.green { background: rgba(52, 211, 153, 0.22); color: #6ee7b7; }
.m-pill.muted { background: rgba(148, 163, 184, 0.16); color: #cbd5e1; }

.m-node-sub {
  margin-top: 3px;
  padding-left: 13px;
  font-size: 11px;
  color: #94a3b8;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-variant-numeric: tabular-nums;
}

.m-live-msg {
  margin-top: 6px;
  padding: 4px 8px;
  border-radius: 7px;
  background: rgba(15, 23, 42, 0.85);
  border: 1px solid rgba(56, 189, 248, 0.3);
  font-size: 11px;
  color: #e0f2fe;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
</style>
