import { describe, expect, it } from 'vitest'
import { buildMissionGraph } from './mission-topology'
import type { SystemTopology } from '@/types'

const sampleTopo: SystemTopology = {
  bots: [
    { id: 'b1', name: '客服小Q', enabled: true, status: 'online', defaultModelName: 'Qwen Plus', conversationCount: 2, messages24h: 120, activeCount: 1 },
    { id: 'b2', name: '知识助手', enabled: true, status: 'online', defaultModelName: 'DeepSeek V3', conversationCount: 1, messages24h: 60, activeCount: 0 },
  ],
  services: [
    { id: 's1', botId: 'b1', name: 'VIP 专属顾问', chatProfileId: 'm1', modelName: 'Qwen Plus', knowledgeBaseIds: ['k1'], conversationCount: 2 },
  ],
  conversations: [
    { id: 'c2', botId: 'b1', name: '售后群', type: 'group', enabled: true, triggerMode: 'smart', knowledgeBaseIds: ['k1'], chatProfileId: 'm1', messages24h: 60 },
    { id: 'c1', botId: 'b1', name: '产品交流群', type: 'group', enabled: true, triggerMode: 'smart', knowledgeBaseIds: ['k1'], chatProfileId: 'm1', messages24h: 120 },
    { id: 'c3', botId: 'b2', name: '内部测试群', type: 'group', enabled: true, triggerMode: 'smart', knowledgeBaseIds: ['k2'], chatProfileId: 'm1', messages24h: 10 },
  ],
  knowledgeBases: [
    { id: 'k1', name: '产品手册库', documentCount: 3, entryCount: 10, chunkCount: 80, status: 'ready' },
    { id: 'k2', name: '售后库', documentCount: 2, entryCount: 5, chunkCount: 40, status: 'ready' },
  ],
  models: [
    { id: 'm1', name: 'Qwen Plus', model: 'qwen-plus', provider: 'compatible', isDefault: true },
  ],
  memory: { subjectCount: 24, memoryCount: 95, groupMemoryCount: 12 },
}

describe('mission-topology', () => {
  it('handles undefined topology cleanly', () => {
    const graph = buildMissionGraph(undefined, [])
    expect(graph.nodes.map(n => n.id)).toEqual(['memory:center'])
    expect(graph.edges).toEqual([])
  })

  it('builds 3 unified columns: conv -> bot(with service & model) -> memory & kb', () => {
    const graph = buildMissionGraph(sampleTopo, [])
    const conv1 = graph.nodes.find(n => n.id === 'conv:c1')
    const conv2 = graph.nodes.find(n => n.id === 'conv:c2')
    const bot1 = graph.nodes.find(n => n.id === 'bot:b1')
    const bot2 = graph.nodes.find(n => n.id === 'bot:b2')
    const kb1 = graph.nodes.find(n => n.id === 'kb:k1')

    expect(conv1?.position.x).toBeLessThan(bot1!.position.x)
    expect(conv2?.position.x).toBeLessThan(bot1!.position.x)
    expect(bot1?.position.x).toBeLessThan(kb1!.position.x)

    // 不再有独立的 service 节点列，客服人设与模型直接整合在 bot 节点内
    expect(graph.nodes.some(n => n.id.startsWith('service:'))).toBe(false)
    expect(bot1?.data?.modelName).toBe('Qwen Plus')
    expect(bot1?.data?.serviceName).toBe('VIP 专属顾问')
    expect(bot1?.data?.subtitle).toBe('2 会话 · 24h 120')
    expect(bot2?.data?.modelName).toBe('DeepSeek V3')

    expect(graph.edges.some(e => e.id === 'conv:c1->bot:b1')).toBe(true)
    expect(graph.edges.some(e => e.id === 'conv:c2->bot:b1')).toBe(true)
    expect(graph.edges.some(e => e.id === 'bot:b1->kb:k1')).toBe(true)
    expect(graph.edges.some(e => e.id === 'bot:b1->memory:center')).toBe(true)
  })

  it('activates exact knowledge base beam when searching KB', () => {
    const graph = buildMissionGraph(sampleTopo, [{
      id: 'msg-1',
      botId: 'b1',
      botName: '客服小Q',
      conversationId: 'c1',
      conversationName: '产品交流群',
      sender: '林晓',
      question: '怎么退款',
      stage: '知识库检索',
      stepKey: 'knowledge',
      stepLabel: '知识检索',
      knowledgeBaseIds: ['k1'],
      hitKnowledgeBases: [{ id: 'k1', name: '产品手册库', hits: 3 }],
      modelProfileId: 'm1',
    }])

    const kb1Edge = graph.edges.find(e => e.id === 'bot:b1->kb:k1')
    const kb2Edge = graph.edges.find(e => e.id === 'bot:b2->kb:k2')
    expect(kb1Edge?.data?.mode).toBe('active')
    expect(kb1Edge?.data?.label).toBe('命中 3 段')
    expect(kb2Edge?.data?.mode).toBe('idle')

    expect(graph.nodes.find(n => n.id === 'bot:b1')?.data?.state).toBe('running')
    expect(graph.nodes.find(n => n.id === 'kb:k1')?.data?.hitLabel).toBe('命中 3 段')
  })

  it('merges concurrent multi-conversation flows and highlights model badge on bot node', () => {
    const graph = buildMissionGraph(sampleTopo, [
      {
        id: 'msg-1',
        botId: 'b1',
        botName: '客服小Q',
        conversationId: 'c1',
        conversationName: '产品交流群',
        sender: '林晓',
        question: '退款政策',
        stage: '知识库检索',
        stepKey: 'knowledge',
        stepLabel: '知识检索',
        knowledgeBaseIds: ['k1'],
        hitKnowledgeBases: [{ id: 'k1', name: '产品手册库', hits: 3 }],
        modelProfileId: 'm1',
      },
      {
        id: 'msg-2',
        botId: 'b1',
        botName: '客服小Q',
        conversationId: 'c2',
        conversationName: '售后群',
        sender: '阿杰',
        question: 'API额度怎么算',
        stage: '模型生成 · 第 1 轮',
        stepKey: 'model',
        stepLabel: '模型生成',
        knowledgeBaseIds: ['k1'],
        hitKnowledgeBases: [{ id: 'k1', name: '产品手册库', hits: 2 }],
        modelProfileId: 'm1',
        modelName: 'Qwen Plus',
      },
    ])

    const bot1 = graph.nodes.find(n => n.id === 'bot:b1')
    expect(bot1?.data?.state).toBe('running')
    expect(bot1?.data?.activeCount).toBe(2)
    expect(bot1?.data?.liveMessages).toHaveLength(2)
    expect(bot1?.data?.badgeText).toContain('2 并发')
    expect(bot1?.data?.modelActive).toBe(true)
    expect(bot1?.data?.modelName).toBe('Qwen Plus')

    // msg-1 正在检索 k1，msg-2 已进入模型生成（把 k1 标为 done），并发优先级应保留 k1 为 running 且累计 5 段命中
    const kb1 = graph.nodes.find(n => n.id === 'kb:k1')
    expect(kb1?.data?.state).toBe('running')
    expect(kb1?.data?.hitLabel).toBe('命中 5 段')
  })

  it('activates reverse delivery beam directly from bot to conversation when replying', () => {
    const graph = buildMissionGraph(sampleTopo, [{
      id: 'msg-1',
      botId: 'b1',
      conversationId: 'c1',
      sender: '林晓',
      question: '怎么退款',
      stage: '投递第 1 段',
      stepKey: 'delivery',
      stepLabel: '分段投递',
      hitKnowledgeBases: [{ id: 'k1', name: '产品手册库', hits: 2 }],
      modelProfileId: 'm1',
    }])

    expect(graph.edges.find(e => e.id === 'conv:c1->bot:b1')?.data?.reverse).toBe(true)
    expect(graph.nodes.find(n => n.id === 'kb:k1')?.data?.state).toBe('done')
  })

  it('traces connected branch across all 3 columns when focusing a bot', () => {
    const graph = buildMissionGraph(sampleTopo, [], 'bot:b1')
    expect(graph.nodes.find(n => n.id === 'bot:b1')?.data?.dimmed).toBe(false)
    expect(graph.nodes.find(n => n.id === 'conv:c1')?.data?.dimmed).toBe(false)
    expect(graph.nodes.find(n => n.id === 'conv:c2')?.data?.dimmed).toBe(false)
    expect(graph.nodes.find(n => n.id === 'kb:k1')?.data?.dimmed).toBe(false)
    expect(graph.nodes.find(n => n.id === 'bot:b2')?.data?.dimmed).toBe(true)
    expect(graph.nodes.find(n => n.id === 'conv:c3')?.data?.dimmed).toBe(true)
    expect(graph.nodes.find(n => n.id === 'kb:k2')?.data?.dimmed).toBe(true)
  })
})
