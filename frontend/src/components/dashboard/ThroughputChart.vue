<template>
  <div ref="chartRef" class="trend-chart" />
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import * as echarts from 'echarts/core'
import { BarChart, LineChart } from 'echarts/charts'
import { GridComponent, LegendComponent, TooltipComponent } from 'echarts/components'
import { CanvasRenderer } from 'echarts/renderers'
import type { HourlyTrendPoint } from '@/types'

echarts.use([BarChart, LineChart, GridComponent, LegendComponent, TooltipComponent, CanvasRenderer])

const props = defineProps<{
  points: HourlyTrendPoint[]
}>()

const chartRef = ref<HTMLElement>()
let chart: echarts.ECharts | null = null
let resizeObserver: ResizeObserver | null = null

function updateOption() {
  if (!chart) return
  const list = props.points || []
  const hours = list.map(p => p.hour)
  const messages = list.map(p => p.messages)
  const latencies = list.map(p => +(p.avgLatencyMs / 1000).toFixed(2))

  chart.setOption({
    backgroundColor: 'transparent',
    tooltip: {
      trigger: 'axis',
      backgroundColor: 'rgba(8, 14, 28, 0.94)',
      borderColor: 'rgba(56, 189, 248, 0.35)',
      textStyle: { color: '#e2e8f0', fontSize: 11 },
      axisPointer: { type: 'shadow' },
    },
    legend: {
      top: 0,
      right: 4,
      itemWidth: 10,
      itemHeight: 6,
      textStyle: { color: '#94a3b8', fontSize: 10.5 },
      data: ['消息量', '均时(s)'],
    },
    grid: { top: 26, right: 30, bottom: 20, left: 32 },
    xAxis: {
      type: 'category',
      data: hours,
      axisLine: { lineStyle: { color: 'rgba(148, 163, 184, 0.2)' } },
      axisTick: { show: false },
      axisLabel: { color: '#64748b', fontSize: 10, interval: 2 },
    },
    yAxis: [
      {
        type: 'value',
        splitNumber: 3,
        axisLabel: { color: '#64748b', fontSize: 10 },
        splitLine: { lineStyle: { color: 'rgba(148, 163, 184, 0.1)' } },
      },
      {
        type: 'value',
        splitNumber: 3,
        axisLabel: { color: '#818cf8', fontSize: 10, formatter: '{value}s' },
        splitLine: { show: false },
      },
    ],
    series: [
      {
        name: '消息量',
        type: 'bar',
        barMaxWidth: 10,
        itemStyle: {
          borderRadius: [3, 3, 0, 0],
          color: new echarts.graphic.LinearGradient(0, 0, 0, 1, [
            { offset: 0, color: 'rgba(56, 189, 248, 0.78)' },
            { offset: 1, color: 'rgba(56, 189, 248, 0.12)' },
          ]),
        },
        data: messages,
      },
      {
        name: '均时(s)',
        type: 'line',
        yAxisIndex: 1,
        smooth: true,
        symbol: 'circle',
        symbolSize: 4,
        lineStyle: { width: 2, color: '#818cf8' },
        itemStyle: { color: '#a5b4fc' },
        data: latencies,
      },
    ],
  })
}

onMounted(() => {
  const host = chartRef.value
  if (!host) return
  chart = echarts.init(host)
  updateOption()
  resizeObserver = new ResizeObserver(() => {
    chart?.resize()
  })
  resizeObserver.observe(host)
})

watch(() => props.points, updateOption, { deep: true })

onBeforeUnmount(() => {
  resizeObserver?.disconnect()
  chart?.dispose()
  chart = null
})
</script>

<style scoped>
.trend-chart {
  width: 100%;
  height: 165px;
}
</style>
