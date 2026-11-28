import type { SystemOverview } from '@/types'

export function createEmptyOverview(): SystemOverview {
  return {
    active: [],
    messages24h: null,
    successRate: null,
    triggeredCount: null,
    successfulCount: null,
    failedHandledCount: null,
    repliedCount: null,
    metrics: [
      { label: '总事件数', value: '—' },
      { label: '成功处理', value: '—' },
      { label: '平均处理耗时', value: '—' },
      { label: '超时率（>5s）', value: '—' },
      { label: '投递成功率', value: '—' },
      { label: '触发会话数', value: '—' },
    ],
    pipelines: [],
    alerts: [],
    stageAverages: [],
    knowledge: { entries: null, progress: 0, total: 0, completed: 0, indexing: 0, failed: 0, pending: 0, queues: [] },
    queues: { inbox: 0, outbox: 0, knowledge: 0, failed: 0 },
    topology: {
      bots: [],
      services: [],
      conversations: [],
      knowledgeBases: [],
      models: [],
      memory: { subjectCount: 0, memoryCount: 0, groupMemoryCount: 0 },
    },
    hourlyTrend: [],
  }
}
