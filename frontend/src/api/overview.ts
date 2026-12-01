import { request } from './client'
import { dateText, loadOrMock, timeText } from './helpers'
import { mockOverview } from '@/mock/data'
import { createEmptyOverview } from '@/utils/overview'
import { rememberMentionNames } from '@/utils/mentions'
import type { ActiveTask, AlertItem, MessageTimeline, Status, SystemOverview } from '@/types'

type BackendPipeline = {
  sender?: string
  senderId?: string
  mentionNames?: Record<string, string>
  timeline?: MessageTimeline
  id: string
  time: string
  bot: string
  botId?: string
  conversation: string
  conversationId?: string
  content: string
  eventType?: string
  eventMs: number
  contextMs: number
  contextLabel?: string
  contextStatus?: Status
  retrieval: { status: Status; ms: number; hit: string }
  model: { status: Status; ms?: number; name?: string }
  modelProfileId?: string
  serviceId?: string
  serviceName?: string
  knowledgeBaseIds?: string[]
  hitKnowledgeBases?: SystemOverview['pipelines'][number]['hitKnowledgeBases']
  delivery: { status: Status; ms?: number }
  totalMs: number
}

type BackendOverview = {
  bots: number
  conversations: number
  messages24h: number
  triggered?: number
  successful?: number
  failedHandled?: number
  repliedCount?: number
  pendingTasks: number
  pendingInbox?: number
  pendingOutbox?: number
  pendingDocuments?: number
  processingDocuments?: number
  failedTasks?: number
  readyDocuments: number
  totalDocuments?: number
  pipelines?: BackendPipeline[]
  alerts?: AlertItem[]
  activeTasks?: ActiveTask[]
  queuedTasks?: number
  processingTasks?: number
  stageAverages?: Array<{ label: string; averageMs: number; samples: number; startOffsetMs?: number }>
  topology?: SystemOverview['topology']
  hourlyTrend?: SystemOverview['hourlyTrend']
  version: string
}

export function fetchOverview() {
  return loadOrMock(async () => {
    const raw = await request<BackendOverview>({ url: '/system/overview' })
    raw.pipelines?.forEach(row => rememberMentionNames(row.mentionNames))
    const view = createEmptyOverview()
    const triggered = raw.triggered ?? 0
    const successful = raw.successful ?? 0
    const successRate = triggered ? (successful / triggered) * 100 : 0
    view.messages24h = raw.messages24h
    view.successRate = triggered ? successRate : null
    view.triggeredCount = triggered
    view.successfulCount = successful
    view.failedHandledCount = raw.failedHandled ?? Math.max(0, triggered - successful)
    view.repliedCount = raw.repliedCount ?? null
    view.pipelines = (raw.pipelines || []).map(row => ({ ...row, time: timeText(row.time) }))
    view.alerts = (raw.alerts || []).map(alert => ({ ...alert, time: dateText(alert.time) }))
    view.queues.inbox = raw.pendingInbox ?? raw.pendingTasks
    view.queues.outbox = raw.pendingOutbox ?? 0
    view.queues.knowledge = (raw.pendingDocuments ?? 0) + (raw.processingDocuments ?? 0)
    view.queues.failed = raw.failedTasks ?? 0
    if (raw.queuedTasks != null) view.queues.inbox = raw.queuedTasks
    view.stageAverages = (raw.stageAverages || []).map(s => ({
      label: s.label,
      ms: s.averageMs,
      startMs: s.startOffsetMs,
      status: 'success',
      detail: s.samples + ' 次',
    }))
    if (raw.topology) {
      view.topology = {
        bots: raw.topology.bots || [],
        services: raw.topology.services || [],
        conversations: raw.topology.conversations || [],
        knowledgeBases: raw.topology.knowledgeBases || [],
        models: raw.topology.models || [],
        memory: raw.topology.memory || { subjectCount: 0, memoryCount: 0, groupMemoryCount: 0 },
      }
    }
    if (raw.hourlyTrend) {
      view.hourlyTrend = raw.hourlyTrend
    }
    view.active = raw.activeTasks
      ? raw.activeTasks.map(task => {
          rememberMentionNames(task.mentionNames)
          return { ...task, time: task.time ? timeText(task.time) : undefined }
        })
      : view.pipelines
          .filter(
            row =>
              row.timeline &&
              row.timeline.totalMs == null &&
              row.timeline.stages.some(s => s.status === 'processing' || s.status === 'pending'),
          )
          .map(row => {
            const stages = row.timeline!.stages
            const current = stages.find(s => s.status === 'processing') ?? stages.find(s => s.status === 'pending')
            return {
              id: row.id,
              bot: row.bot,
              botId: row.botId,
              conversation: row.conversation || '',
              conversationId: row.conversationId,
              sender: row.sender || '',
              question: row.content || '',
              stage: current?.label || '处理中',
              elapsedMs: stages.at(-1)?.elapsedMs,
              time: row.time,
              mentionNames: row.mentionNames,
              timeline: row.timeline,
              knowledgeBaseIds: row.knowledgeBaseIds,
              hitKnowledgeBases: row.hitKnowledgeBases,
              modelProfileId: row.modelProfileId,
              modelName: row.model?.name,
              serviceId: row.serviceId,
              serviceName: row.serviceName,
            }
          })
    return view
  }, mockOverview)
}
