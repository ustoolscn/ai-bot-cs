<template>
  <g :class="['beam-edge', `is-${mode}`, { 'is-dimmed': dimmed }]">
    <!-- 活跃光晕底层 -->
    <path
      v-if="mode === 'active'"
      :d="path"
      fill="none"
      :stroke="color"
      stroke-width="6"
      stroke-opacity="0.18"
      stroke-linecap="round"
    />

    <!-- 主矢量贝塞尔曲线（静态克制，仅活跃/流经时点亮） -->
    <BaseEdge
      :id="id"
      :path="path"
      :style="edgeStyle"
    />

    <!-- 仅在真实传输步骤激活渐变流光彗星粒子（基于 SVG path 精准轨迹） -->
    <g v-if="mode === 'active'">
      <circle r="5.5" :fill="color" opacity="0.28">
        <animateMotion
          :path="path"
          dur="1.25s"
          repeatCount="indefinite"
          :keyPoints="reverse ? '1;0' : '0;1'"
          keyTimes="0;1"
          calcMode="linear"
        />
      </circle>
      <circle r="3" fill="#ffffff" :stroke="color" stroke-width="1.5">
        <animateMotion
          :path="path"
          dur="1.25s"
          repeatCount="indefinite"
          :keyPoints="reverse ? '1;0' : '0;1'"
          keyTimes="0;1"
          calcMode="linear"
        />
      </circle>
    </g>

    <EdgeLabelRenderer v-if="mode === 'active' && data?.label && !dimmed">
      <div
        class="beam-edge-label"
        :style="{
          transform: `translate(-50%, -50%) translate(${labelX}px, ${labelY}px)`,
          borderColor: color,
          color,
        }"
      >
        {{ data.label }}
      </div>
    </EdgeLabelRenderer>
  </g>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { BaseEdge, EdgeLabelRenderer, getBezierPath, type EdgeProps } from '@vue-flow/core'
import type { MissionEdgeData } from '@/utils/mission-topology'

const props = defineProps<EdgeProps<MissionEdgeData>>()

const bezier = computed(() =>
  getBezierPath({
    sourceX: props.sourceX,
    sourceY: props.sourceY,
    sourcePosition: props.sourcePosition,
    targetX: props.targetX,
    targetY: props.targetY,
    targetPosition: props.targetPosition,
    curvature: 0.36,
  }),
)

const path = computed(() => bezier.value[0])
const labelX = computed(() => bezier.value[1])
const labelY = computed(() => bezier.value[2])

const mode = computed(() => props.data?.mode || 'idle')
const color = computed(() => props.data?.color || '#38bdf8')
const reverse = computed(() => Boolean(props.data?.reverse))
const dimmed = computed(() => Boolean(props.data?.dimmed))

const edgeStyle = computed(() => {
  if (dimmed.value) {
    return {
      stroke: 'rgba(148, 163, 184, 0.1)',
      strokeWidth: 1,
    }
  }
  if (mode.value === 'active') {
    return {
      stroke: color.value,
      strokeWidth: 2.2,
      strokeDasharray: '6 5',
      animation: `beamDash ${reverse.value ? '0.65s' : '0.65s'} linear infinite`,
    }
  }
  if (mode.value === 'passed') {
    return {
      stroke: color.value,
      strokeOpacity: 0.48,
      strokeWidth: 1.6,
    }
  }
  return {
    stroke: 'rgba(148, 163, 184, 0.22)',
    strokeWidth: 1.15,
  }
})
</script>

<style scoped>
.beam-edge-label {
  position: absolute;
  pointer-events: none;
  padding: 1px 8px;
  border-radius: 999px;
  border: 1px solid;
  background: rgba(6, 12, 26, 0.92);
  box-shadow: 0 4px 12px rgba(0, 0, 0, 0.45);
  font-size: 10.5px;
  font-weight: 600;
  white-space: nowrap;
  z-index: 6;
}
</style>

<style>
@keyframes beamDash {
  to {
    stroke-dashoffset: -22;
  }
}
</style>
