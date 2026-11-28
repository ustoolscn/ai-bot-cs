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
    :title="nodeTooltip"
  >
    <Handle
      v-if="data.kind !== 'conv'"
      id="left"
      type="target"
      :position="Position.Left"
      class="m-handle"
    />
    <Handle
      v-if="data.kind === 'conv' || data.kind === 'service' || data.kind === 'bot'"
      id="right"
      type="source"
      :position="Position.Right"
      class="m-handle"
    />

    <!-- 节点主头部（固定单行） -->
    <div class="m-node-head">
      <i class="m-node-dot" :class="[data.kind, data.state]" />
      <span v-if="data.kind === 'conv'" class="m-kind-tag" :class="data.convType">
        {{ data.convType === 'private' ? '私' : '群' }}
      </span>
      <span v-else-if="data.kind === 'service'" class="m-kind-tag service">客服</span>
      <strong class="m-node-title">{{ data.title }}</strong>

      <em v-if="data.hitLabel" class="m-pill green">{{ data.hitLabel }}</em>
      <em v-else-if="data.badgeText" class="m-pill active">{{ data.badgeText }}</em>
      <span v-else-if="data.meta" class="m-meta">{{ data.meta }}</span>
    </div>

    <!-- AI 客服第二行：直接展示该客服绑定的大模型 + 生成高亮脉冲 -->
    <div v-if="data.kind === 'service'" class="m-model-line">
      <span class="m-model-badge" :class="{ active: data.modelActive }">
        <i class="m-model-dot" />
        <span class="m-model-name">{{ data.modelName || '系统默认模型' }}</span>
        <em v-if="data.modelActive" class="m-model-run">生成中</em>
      </span>
      <span class="m-svc-sub">{{ data.subtitle }}</span>
    </div>

    <!-- 机器人特有第二行统计 -->
    <div v-else-if="data.kind === 'bot'" class="m-node-sub">
      {{ data.subtitle }}
    </div>

    <!-- 底部固定高度槽位：会话、客服与机器人在待命/工作时等高切换，永不撑高卡片 -->
    <div
      v-if="data.kind === 'conv' || data.kind === 'service' || data.kind === 'bot'"
      class="m-node-slot"
      :class="{ live: !!data.liveMessage }"
    >
      <span class="m-slot-text">
        {{
          data.liveMessage
            || (data.kind === 'conv' ? data.subtitle : data.kind === 'service' ? '专属客服待命中' : '机器人网关在线')
        }}
      </span>
      <em v-if="data.liveMessages && data.liveMessages.length > 1" class="m-multi-tag">
        +{{ data.liveMessages.length - 1 }}
      </em>
    </div>

    <!-- 右侧资源节点固定第二行统计 -->
    <div v-else class="m-node-sub">
      {{ data.subtitle }}
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { Handle, Position, type NodeProps } from '@vue-flow/core'
import type { MissionNodeData } from '@/utils/mission-topology'

const props = defineProps<NodeProps<MissionNodeData>>()

const nodeTooltip = computed(() => {
  const lines = [props.data.title]
  if (props.data.modelName) lines.push(`模型：${props.data.modelName}`)
  if (props.data.subtitle) lines.push(props.data.subtitle)
  if (props.data.liveMessages?.length) {
    lines.push(...props.data.liveMessages)
  }
  return lines.filter(Boolean).join('\n')
})
</script>

<style scoped>
.m-node {
  position: relative;
  box-sizing: border-box;
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  width: 206px;
  height: 64px;
  padding: 8px 11px;
  border-radius: 11px;
  border: 1px solid rgba(148, 163, 184, 0.24);
  background: rgba(10, 17, 34, 0.9);
  box-shadow: 0 8px 22px rgba(0, 0, 0, 0.42), inset 0 1px 0 rgba(255, 255, 255, 0.06);
  color: #e2e8f0;
  cursor: pointer;
  overflow: hidden;
  transition: border-color 0.2s ease, box-shadow 0.2s ease, opacity 0.2s ease;
}
.m-node.kind-service {
  width: 224px;
  height: 92px;
  padding: 8px 11px;
  border-color: rgba(129, 140, 248, 0.36);
  background: linear-gradient(160deg, rgba(19, 26, 56, 0.95), rgba(10, 16, 34, 0.94));
}
.m-node.kind-bot {
  width: 206px;
  height: 84px;
  padding: 8px 11px;
  border-color: rgba(52, 211, 153, 0.32);
  background: linear-gradient(160deg, rgba(13, 28, 48, 0.95), rgba(9, 15, 30, 0.94));
}
.m-node.kind-memory,
.m-node.kind-kb {
  width: 228px;
  height: 64px;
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
.m-node.kind-service.state-running {
  border-color: rgba(129, 140, 248, 0.9);
  box-shadow: 0 0 26px rgba(129, 140, 248, 0.28);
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
  height: 20px;
}
.m-node-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  flex: none;
  background: #64748b;
}
.m-node-dot.conv { background: #38bdf8; }
.m-node-dot.service { background: #60a5fa; }
.m-node-dot.bot { background: #34d399; }
.m-node-dot.memory { background: #e879f9; }
.m-node-dot.kb { background: #34d399; }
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
.m-kind-tag.service {
  background: rgba(96, 165, 250, 0.18);
  color: #93c5fd;
}

.m-model-line {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  height: 20px;
  min-width: 0;
}
.m-model-badge {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  min-width: 0;
  max-width: 100%;
  padding: 1px 7px;
  border-radius: 999px;
  border: 1px solid rgba(129, 140, 248, 0.28);
  background: rgba(99, 102, 241, 0.14);
  color: #c7d2fe;
  font-size: 10.5px;
  transition: border-color 0.2s ease, background 0.2s ease, box-shadow 0.2s ease;
}
.m-model-badge.active {
  border-color: rgba(129, 140, 248, 0.85);
  background: rgba(99, 102, 241, 0.32);
  color: #ffffff;
  box-shadow: 0 0 12px rgba(129, 140, 248, 0.55);
}
.m-model-dot {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  flex: none;
  background: #818cf8;
}
.m-model-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.m-model-run {
  flex: none;
  font-style: normal;
  font-size: 9.5px;
  font-weight: 700;
  color: #a5b4fc;
}
.m-svc-sub {
  flex: none;
  font-size: 10px;
  color: #64748b;
  font-variant-numeric: tabular-nums;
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
  max-width: 104px;
  padding: 1px 6px;
  border-radius: 999px;
  font-size: 10px;
  font-style: normal;
  font-weight: 600;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.m-pill.active { background: rgba(56, 189, 248, 0.22); color: #7dd3fc; }
.m-pill.green { background: rgba(52, 211, 153, 0.22); color: #6ee7b7; }
.m-pill.muted { background: rgba(148, 163, 184, 0.16); color: #cbd5e1; }

.m-node-sub {
  height: 16px;
  line-height: 16px;
  padding-left: 13px;
  font-size: 11px;
  color: #94a3b8;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-variant-numeric: tabular-nums;
}

/* 原地固定高槽位（永远 22px 高，切换内容不改变外框尺寸） */
.m-node-slot {
  display: flex;
  align-items: center;
  gap: 6px;
  height: 22px;
  padding: 0 7px;
  border-radius: 6px;
  border: 1px solid transparent;
  font-size: 11px;
  color: #64748b;
  overflow: hidden;
}
.m-node-slot.live {
  background: rgba(15, 23, 42, 0.88);
  border-color: rgba(56, 189, 248, 0.34);
  color: #e0f2fe;
}
.m-slot-text {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.m-multi-tag {
  flex: none;
  padding: 0 5px;
  border-radius: 999px;
  background: rgba(56, 189, 248, 0.24);
  color: #7dd3fc;
  font-style: normal;
  font-size: 10px;
  font-weight: 700;
}
</style>
