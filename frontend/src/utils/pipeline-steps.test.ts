import { describe, expect, it } from 'vitest'
import { buildLivePipelineSteps, stageToCommandNode } from './pipeline-steps'

describe('pipeline-steps', () => {
  it('places context and memory recall before reply decision and tracks live progress', () => {
    const steps = buildLivePipelineSteps({
      isLive: true,
      activeStage: '判断是否回复',
      timeline: {
        totalMs: null,
        stages: [
          { label: '接收', status: 'success', ms: 0 },
          { label: '接单检查', status: 'success', ms: 18, detail: '会话可接待' },
          { label: '上下文构建', status: 'success', ms: 24, detail: '历史 6 条' },
          { label: '记忆召回', status: 'success', ms: 15, detail: '人物记忆 2 条' },
          { label: '判断是否回复', status: 'processing', ms: null },
        ],
      },
    })

    expect(steps.map(s => s.key)).toEqual(['intake', 'context', 'memory', 'decision', 'emotion', 'knowledge', 'model', 'delivery'])
    expect(steps.find(s => s.key === 'intake')?.status).toBe('done')
    expect(steps.find(s => s.key === 'context')?.status).toBe('done')
    expect(steps.find(s => s.key === 'memory')?.status).toBe('done')
    expect(steps.find(s => s.key === 'decision')?.status).toBe('active')
    expect(steps.find(s => s.key === 'emotion')?.status).toBe('pending')
    expect(steps.find(s => s.key === 'knowledge')?.status).toBe('pending')
    expect(steps.find(s => s.key === 'model')?.status).toBe('pending')
    expect(steps.find(s => s.key === 'delivery')?.status).toBe('pending')
  })

  it('tracks multi-turn model + tool calls and non-business skip of KB', () => {
    const steps = buildLivePipelineSteps({
      isLive: false,
      outcome: 'replied',
      timeline: {
        totalMs: 2100,
        stages: [
          { label: '接收', status: 'success', ms: 0 },
          { label: '接单检查', status: 'success', ms: 12 },
          { label: '上下文构建', status: 'success', ms: 15 },
          { label: '记忆召回', status: 'success', ms: 45, detail: '人物记忆 3 条，群情景 1 条 · 熟络' },
          { label: '判断是否回复', status: 'success', ms: 220, detail: '需要回复' },
          { label: '模型生成 · 第 1 轮', status: 'success', ms: 600 },
          { label: '工具 · query_status', status: 'success', ms: 180 },
          { label: '模型生成 · 第 2 轮', status: 'success', ms: 540 },
          { label: '回复整理与分段', status: 'success', ms: 8 },
          { label: '投递第 1 段', status: 'success', ms: 240 },
        ],
      },
    })

    expect(steps.find(s => s.key === 'context')?.status).toBe('done')
    expect(steps.find(s => s.key === 'memory')?.status).toBe('done')
    expect(steps.find(s => s.key === 'decision')?.status).toBe('done')
    expect(steps.find(s => s.key === 'knowledge')?.status).toBe('skipped')
    const modelStep = steps.find(s => s.key === 'model')
    expect(modelStep?.status).toBe('done')
    expect(modelStep?.subLabel).toBe('2 轮 · 1 工具')
    expect(modelStep?.ms).toBe(1320)
    expect(steps.find(s => s.key === 'delivery')?.status).toBe('done')
  })

  it('highlights live activeStage even before timeline rows arrive', () => {
    const steps = buildLivePipelineSteps({
      isLive: true,
      activeStage: '知识库检索',
    })
    expect(steps.find(s => s.key === 'knowledge')?.status).toBe('active')
    expect(steps.find(s => s.key === 'model')?.status).toBe('pending')
  })

  it('maps backend stage labels to 3D command nodes', () => {
    expect(stageToCommandNode('记忆召回')).toBe('memory')
    expect(stageToCommandNode('情绪与意图感知')).toBe('memory')
    expect(stageToCommandNode('知识库检索')).toBe('knowledge')
    expect(stageToCommandNode('问题改写')).toBe('knowledge')
    expect(stageToCommandNode('模型生成 · 第 1 轮')).toBe('pipeline')
    expect(stageToCommandNode('投递第 1 段')).toBe('delivery')
    expect(stageToCommandNode('接单检查')).toBe('intake')
  })
})
