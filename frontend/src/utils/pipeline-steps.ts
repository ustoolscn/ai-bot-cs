import type { MessageTimeline, PipelineOutcome, TimingStage } from '@/types'
import type { CommandNodeKey } from '@/components/three/CommandCenter3D.vue'

export type LiveStepStatus = 'done' | 'active' | 'pending' | 'skipped' | 'failed'

export interface LivePipelineStep {
  key: 'intake' | 'decision' | 'context' | 'emotion' | 'memory' | 'knowledge' | 'model' | 'delivery'
  label: string
  subLabel?: string
  status: LiveStepStatus
  ms?: number | null
  detail?: string
  nodeKey: Exclude<CommandNodeKey, 'cost'>
}

interface SlotDef {
  key: LivePipelineStep['key']
  label: string
  nodeKey: LivePipelineStep['nodeKey']
  optional?: boolean
  skipHint: string
  match: (label: string) => boolean
}

const SLOTS: SlotDef[] = [
  {
    key: 'intake',
    label: '接单检查',
    nodeKey: 'intake',
    skipHint: '消息已直接接入',
    match: l => l === '接收' || l.startsWith('等待处理') || l.startsWith('接单') || l.includes('群规则') || l.includes('图片'),
  },
  {
    key: 'context',
    label: '上下文',
    nodeKey: 'pipeline',
    skipHint: '历史上下文未启用或已跳过',
    match: l => l.includes('上下文'),
  },
  {
    key: 'memory',
    label: '记忆召回',
    nodeKey: 'memory',
    optional: true,
    skipHint: '未启用长期记忆或无主体',
    match: l => l.includes('记忆'),
  },
  {
    key: 'decision',
    label: '回复判断',
    nodeKey: 'intake',
    optional: true,
    skipHint: '私聊或仅@触发，无需群聊判重',
    match: l => l.includes('判断'),
  },
  {
    key: 'emotion',
    label: '情绪感知',
    nodeKey: 'memory',
    optional: true,
    skipHint: '已在回复判断中完成或未启用',
    match: l => l.includes('情绪') || l.includes('意图'),
  },
  {
    key: 'knowledge',
    label: '知识检索',
    nodeKey: 'knowledge',
    optional: true,
    skipHint: '无绑定知识库或非业务轮跳过检索',
    match: l => l.includes('改写') || l.includes('检索'),
  },
  {
    key: 'model',
    label: '模型生成',
    nodeKey: 'pipeline',
    skipHint: '已在前置阶段分流结束',
    match: l => l.includes('模型') || l.startsWith('工具') || l.includes('状态图') || l.includes('截图'),
  },
  {
    key: 'delivery',
    label: '分段投递',
    nodeKey: 'delivery',
    skipHint: '无需向平台发送消息',
    match: l => l.includes('整理') || l.includes('分段') || l.startsWith('等待投递') || l.includes('投递') || l.includes('结束'),
  },
]

export function stageToCommandNode(label?: string): CommandNodeKey | null {
  if (!label) return null
  if (label.includes('情绪') || label.includes('意图') || label.includes('记忆')) return 'memory'
  if (label.includes('改写') || label.includes('检索') || label.includes('知识')) return 'knowledge'
  if (label.includes('整理') || label.includes('分段') || label.includes('投递') || label.includes('结束')) return 'delivery'
  if (label === '接收' || label.startsWith('等待处理') || label.startsWith('接单') || label.includes('群规则') || label.includes('图片') || label.includes('判断')) return 'intake'
  return 'pipeline'
}

function slotIndexOfStage(label: string): number {
  const idx = SLOTS.findIndex(slot => slot.match(label))
  return idx >= 0 ? idx : 6 // 未知工具或扩展环节归入模型生成段
}

function summarizeSlotSubLabel(slot: SlotDef, stages: TimingStage[], status: LiveStepStatus): string | undefined {
  if (status === 'skipped') {
    if (slot.key === 'decision') return '直接接待'
    if (slot.key === 'emotion') return '未触发'
    if (slot.key === 'memory') return '未启用'
    if (slot.key === 'knowledge') return '已跳过'
    return '已结束'
  }
  if (!stages.length) return status === 'active' ? '进行中' : undefined

  const running = [...stages].reverse().find(s => s.status === 'processing' || s.status === 'pending')
  if (running) {
    if (running.label.startsWith('工具')) return running.label
    if (running.label.includes('第')) return running.label.replace(/^模型生成\s*·\s*/, '')
    if (running.label !== slot.label) return running.label
    return '进行中'
  }

  if (slot.key === 'model') {
    const toolCount = stages.filter(s => s.label.startsWith('工具')).length
    const rounds = stages.filter(s => s.label.includes('模型')).length
    if (toolCount > 0) return `${rounds} 轮 · ${toolCount} 工具`
    if (rounds > 1) return `${rounds} 轮调用`
  }
  if (slot.key === 'knowledge' && stages.some(s => s.label.includes('改写'))) {
    return stages.some(s => s.label.includes('检索')) ? '含问题改写' : '仅改写'
  }
  if (slot.key === 'delivery') {
    if (stages.some(s => s.label.includes('处理结束'))) {
      const endStage = stages.find(s => s.label.includes('处理结束'))
      return endStage?.detail || '已完成'
    }
    const segs = stages.filter(s => s.label.startsWith('投递')).length
    if (segs > 1) return `${segs} 段投递`
  }
  return undefined
}

function buildDetailTooltip(slot: SlotDef, stages: TimingStage[], status: LiveStepStatus): string {
  if (status === 'pending') return `${slot.label} · 等待执行`
  if (!stages.length && status === 'skipped') return slot.skipHint
  if (!stages.length && status === 'active') return `${slot.label} · 正在处理`
  return stages
    .map(s => {
      const parts = [s.label]
      if (s.ms != null) parts.push(`${Math.round(s.ms)}ms`)
      if (s.detail) parts.push(s.detail)
      return parts.join(' · ')
    })
    .join('\n')
}

export function buildLivePipelineSteps(opts: {
  timeline?: MessageTimeline
  activeStage?: string
  outcome?: PipelineOutcome
  isLive: boolean
}): LivePipelineStep[] {
  const stages = opts.timeline?.stages || []
  const buckets = new Map<LivePipelineStep['key'], TimingStage[]>()
  for (const slot of SLOTS) buckets.set(slot.key, [])
  for (const s of stages) {
    const slot = SLOTS[slotIndexOfStage(s.label)]
    buckets.get(slot.key)!.push(s)
  }

  let activeIdx = -1
  if (opts.isLive) {
    for (let i = SLOTS.length - 1; i >= 0; i--) {
      const list = buckets.get(SLOTS[i].key)!
      if (list.some(s => s.status === 'processing' || s.status === 'pending')) {
        activeIdx = i
        break
      }
    }
    if (activeIdx < 0 && opts.activeStage) {
      activeIdx = slotIndexOfStage(opts.activeStage)
    }
    if (activeIdx < 0) {
      let maxSeen = 0
      for (let i = 0; i < SLOTS.length; i++) {
        if (buckets.get(SLOTS[i].key)!.length > 0) maxSeen = i
      }
      activeIdx = maxSeen
    }
  }

  // 找出已经发生过的最高步骤索引，用来区分“尚未执行”和“已被跳过的可选步骤”
  let highestReached = activeIdx
  for (let i = 0; i < SLOTS.length; i++) {
    if (buckets.get(SLOTS[i].key)!.length > 0 && i > highestReached) {
      highestReached = i
    }
  }

  return SLOTS.map((slot, idx) => {
    const list = buckets.get(slot.key)!
    const hasData = list.length > 0
    let status: LiveStepStatus = 'pending'

    if (list.some(s => s.status === 'failed')) {
      status = 'failed'
    } else if (opts.isLive && idx === activeIdx) {
      status = 'active'
    } else if (hasData) {
      const stillRunning = list.some(s => s.status === 'processing' || s.status === 'pending')
      if (stillRunning && opts.isLive) {
        status = 'active'
      } else if (list.every(s => s.status === 'skipped')) {
        status = 'skipped'
      } else {
        status = 'done'
      }
    } else if (opts.isLive) {
      if (idx < activeIdx) status = slot.optional ? 'skipped' : 'done'
      else status = 'pending'
    } else {
      // 非进行中的回放消息：若未到达或为跳过/失败结果，未经过的步骤标记 skipped
      if (opts.outcome === 'failed' && idx >= highestReached) status = 'skipped'
      else if (idx < highestReached || !opts.isLive) status = 'skipped'
    }

    const measuredMs = list.reduce<number>((sum, s) => sum + (s.ms ?? 0), 0)
    const ms = hasData && list.some(s => s.ms != null) ? measuredMs : null

    return {
      key: slot.key,
      label: slot.label,
      subLabel: summarizeSlotSubLabel(slot, list, status),
      status,
      ms,
      detail: buildDetailTooltip(slot, list, status),
      nodeKey: slot.nodeKey,
    }
  })
}
