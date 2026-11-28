import { Position, type Edge, type Node } from '@vue-flow/core'
import type { HitKnowledgeBase, PipelineOutcome, SystemTopology } from '@/types'
import type { LivePipelineStep } from './pipeline-steps'

export type MissionNodeKind = 'conv' | 'bot' | 'memory' | 'kb' | 'model'
export type MissionNodeState = 'idle' | 'running' | 'done' | 'error'

export interface MissionFlow {
  id: string
  botId?: string
  botName?: string
  conversationId?: string
  conversationName?: string
  sender: string
  question: string
  stage: string
  stepKey: LivePipelineStep['key']
  stepLabel?: string
  stepSub?: string
  knowledgeBaseIds?: string[]
  hitKnowledgeBases?: HitKnowledgeBase[]
  modelProfileId?: string
  modelName?: string
  elapsedMs?: number | null
  isReplay?: boolean
  outcome?: PipelineOutcome
}

export interface MissionNodeData {
  kind: MissionNodeKind
  rawId: string
  title: string
  subtitle: string
  meta?: string
  state: MissionNodeState
  badgeText?: string
  liveMessage?: string
  hitLabel?: string
  enabled?: boolean
  isDefault?: boolean
  convType?: string
  flowId?: string
  dimmed: boolean
  focused: boolean
}

export interface MissionEdgeData {
  mode: 'idle' | 'passed' | 'active' | 'error'
  color: string
  reverse?: boolean
  label?: string
  dimmed: boolean
}

export interface MissionGraphResult {
  nodes: Array<Node<MissionNodeData>>
  edges: Array<Edge<MissionEdgeData>>
}

function distributeCenterY(count: number, totalH: number, itemSpan: number): number[] {
  if (count <= 0) return []
  const used = count * itemSpan
  const start = (totalH - used) / 2
  return Array.from({ length: count }, (_, i) => Math.round(start + i * itemSpan + itemSpan / 2))
}

export function buildMissionGraph(
  topology: SystemTopology | undefined,
  flows: MissionFlow[],
  focusNodeId?: string | null,
): MissionGraphResult {
  const bots = topology?.bots ?? []
  const conversations = topology?.conversations ?? []
  const kbs = topology?.knowledgeBases ?? []
  const models = topology?.models ?? []
  const memory = topology?.memory ?? { subjectCount: 0, memoryCount: 0, groupMemoryCount: 0 }

  // 按归属机器人聚类排列会话，减少交叉
  const botRank = new Map(bots.map((b, i) => [b.id, i]))
  const sortedConvs = [...conversations].sort((a, b) => {
    const ra = botRank.get(a.botId) ?? 999
    const rb = botRank.get(b.botId) ?? 999
    if (ra !== rb) return ra - rb
    return (b.messages24h || 0) - (a.messages24h || 0)
  })

  const rightCount = 1 + kbs.length + models.length
  const convSpan = 78
  const botSpan = 120
  const rightSpan = 82
  const totalH = Math.max(sortedConvs.length * convSpan, bots.length * botSpan, rightCount * rightSpan, 360)

  const colConvX = 24
  const colBotX = 360
  const colRightX = 700

  const nodeMap = new Map<string, Node<MissionNodeData>>()

  const convYs = distributeCenterY(sortedConvs.length, totalH, convSpan)
  sortedConvs.forEach((c, idx) => {
    const id = `conv:${c.id}`
    nodeMap.set(id, {
      id,
      type: 'mission',
      position: { x: colConvX, y: convYs[idx] - 28 },
      sourcePosition: Position.Right,
      targetPosition: Position.Right,
      data: {
        kind: 'conv',
        rawId: c.id,
        title: c.name,
        subtitle: c.type === 'private' ? '私聊会话' : 'QQ 群聊',
        meta: `24h · ${c.messages24h}`,
        state: 'idle',
        enabled: c.enabled,
        convType: c.type,
        dimmed: false,
        focused: false,
      },
    })
  })

  const botYs = distributeCenterY(bots.length, totalH, botSpan)
  bots.forEach((b, idx) => {
    const id = `bot:${b.id}`
    nodeMap.set(id, {
      id,
      type: 'mission',
      position: { x: colBotX, y: botYs[idx] - 40 },
      sourcePosition: Position.Right,
      targetPosition: Position.Left,
      data: {
        kind: 'bot',
        rawId: b.id,
        title: b.name,
        subtitle: b.enabled ? `${b.conversationCount} 会话 · 24h ${b.messages24h}` : '已停用',
        state: 'idle',
        enabled: b.enabled,
        dimmed: false,
        focused: false,
      },
    })
  })

  const rightYs = distributeCenterY(rightCount, totalH, rightSpan)
  nodeMap.set('memory:center', {
    id: 'memory:center',
    type: 'mission',
    position: { x: colRightX, y: rightYs[0] - 28 },
    targetPosition: Position.Left,
    data: {
      kind: 'memory',
      rawId: 'center',
      title: '记忆与情绪中枢',
      subtitle: `${memory.subjectCount} 人物 · ${memory.memoryCount} 记忆 · ${memory.groupMemoryCount} 群情景`,
      state: 'idle',
      dimmed: false,
      focused: false,
    },
  })

  kbs.forEach((k, idx) => {
    const id = `kb:${k.id}`
    nodeMap.set(id, {
      id,
      type: 'mission',
      position: { x: colRightX, y: rightYs[1 + idx] - 28 },
      targetPosition: Position.Left,
      data: {
        kind: 'kb',
        rawId: k.id,
        title: k.name,
        subtitle: `${k.documentCount} 文档 · ${k.entryCount} 问答 · ${k.chunkCount} 切片`,
        state: k.status === 'failed' ? 'error' : 'idle',
        dimmed: false,
        focused: false,
      },
    })
  })

  models.forEach((m, idx) => {
    const id = `model:${m.id}`
    nodeMap.set(id, {
      id,
      type: 'mission',
      position: { x: colRightX, y: rightYs[1 + kbs.length + idx] - 28 },
      targetPosition: Position.Left,
      data: {
        kind: 'model',
        rawId: m.id,
        title: m.name,
        subtitle: m.model,
        isDefault: m.isDefault,
        state: 'idle',
        dimmed: false,
        focused: false,
      },
    })
  })

  // 静态神经连接骨架
  const edgeMap = new Map<string, Edge<MissionEdgeData>>()
  const ensureEdge = (source: string, target: string, baseColor: string, sourceHandle?: string, targetHandle?: string) => {
    if (!nodeMap.has(source) || !nodeMap.has(target)) return null
    const id = `${source}->${target}`
    if (!edgeMap.has(id)) {
      edgeMap.set(id, {
        id,
        source,
        target,
        sourceHandle,
        targetHandle,
        type: 'beam',
        data: { mode: 'idle', color: baseColor, dimmed: false },
      })
    }
    return edgeMap.get(id)!
  }

  for (const c of sortedConvs) {
    const convId = `conv:${c.id}`
    const botId = `bot:${c.botId}`
    ensureEdge(convId, botId, '#38bdf8', 'right', 'left')
    for (const kbId of c.knowledgeBaseIds || []) {
      ensureEdge(botId, `kb:${kbId}`, '#34d399', 'right', 'left')
    }
    if (c.chatProfileId) {
      ensureEdge(botId, `model:${c.chatProfileId}`, '#818cf8', 'right', 'left')
    }
  }
  for (const b of bots) {
    ensureEdge(`bot:${b.id}`, 'memory:center', '#e879f9', 'right', 'left')
  }

  // 叠加实时/回放流程状态，触发渐变激光束
  const markEdge = (source: string, target: string, patch: Partial<MissionEdgeData>) => {
    const edge = ensureEdge(source, target, patch.color || '#38bdf8', 'right', 'left')
    if (!edge) return
    const curRank = edge.data?.mode === 'active' ? 3 : edge.data?.mode === 'passed' ? 2 : 1
    const nextRank = patch.mode === 'active' ? 3 : patch.mode === 'passed' ? 2 : 1
    if (nextRank >= curRank) {
      edge.data = { ...edge.data!, ...patch }
    }
  }

  for (const flow of flows) {
    const botNode = flow.botId && nodeMap.has(`bot:${flow.botId}`)
      ? nodeMap.get(`bot:${flow.botId}`)
      : Array.from(nodeMap.values()).find(n => n.data?.kind === 'bot' && n.data.title === flow.botName)
    if (!botNode) continue

    const convNode = flow.conversationId && nodeMap.has(`conv:${flow.conversationId}`)
      ? nodeMap.get(`conv:${flow.conversationId}`)
      : Array.from(nodeMap.values()).find(n => n.data?.kind === 'conv' && n.data.title === flow.conversationName)

    const resolveKBIds = (): string[] => {
      const hitIds = (flow.hitKnowledgeBases || []).map(h => `kb:${h.id}`).filter(id => nodeMap.has(id))
      if (hitIds.length) return hitIds
      const boundIds = (flow.knowledgeBaseIds || []).map(id => `kb:${id}`).filter(id => nodeMap.has(id))
      if (boundIds.length) return boundIds
      if (convNode) {
        const cItem = sortedConvs.find(c => c.id === convNode.data?.rawId)
        return (cItem?.knowledgeBaseIds || []).map(id => `kb:${id}`).filter(id => nodeMap.has(id))
      }
      return []
    }

    const resolveModelId = (): string | undefined => {
      if (flow.modelProfileId && nodeMap.has(`model:${flow.modelProfileId}`)) return `model:${flow.modelProfileId}`
      const byName = Array.from(nodeMap.values()).find(
        n => n.data?.kind === 'model' && (n.data.title === flow.modelName || n.data.subtitle === flow.modelName),
      )
      return byName?.id || (models[0] ? `model:${models[0].id}` : undefined)
    }

    const kbNodeIds = resolveKBIds()
    const modelNodeId = resolveModelId()
    const step = flow.stepKey

    // 更新机器人节点状态
    botNode.data = {
      ...botNode.data!,
      state: 'running',
      badgeText: flow.stepLabel || flow.stage,
      liveMessage: `${flow.sender || '用户'}：${flow.question}`,
      flowId: flow.id,
    }

    if (convNode) {
      convNode.data = {
        ...convNode.data!,
        state: step === 'intake' || step === 'decision' || step === 'delivery' ? 'running' : 'done',
        liveMessage: `${flow.sender || '用户'}：${flow.question}`,
        flowId: flow.id,
      }
    }

    if (step === 'intake' || step === 'decision') {
      if (convNode) {
        markEdge(convNode.id, botNode.id, { mode: 'active', color: '#38bdf8', label: flow.stepLabel || '接单检查' })
      }
    } else if (step === 'context') {
      if (convNode) markEdge(convNode.id, botNode.id, { mode: 'passed', color: '#38bdf8' })
    } else if (step === 'emotion' || step === 'memory') {
      if (convNode) markEdge(convNode.id, botNode.id, { mode: 'passed', color: '#38bdf8' })
      markEdge(botNode.id, 'memory:center', { mode: 'active', color: '#e879f9', label: flow.stepLabel || '记忆召回' })
      const memNode = nodeMap.get('memory:center')
      if (memNode) memNode.data = { ...memNode.data!, state: 'running', badgeText: flow.stepLabel }
    } else if (step === 'knowledge') {
      if (convNode) markEdge(convNode.id, botNode.id, { mode: 'passed', color: '#38bdf8' })
      markEdge(botNode.id, 'memory:center', { mode: 'passed', color: '#e879f9' })
      for (const kbId of kbNodeIds) {
        const hit = flow.hitKnowledgeBases?.find(h => `kb:${h.id}` === kbId)
        const hitLabel = hit ? `命中 ${hit.hits} 段` : '检索中'
        markEdge(botNode.id, kbId, { mode: 'active', color: '#34d399', label: hitLabel })
        const kbNode = nodeMap.get(kbId)
        if (kbNode) kbNode.data = { ...kbNode.data!, state: 'running', hitLabel }
      }
    } else if (step === 'model') {
      if (convNode) markEdge(convNode.id, botNode.id, { mode: 'passed', color: '#38bdf8' })
      markEdge(botNode.id, 'memory:center', { mode: 'passed', color: '#e879f9' })
      for (const kbId of kbNodeIds) {
        const hit = flow.hitKnowledgeBases?.find(h => `kb:${h.id}` === kbId)
        markEdge(botNode.id, kbId, { mode: 'passed', color: '#34d399' })
        const kbNode = nodeMap.get(kbId)
        if (kbNode && hit) kbNode.data = { ...kbNode.data!, state: 'done', hitLabel: `命中 ${hit.hits} 段` }
      }
      if (modelNodeId) {
        markEdge(botNode.id, modelNodeId, { mode: 'active', color: '#818cf8', label: flow.stepSub || '推理生成' })
        const mNode = nodeMap.get(modelNodeId)
        if (mNode) mNode.data = { ...mNode.data!, state: 'running', badgeText: flow.stepSub || '生成中' }
      }
    } else if (step === 'delivery') {
      if (modelNodeId) {
        markEdge(botNode.id, modelNodeId, { mode: 'passed', color: '#818cf8' })
        const mNode = nodeMap.get(modelNodeId)
        if (mNode) mNode.data = { ...mNode.data!, state: 'done' }
      }
      for (const kbId of kbNodeIds) {
        const hit = flow.hitKnowledgeBases?.find(h => `kb:${h.id}` === kbId)
        markEdge(botNode.id, kbId, { mode: 'passed', color: '#34d399' })
        const kbNode = nodeMap.get(kbId)
        if (kbNode && hit) kbNode.data = { ...kbNode.data!, state: 'done', hitLabel: `命中 ${hit.hits} 段` }
      }
      if (convNode) {
        markEdge(convNode.id, botNode.id, { mode: 'active', color: '#22d3ee', reverse: true, label: '回传回复' })
      }
    }
  }

  // 处理焦点聚焦高亮
  const edges = Array.from(edgeMap.values())
  if (focusNodeId && nodeMap.has(focusNodeId)) {
    const relatedNodes = new Set<string>([focusNodeId])
    for (const e of edges) {
      if (e.source === focusNodeId) relatedNodes.add(e.target)
      if (e.target === focusNodeId) relatedNodes.add(e.source)
    }
    for (const node of nodeMap.values()) {
      node.data = {
        ...node.data!,
        focused: node.id === focusNodeId,
        dimmed: !relatedNodes.has(node.id),
      }
    }
    for (const e of edges) {
      e.data = {
        ...e.data!,
        dimmed: !(relatedNodes.has(e.source) && relatedNodes.has(e.target)),
      }
    }
  }

  return {
    nodes: Array.from(nodeMap.values()),
    edges,
  }
}
