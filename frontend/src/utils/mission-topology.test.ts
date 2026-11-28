import { describe, expect, it } from 'vitest'
import { buildMissionGraph } from './mission-topology'
import type { SystemTopology } from '@/types'

const sampleTopo: SystemTopology = {
  bots: [
    { id: 'b1', name: '客服小Q', enabled: true, status: 'online', conversationCount: 2, messages24h: 120, activeCount: 1 },
    { id: 'b2', name: '知识助手', enabled: true, status: 'online', conversationCount: 1, messages24h: 60, activeCount: 0 },
  ],
  conversations: [
    { id: 'c2', botId: 'b2', name: '售后群', type: 'group', enabled: true, triggerMode: 'smart', knowledgeBaseIds: ['k2'], chatProfileId: 'm1', messages24h: 60 },
    { id: 'c1', botId: 'b1', name: '产品交流群', type: 'group', enabled: true, triggerMode: 'smart', knowledgeBaseIds: ['k1'], chatProfileId: 'm1', messages24h: 120 },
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

    const bot1 = graph.nodes.find(n => n.id === 'bot:b1')
    expect(bot1?.data?.state).toBe('running')
    const kb1 = graph.nodes.find(n => n.id === 'kb:k1')
    expect(kb1?.data?.state).toBe('running')
    expect(kb1?.data?.hitLabel).toBe('命中 3 段')
  })

  it('activates reverse delivery beam when sending reply back to conversation', () => {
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

    const returnEdge = graph.edges.find(e => e.id === 'conv:c1->bot:b1')
    expect(returnEdge?.data?.mode).toBe('active')
    expect(returnEdge?.data?.reverse).toBe(true)
    const kb1 = graph.nodes.find(n => n.id === 'kb:k1')
    expect(kb1?.data?.state).toBe('done')
  })

  it('dims unrelated nodes when focusing a specific bot', () => {
    const graph = buildMissionGraph(sampleTopo, [], 'bot:b1')
    expect(graph.nodes.find(n => n.id === 'bot:b1')?.data?.dimmed).toBe(false)
    expect(graph.nodes.find(n => n.id === 'conv:c1')?.data?.dimmed).toBe(false)
    expect(graph.nodes.find(n => n.id === 'kb:k1')?.data?.dimmed).toBe(false)
    expect(graph.nodes.find(n => n.id === 'bot:b2')?.data?.dimmed).toBe(true)
    expect(graph.nodes.find(n => n.id === 'kb:k2')?.data?.dimmed).toBe(true)
  })
})
