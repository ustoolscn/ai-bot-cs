import type { Status } from './common'
import type { MessageTimeline, TimingStage } from './conversation'

export type PipelineOutcome = 'replied' | 'handoff' | 'skipped' | 'merged' | 'failed' | 'processing'

export interface HitKnowledgeBase {
  id: string
  name: string
  hits: number
  sources?: string[]
}

export interface TopologyBot {
  id: string
  name: string
  enabled: boolean
  status: string
  lastEventAt?: string | null
  defaultModelName?: string
  conversationCount: number
  messages24h: number
  activeCount: number
}

export interface TopologyService {
  id: string
  botId: string
  name: string
  chatProfileId?: string
  modelName?: string
  knowledgeBaseIds?: string[]
  conversationCount?: number
}

export interface TopologyConversation {
  id: string
  botId: string
  serviceId?: string
  name: string
  type: 'group' | 'private' | string
  enabled: boolean
  triggerMode: string
  knowledgeBaseIds: string[]
  chatProfileId?: string
  messages24h: number
  lastActiveAt?: string | null
}

export interface TopologyKB {
  id: string
  name: string
  documentCount: number
  entryCount: number
  chunkCount: number
  status: string
}

export interface TopologyModel {
  id: string
  name: string
  model: string
  provider: string
  isDefault: boolean
}

export interface TopologyMemory {
  subjectCount: number
  memoryCount: number
  groupMemoryCount: number
}

export interface HourlyTrendPoint {
  hour: string
  messages: number
  replied: number
  avgLatencyMs: number
}

export interface SystemTopology {
  bots: TopologyBot[]
  services?: TopologyService[]
  conversations: TopologyConversation[]
  knowledgeBases: TopologyKB[]
  models: TopologyModel[]
  memory: TopologyMemory
}

export interface PipelineRow {
  timeline?: MessageTimeline
  id: string
  time: string
  bot: string
  botId?: string
  conversation?: string
  conversationId?: string
  content?: string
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
  hitKnowledgeBases?: HitKnowledgeBase[]
  delivery: { status: Status; ms?: number }
  totalMs: number
  sender?: string
  senderId?: string
  /** 消息里 <@openid> 对应的昵称 */
  mentionNames?: Record<string, string>
  /** 处理结果，和消息记录的筛选一致 */
  outcome?: PipelineOutcome
  ticketNumber?: string
  error?: string
}

export interface AlertItem {
  id: string
  level: 'critical' | 'warning' | 'info'
  time: string
  bot: string
  content: string
  impact: string
  recovered: boolean
  /** inbox=收到后处理失败，outbox=回复没发出去，document=知识文档索引失败 */
  kind?: 'inbox' | 'outbox' | 'document'
  /** 出错的那条用户消息，用来跳到消息记录详情 */
  messageId?: string
  documentId?: string
  knowledgeBaseId?: string
  /** 原始错误信息 */
  detail?: string
}

/** 正在处理中的一条消息：哪个机器人在哪个群回复谁的什么问题，走到哪一步。 */
export interface ActiveTask {
  id: string
  bot: string
  botId?: string
  conversation: string
  conversationId?: string
  conversationType?: 'group' | 'private' | string
  sender: string
  question: string
  stage: string
  elapsedMs?: number | null
  time?: string
  mentionNames?: Record<string, string>
  timeline?: MessageTimeline
  knowledgeBaseIds?: string[]
  hitKnowledgeBases?: HitKnowledgeBase[]
  modelProfileId?: string
  modelName?: string
  serviceId?: string
  serviceName?: string
}

export interface SystemOverview {
  active: ActiveTask[]
  messages24h: number | null
  successRate: number | null
  triggeredCount: number | null
  successfulCount: number | null
  failedHandledCount: number | null
  repliedCount: number | null
  pipelines: PipelineRow[]
  alerts: AlertItem[]
  stageAverages: TimingStage[]
  queues: { inbox: number; outbox: number; knowledge: number; failed: number }
  topology?: SystemTopology
  hourlyTrend?: HourlyTrendPoint[]
}

export interface SystemSettings {
  publicBaseUrl: string
  defaultContextLimit: number
  aiRequestTimeoutSeconds: number
  messageRetentionDays: number
  /** 每人每天在一个会话里最多用生图模型生成几张，0 表示不限制 */
  imageDailyLimitDefault: number
  updatedAt?: string
}

export type CostRange = 'today' | '7d' | '30d' | 'all'

export interface CostSummary {
  /** 北京时间当天，按当前价格估算（元） */
  today: number | null
  /** 累计，按当前价格估算（元） */
  total: number | null
  byKind: Array<{ kind: 'chat' | 'embedding' | 'image'; cost: number; inputTokens: number; outputTokens: number; images: number }>
  byConversation: Array<{ id: string; name: string; cost: number }>
  byBot: Array<{ id: string; name: string; cost: number }>
  unpricedModels: string[]
}
