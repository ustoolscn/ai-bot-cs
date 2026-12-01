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
    pipelines: [],
    alerts: [],
    stageAverages: [],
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
