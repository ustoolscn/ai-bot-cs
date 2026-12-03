import { Position, type Edge, type Node } from '@vue-flow/core'
import type { HitKnowledgeBase, PipelineOutcome, SystemTopology, TopologyService } from '@/types'
import type { LivePipelineStep } from './pipeline-steps'

export type MissionNodeKind = 'conv' | 'bot' | 'memory' | 'kb'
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
  botId?: string
  title: string
  serviceName?: string
  subtitle: string
  meta?: string
  modelName?: string
  modelActive?: boolean
  state: MissionNodeState
  activeCount?: number
  badgeText?: string
  liveMessage?: string
  liveMessages?: string[]
  hitLabel?: string
  enabled?: boolean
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
  activeCount?: number
  dimmed: boolean
}

export interface MissionGraphResult {
  nodes: Array<Node<MissionNodeData>>
  edges: Array<Edge<MissionEdgeData>>
}

const STATE_RANK: Record<MissionNodeState, number> = {
  idle: 0,
  done: 1,
  error: 2,
  running: 3,
}

function mergeNodeState(cur: MissionNodeState, next: MissionNodeState): MissionNodeState {
  return STATE_RANK[next] > STATE_RANK[cur] ? next : cur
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
  const rawServices = topology?.services ?? []
  const conversations = topology?.conversations ?? []
  const kbs = topology?.knowledgeBases ?? []
  const models = topology?.models ?? []
  const memory = topology?.memory ?? { subjectCount: 0, memoryCount: 0, groupMemoryCount: 0 }

  const modelMap = new Map(models.map(m => [m.id, m]))
  const defaultModel = models.find(m => m.isDefault) || models[0]
  const botRank = new Map(bots.map((b, i) => [b.id, i]))

  // 1:1 映射每个机器人的唯一专属 AI 客服配置，合并展示在机器人节点上
  const serviceByBot = new Map<string, TopologyService>()
  for (const s of rawServices) {
    if (!serviceByBot.has(s.botId)) serviceByBot.set(s.botId, s)
  }

  const botKBSetMap = new Map<string, Set<string>>()
  const addBotKB = (botId: string, kbId: string) => {
    if (!botId || !kbId) return
    const set = botKBSetMap.get(botId) || new Set<string>()
    set.add(kbId)
    botKBSetMap.set(botId, set)
  }

  for (const s of serviceByBot.values()) {
    for (const kbId of s.knowledgeBaseIds || []) addBotKB(s.botId, kbId)
  }
  for (const c of conversations) {
    for (const kbId of c.knowledgeBaseIds || []) addBotKB(c.botId, kbId)
  }

  // 第 1 列：会话按所属机器人顺序聚类排列，减少 1→2 列连线交叉
  const sortedConvs = [...conversations].sort((a, b) => {
    const ra = botRank.get(a.botId) ?? 999
    const rb = botRank.get(b.botId) ?? 999
    if (ra !== rb) return ra - rb
    return (b.messages24h || 0) - (a.messages24h || 0)
  })

  // 3 列均衡布局：群聊/私聊 -> 机器人（含专属 AI 客服与模型） -> 记忆中枢/知识库
  const rightCount = 1 + kbs.length
  const convSpan = 86
  const botSpan = 122
  const rightSpan = 86
  const totalH = Math.max(
    sortedConvs.length * convSpan,
    bots.length * botSpan,
    rightCount * rightSpan,
    360,
  )

  const colConvX = 20
  const colBotX = 350
  const colRightX = 710

  const nodeMap = new Map<string, Node<MissionNodeData>>()

  // 第 1 列：群聊 / 私聊（消息来源）
  const convYs = distributeCenterY(sortedConvs.length, totalH, convSpan)
  sortedConvs.forEach((c, idx) => {
    const id = `conv:${c.id}`
    nodeMap.set(id, {
      id,
      type: 'mission',
      position: { x: colConvX, y: convYs[idx] - 32 },
      sourcePosition: Position.Right,
      targetPosition: Position.Right,
      data: {
        kind: 'conv',
        rawId: c.id,
        botId: c.botId,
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

  // 第 2 列：机器人与专属 AI 客服（合一展示模型、会话与实时状态）
  const botYs = distributeCenterY(bots.length, totalH, botSpan)
  bots.forEach((b, idx) => {
    const id = `bot:${b.id}`
    const svc = serviceByBot.get(b.id)
    const modelName = svc?.modelName
      || (svc?.chatProfileId && (modelMap.get(svc.chatProfileId)?.name || modelMap.get(svc.chatProfileId)?.model))
      || b.defaultModelName
      || defaultModel?.name
      || defaultModel?.model
      || '默认模型'
    const serviceName = svc?.name && svc.name !== b.name ? svc.name : undefined
    nodeMap.set(id, {
      id,
      type: 'mission',
      position: { x: colBotX, y: botYs[idx] - 46 },
      sourcePosition: Position.Right,
      targetPosition: Position.Left,
      data: {
        kind: 'bot',
        rawId: b.id,
        botId: b.id,
        title: b.name,
        serviceName,
        subtitle: b.enabled
          ? `${b.conversationCount} 会话 · 24h ${b.messages24h}`
          : '已停用',
        modelName,
        modelActive: false,
        state: 'idle',
        enabled: b.enabled,
        dimmed: false,
        focused: false,
      },
    })
  })

  // 第 3 列：记忆中枢 + 知识库
  const rightYs = distributeCenterY(rightCount, totalH, rightSpan)
  nodeMap.set('memory:center', {
    id: 'memory:center',
    type: 'mission',
    position: { x: colRightX, y: rightYs[0] - 32 },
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
      position: { x: colRightX, y: rightYs[1 + idx] - 32 },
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

  // 3 列静态神经骨架连线：conv -> bot -> (memory | kb)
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
    ensureEdge(`conv:${c.id}`, `bot:${c.botId}`, '#38bdf8', 'right', 'left')
  }
  for (const b of bots) {
    ensureEdge(`bot:${b.id}`, 'memory:center', '#e879f9', 'right', 'left')
    for (const kbId of botKBSetMap.get(b.id) || []) {
      ensureEdge(`bot:${b.id}`, `kb:${kbId}`, '#34d399', 'right', 'left')
    }
  }

  // 并发安全合并边状态与计数
  const edgeFlows = new Map<string, Set<string>>()
  const markEdge = (source: string, target: string, flowId: string, patch: Partial<MissionEdgeData>) => {
    const edge = ensureEdge(source, target, patch.color || '#38bdf8', 'right', 'left')
    if (!edge) return
    const curRank = edge.data?.mode === 'active' ? 3 : edge.data?.mode === 'passed' ? 2 : 1
    const nextRank = patch.mode === 'active' ? 3 : patch.mode === 'passed' ? 2 : 1
    if (patch.mode === 'active') {
      const set = edgeFlows.get(edge.id) || new Set<string>()
      set.add(flowId)
      edgeFlows.set(edge.id, set)
    }
    const activeCount = edgeFlows.get(edge.id)?.size ?? 0
    if (nextRank > curRank) {
      edge.data = { ...edge.data!, ...patch, activeCount }
    } else if (nextRank === curRank && patch.mode === 'active') {
      const baseLabel = edge.data?.label || patch.label || '并发处理'
      edge.data = {
        ...edge.data!,
        activeCount,
        label: activeCount > 1 ? `${activeCount} 并发` : baseLabel,
      }
    }
  }

  // 并发安全合并节点状态、活跃任务数与命中片段
  const nodeFlowSets = new Map<string, Set<string>>()
  const kbHitTotals = new Map<string, number>()

  const pushNodeActivity = (
    node: Node<MissionNodeData>,
    flowId: string,
    nextState: MissionNodeState,
    opts: { badge?: string; message?: string; hitHits?: number; modelActive?: boolean; modelName?: string } = {},
  ) => {
    const data = node.data!
    const seen = nodeFlowSets.get(node.id) || new Set<string>()
    if (!seen.has(flowId)) {
      seen.add(flowId)
      nodeFlowSets.set(node.id, seen)
    }
    const count = seen.size
    const state = mergeNodeState(data.state, nextState)

    const liveMessages = [...(data.liveMessages || [])]
    if (opts.message && !liveMessages.includes(opts.message)) {
      liveMessages.push(opts.message)
    }

    let hitLabel = data.hitLabel
    if (opts.hitHits && opts.hitHits > 0) {
      const prevHits = kbHitTotals.get(node.id) || 0
      const totalHits = prevHits + opts.hitHits
      kbHitTotals.set(node.id, totalHits)
      hitLabel = `命中 ${totalHits} 段`
    }

    let badgeText = data.badgeText
    if (opts.badge) {
      badgeText = count > 1 && data.kind === 'bot' ? `${count} 并发 · ${opts.badge}` : opts.badge
    } else if (count > 1 && (data.kind === 'memory' || data.kind === 'kb')) {
      badgeText = `${count} 并发`
    }

    node.data = {
      ...data,
      state,
      activeCount: count,
      badgeText,
      liveMessage: data.liveMessage || opts.message,
      liveMessages,
      hitLabel,
      modelActive: data.modelActive || Boolean(opts.modelActive),
      modelName: opts.modelName || data.modelName,
      flowId: data.flowId || flowId,
    }
  }

  // 解析 flow 对应的 3 列节点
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

    const kbNodeIds = resolveKBIds()
    const step = flow.stepKey
    const preview = `${flow.sender || '用户'}：${flow.question}`
    const resolvedModelLabel = flow.modelName
      || (flow.modelProfileId ? (modelMap.get(flow.modelProfileId)?.name || modelMap.get(flow.modelProfileId)?.model) : undefined)

    pushNodeActivity(botNode, flow.id, 'running', {
      badge: step === 'model' ? '推理生成' : (flow.stepLabel || flow.stage),
      message: preview,
      modelActive: step === 'model',
      modelName: resolvedModelLabel || botNode.data?.modelName,
    })

    if (convNode) {
      const convState: MissionNodeState =
        step === 'intake' || step === 'decision' || step === 'delivery' ? 'running' : 'done'
      pushNodeActivity(convNode, flow.id, convState, { message: preview })
    }

    if (step === 'intake' || step === 'decision') {
      if (convNode) {
        markEdge(convNode.id, botNode.id, flow.id, { mode: 'active', color: '#38bdf8', label: flow.stepLabel || '接单检查' })
      }
    } else if (step === 'context') {
      if (convNode) {
        markEdge(convNode.id, botNode.id, flow.id, { mode: 'active', color: '#60a5fa', label: '上下文构建' })
      }
    } else if (step === 'emotion' || step === 'memory') {
      if (convNode) markEdge(convNode.id, botNode.id, flow.id, { mode: 'passed', color: '#38bdf8' })
      markEdge(botNode.id, 'memory:center', flow.id, { mode: 'active', color: '#e879f9', label: flow.stepLabel || '记忆召回' })
      const memNode = nodeMap.get('memory:center')
      if (memNode) pushNodeActivity(memNode, flow.id, 'running', { badge: flow.stepLabel })
    } else if (step === 'knowledge') {
      if (convNode) markEdge(convNode.id, botNode.id, flow.id, { mode: 'passed', color: '#38bdf8' })
      markEdge(botNode.id, 'memory:center', flow.id, { mode: 'passed', color: '#e879f9' })
      for (const kbId of kbNodeIds) {
        const hit = flow.hitKnowledgeBases?.find(h => `kb:${h.id}` === kbId)
        const hitLabel = hit ? `命中 ${hit.hits} 段` : '检索中'
        markEdge(botNode.id, kbId, flow.id, { mode: 'active', color: '#34d399', label: hitLabel })
        const kbNode = nodeMap.get(kbId)
        if (kbNode) pushNodeActivity(kbNode, flow.id, 'running', { hitHits: hit?.hits })
      }
    } else if (step === 'model') {
      if (convNode) markEdge(convNode.id, botNode.id, flow.id, { mode: 'passed', color: '#38bdf8' })
      markEdge(botNode.id, 'memory:center', flow.id, { mode: 'passed', color: '#e879f9' })
      for (const kbId of kbNodeIds) {
        const hit = flow.hitKnowledgeBases?.find(h => `kb:${h.id}` === kbId)
        markEdge(botNode.id, kbId, flow.id, { mode: 'passed', color: '#34d399' })
        const kbNode = nodeMap.get(kbId)
        if (kbNode) pushNodeActivity(kbNode, flow.id, 'done', { hitHits: hit?.hits })
      }
    } else if (step === 'delivery') {
      markEdge(botNode.id, 'memory:center', flow.id, { mode: 'passed', color: '#e879f9' })
      for (const kbId of kbNodeIds) {
        const hit = flow.hitKnowledgeBases?.find(h => `kb:${h.id}` === kbId)
        markEdge(botNode.id, kbId, flow.id, { mode: 'passed', color: '#34d399' })
        const kbNode = nodeMap.get(kbId)
        if (kbNode) pushNodeActivity(kbNode, flow.id, 'done', { hitHits: hit?.hits })
      }
      if (convNode) {
        markEdge(convNode.id, botNode.id, flow.id, { mode: 'active', color: '#22d3ee', reverse: true, label: '回传投递' })
      }
    }
  }

  // 多跳聚焦高亮（向左追溯至来源群聊，向右追溯至记忆/知识库）
  const edges = Array.from(edgeMap.values())
  if (focusNodeId && nodeMap.has(focusNodeId)) {
    const relatedNodes = new Set<string>([focusNodeId])
    const collectLeft = (cur: string) => {
      for (const e of edges) {
        if (e.target === cur && !relatedNodes.has(e.source)) {
          relatedNodes.add(e.source)
          collectLeft(e.source)
        }
      }
    }
    const collectRight = (cur: string) => {
      for (const e of edges) {
        if (e.source === cur && !relatedNodes.has(e.target)) {
          relatedNodes.add(e.target)
          collectRight(e.target)
        }
      }
    }
    collectLeft(focusNodeId)
    collectRight(focusNodeId)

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
