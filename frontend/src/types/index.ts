export interface ApiEnvelope<T> { data: T }
export interface ApiErrorEnvelope { error: { code: string; message: string } }

export type Status = 'online' | 'offline' | 'warning' | 'success' | 'failed' | 'processing' | 'pending' | 'unindexed' | 'skipped' | 'merged'

export interface Bot {
  id: string
  name: string
  appId: string
  status: Status
  enabled: boolean
  callbackPath: string
  callbackUrl: string
  lastEventAt: string
  services?: Array<{ id: string; name: string }>
  operatorCount?: number
}

export type ModelProviderId = 'compatible' | 'deepseek' | 'zhipu' | 'typesafe' | 'google'
/** decision = 只做判断、不生成文字的模型（目前仅 TypeSafe Jev） */
export type ModelKind = 'chat' | 'embedding' | 'image' | 'decision'
export type WebSearchMode = 'disabled' | 'qwen' | 'openai' | 'responses' | 'custom' | 'deepseek' | 'zhipu'

export interface ModelPresetModel {
  kind: ModelKind
  model: string
  label: string
  supportsWebSearch?: boolean
  dimension?: number
}

export interface ModelProviderPreset {
  id: Exclude<ModelProviderId, 'compatible'>
  name: string
  baseUrl: string
  webSearchMode: WebSearchMode
  keyUrl?: string
  models: ModelPresetModel[]
}

export interface ModelProfile {
  id: string
  name: string
  kind: ModelKind
  /** compatible = 第三方 OpenAI 兼容接口；其余为官方预置服务商 */
  provider: ModelProviderId
  model: string
  baseUrl: string
  maskedKey: string
  status: Status
  latency: number
  dimension?: number
  webSearchMode: WebSearchMode
  reasoningEffort: 'default' | 'none' | 'minimal' | 'low' | 'medium' | 'high'
  extraBody: Record<string, unknown>
  inputPricePerMillion?: number | null
  outputPricePerMillion?: number | null
  cacheReadPricePerMillion?: number | null
  cacheWritePricePerMillion?: number | null
  /** 生图模型：每张价格（元） */
  pricePerImage?: number | null
  /** null 表示直连 */
  proxyId?: string | null
}

export interface ModelProxy {
  id: string
  name: string
  /** 不含账号密码的地址 */
  address: string
  username: string
  hasPassword: boolean
}

export interface ModelProxyInput {
  id?: string
  name: string
  address: string
  username: string
  /** 留空表示保持原密码 */
  password: string
  clearPassword: boolean
}

export interface ProxyTestResult {
  reachable: boolean
  latencyMs: number
  error: string
}

export interface HumanOperator {
  conversationId: string
  userOpenId: string
  name: string
  enabled: boolean
}

export type HandoffStatus = 'waiting_human' | 'human_processing' | 'human_closed'

export interface ModelTestInput {
  input: string
  systemPrompt?: string
  /** 联网测试：要求本次请求带上联网搜索 */
  webSearch?: boolean
  /** 图生图测试：可选 1~4 张参考图 */
  images?: File[]
  /** 局部重绘测试：可选蒙版图（PNG 透明区域或黑白图白色区域表示重绘） */
  mask?: File | null
  size?: string
  quality?: string
}

export interface ModelSearchSource {
  title?: string
  url: string
  siteName?: string
}

export type ModelTestResult =
  | { kind: 'chat'; model: string; content: string; latencyMs: number; inputTokens: number; outputTokens: number; searched?: boolean; searchQueries?: string[]; sources?: ModelSearchSource[] }
  | { kind: 'embedding'; model: string; dimensions: number; vectorPreview: number[]; latencyMs: number }
  | { kind: 'image'; model: string; imageUrl?: string; latencyMs: number; endpoint?: string; referenceCount?: number; usedMask?: boolean }
  | { kind: 'decision'; model: string; content: string; decision: ModelDecision; latencyMs: number; inputTokens: number; outputTokens: number }

export interface ModelDecision { reply: boolean; socialOnly: boolean; needsWebSearch: boolean }

export interface Conversation {
  serviceId?: string
  id: string
  botId: string
  platformId: string
  botName: string
  name: string
  platform: 'QQ'
  type: 'group' | 'c2c'
  triggerMode: 'mention_only' | 'always' | 'smart' | 'disabled'
  messageCount: number
  memberCount: number
  hasFullMessageEvents: boolean
  contextLimit: number
  knowledgeBaseNames: string[]
  knowledgeBaseIds: string[]
  chatProfileId: string
  systemPrompt: string
  lastActiveAt: string
  enabled: boolean
  /** 群头像（群聊）或对方头像（私聊），没有时为空 */
  avatar?: string
  /** 最后一条消息，用于聊天列表预览 */
  lastMessage?: ChatPreview | null
  /** 这个群每人每天最多生成几张图；null 表示跟随通用设置 */
  imageDailyLimit?: number | null
}

export interface ChatPreview {
  content: string
  senderName?: string
  direction: 'inbound' | 'outbound'
  at: string
  mentionNames?: Record<string, string>
}

/** 聊天界面里的一条消息：用户、机器人、人工/管理员、系统 */
export interface ChatItem {
  id: string
  direction: 'inbound' | 'outbound'
  role: 'user' | 'bot' | 'human' | 'system'
  senderId?: string
  senderName?: string
  /** 发言人头像；出站消息是机器人头像 */
  senderAvatar?: string
  /** 机器人消息的来源：AI 回复、定时任务、日报、通知、入群欢迎 */
  kind?: 'reply' | 'scheduled' | 'report' | 'notice' | 'welcome' | 'manual' | 'message' | string
  content: string
  mentionNames?: Record<string, string>
  attachments: MessageAttachment[]
  at: string
  status?: 'pending' | 'processing' | 'sent' | 'failed' | string
  error?: string
  replyToId?: string
  messageId?: string
  canReply?: boolean
  quotable?: boolean
}

export interface ChatPage { items: ChatItem[]; nextBefore: string | null }

export interface TimingStage {
  label: string
  status: string
  detail?: string
  ms?: number | null
  elapsedMs?: number | null
  startMs?: number | null
}
export interface MessageTimeline {
  stages: TimingStage[]
  totalMs: number | null
}

export interface MessageRecord {
  timeline?: MessageTimeline
  /** 消息、回复、上下文里 <@openid> 对应的昵称 */
  mentionNames?: Record<string, string>
  id: string
  time: string
  botName: string
  botId?: string
  conversationName: string
  conversationId?: string
  conversationType?: 'group' | 'private'
  sender: string
  senderId?: string
  /** 当前对这个发送者生效的黑名单记录（本群 + 机器人全局），空表示没拉黑 */
  senderBlockedIds?: string[]
  question: string
  answer: string
  eventType: string
  model: string
  status: Status
  latency: number
  tokens: number
  inputTokens: number
  outputTokens: number
  cachedInputTokens?: number
  cacheWriteTokens?: number
  cacheHitRate?: number | null
  estimatedCost?: number | null
  knowledgeHits: number
  deliveryStatus: Status
  deliveryError?: string
  contextLatency: number
  retrievalLatency: number
  modelLatency: number
  deliveryLatency: number
  traceId: string
  platformMessageId?: string
  attachments: MessageAttachment[]
  answerAttachments: MessageAttachment[]
  contextMessages?: ContextMessage[]
  retrievedChunks?: Array<{ content?: string; score?: number; documentId?: string; id?: string }>
  handoffStatus?: HandoffStatus | null
  ticketNumber?: string
  humanRepliedAt?: string
  humanRepliedBy?: string
  humanReplyContent?: string
  humanDeliveryStatus?: 'pending' | 'processing' | 'sent' | 'failed' | 'expired' | null
  humanDeliveryError?: string
}

export interface ContextMessage {
  name?: string
  role: 'system' | 'developer' | 'user' | 'assistant' | string
  content: string
  parts?: MessageAttachment[]
}

export interface MessageAttachment {
  waveUrl?:string
  transcript?:string
  type: string
  text?: string
  filename?: string
  contentType?: string
  sizeBytes?: number
  width?: number
  height?: number
  previewUrl?: string
}

export interface KnowledgeDocument {
  id: string
  name: string
  type: string
  size: string
  chunks: number
  images?: number
  status: Status
  updatedAt: string
  lastError?: string
}

export type ChunkMode = 'smart' | 'semantic' | 'parent_child' | 'custom'

export interface KnowledgeChunkSettings {
  mode: ChunkMode
  chunkSize: number
  chunkOverlap: number
  parentSize: number
  childSize: number
  childOverlap: number
  semanticThreshold: number
  separators: string[]
  prependTitle: boolean
  cleanWhitespace: boolean
  contextualEnrich: boolean
  contextualProfileId?: string
}

export interface ChunkPreviewItem {
  index: number
  heading: string
  content: string
  parentContent?: string
  parentIndex?: number
  charCount: number
  mode: string
  contextSummary?: string
}

export interface ChunkPreviewResponse {
  documentName: string
  chunkSettings: KnowledgeChunkSettings
  totalChunks: number
  parentCount: number
  avgChars: number
  minChars: number
  maxChars: number
  previewLimited: boolean
  aiApplied?: {
    semantic: boolean
    contextual: boolean
    enhancedCount?: number
    note?: string
  }
  chunks: ChunkPreviewItem[]
}

export interface KnowledgeBase {
  id: string
  name: string
  description: string
  scope: 'global' | 'bot' | 'conversation'
  documents: number
  entries?: number
  chunks: number
  progress: number
  status: Status
  model: string
  embeddingProfileId?: string
  chunkSettings?: KnowledgeChunkSettings
  updatedAt: string
  documentList: KnowledgeDocument[]
  boundConversations?: Array<{ id: string; name: string }>
  boundAgents?: Array<{ id: string; name: string }>
}

export interface KnowledgeSearchHit {
  id?: string
  documentId?: string
  entryId?: string
  content: string
  heading?: string
  parentContent?: string
  mode?: string
  contextSummary?: string
  score: number
  hasImage?: boolean
}

export interface KnowledgeDocumentChunk {
  id: string
  chunkIndex: number
  content: string
  heading?: string
  parentContent?: string
  parentIndex?: number
  mode?: string
  contextSummary?: string
  charCount?: number
  hasImage: boolean
  imageUrl?: string
}

export interface KnowledgeMapBoundItem {
  id: string
  name: string
  type?: 'group' | 'private' | string
}

export interface KnowledgeMapDocument {
  id: string
  name: string
  type: string
  status: string
  sizeBytes: number
  chunkCount: number
  imageCount: number
  lastError: string
  updatedAt: string
  preview: string
}

export interface KnowledgeMapEntry {
  id: string
  question: string
  answer: string
  aliases: string[]
  status: string
  indexStatus: string
  source: string
  hitCount: number
  helpfulCount: number
  unhelpfulCount: number
  materialCount: number
  updatedAt: string
}

export interface KnowledgeMapCandidate {
  id: string
  question: string
  answer: string
  confidence: number
  source: string
  status: string
  createdAt: string
}

export interface KnowledgeMapGap {
  id: string
  question: string
  occurrences: number
  lastSeenAt: string
}

export interface KnowledgeMapCluster {
  id: number
  label: string
  keywords: string[]
  count: number
  x: number
  y: number
  z?: number
  radius: number
  colorIndex: number
}

export interface KnowledgeMapPoint {
  id: string
  kind: 'document' | 'entry' | 'gap'
  sourceId: string
  title: string
  snippet: string
  chunkIndex: number
  hasImage: boolean
  imageUrl?: string
  hitCount: number
  helpfulCount: number
  unhelpfulCount: number
  clusterId: number
  x: number
  y: number
  z?: number
}

export interface KnowledgeMapData {
  id: string
  name: string
  description: string
  embeddingProfileId: string
  embeddingModel: string
  chunkSettings?: KnowledgeChunkSettings
  documentCount: number
  readyDocumentCount: number
  entryCount: number
  readyEntryCount: number
  chunkCount: number
  unreadNegativeFeedback: number
  boundAgents: KnowledgeMapBoundItem[]
  boundConversations: KnowledgeMapBoundItem[]
  documents: KnowledgeMapDocument[]
  entries: KnowledgeMapEntry[]
  candidates: KnowledgeMapCandidate[]
  gaps: KnowledgeMapGap[]
  clusters: KnowledgeMapCluster[]
  points: KnowledgeMapPoint[]
}

export type KnowledgeInspectorSelection =
  | { type: 'document'; id: string }
  | { type: 'entry'; id: string }
  | { type: 'candidate'; id: string }
  | { type: 'gap'; id: string }
  | { type: 'point'; point: KnowledgeMapPoint }
  | null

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
  metrics: Array<{ label: string; value: string; sub?: string; trend?: string; direction?: 'up' | 'down'; good?: boolean }>
  pipelines: PipelineRow[]
  alerts: AlertItem[]
  stageAverages: TimingStage[]
  knowledge: { entries: number | null; progress: number; total: number; completed: number; indexing: number; failed: number; pending: number; queues: Array<{ name: string; progress: number; eta: string }> }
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
