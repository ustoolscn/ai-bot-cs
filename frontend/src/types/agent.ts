import type { MessageAttachment } from './conversation'

export interface AgentExample {
  question: string
  answer: string
}

export type StatusImageStyle = 'brief' | 'table' | 'heatmap' | 'night' | 'page' | 'off'
export type EmojiPolicy = 'off' | 'minimal' | 'natural' | 'expressive'
export type GroupChimeInLevel = 'off' | 'restrained' | 'moderate' | 'active'
export type RelationshipStage = 'stranger' | 'acquaintance' | 'familiar' | 'close_friend'

export interface CompanionSettings {
  enabled: boolean
  backstory: string
  personalityTraits: string[]
  catchphrases: string[]
  humorLevel: number
  warmthLevel: number
  emojiPolicy: EmojiPolicy
  circadianAware: boolean
  realTimeEmotion: boolean
  groupChimeIn: GroupChimeInLevel
  chimeInCooldownMinutes: number
  quietHoursStart: string
  quietHoursEnd: string
  reflectionIntervalTurns: number
  proactiveEnabled: boolean
  proactiveDailyBudget: number
  typingIndicator: boolean
  dynamicTypingDelay: boolean
}

export interface LiveDataSettings {
  enabled: boolean
  baseUrl: string
  hasAccessToken: boolean
  userId: string
  injectSnapshot: boolean
  priceNote: string
  statusPageUrl?: string
  statusImageStyle?: StatusImageStyle
}

export interface AgentSettings {
  personaName: string
  stylePrompt: string
  examples: AgentExample[]
  companion?: CompanionSettings
  groupReplyChars: number
  privateReplyChars: number
  splitLongReplies: boolean
  maxReplyParts: number
  sanitizeMarkdown: boolean
  maxOutputTokens: number
  historyTokenBudget: number
  rewriteQuery: boolean
  summaryEnabled: boolean
  memoryEnabled: boolean
  maxMemories: number
  decisionProfileId: string
  auxChatProfileId: string
  embeddingProfileId: string
  toolsEnabled: boolean
  maxToolSteps: number
  handoffPauseMinutes: number
  replyQuietSeconds?: number
  replyMaxWaitSeconds?: number
  evaluationEnabled: boolean
  staffMiningEnabled: boolean
  autoPublishStaff: boolean
  autoOverwriteKnowledge?: boolean
  autoPublishMinConfidence: number
  learningKnowledgeBaseId: string
  gapSimilarity: number
  liveData: LiveDataSettings
}

export interface Announcement {
  content: string
  publishDate: string
  type?: string
}

export interface Monitor {
  category: string
  name: string
  status: number
  uptime: number
}

export interface PriceQuote {
  model: string
  group: string
  groupRatio: number
  billing: 'per_token' | 'per_call' | 'tiered_expr' | 'video_seconds' | 'unknown'
  inputUsdPerMillionTokens?: number
  outputUsdPerMillionTokens?: number
  cacheReadUsdPerMillionTokens?: number
  cacheWriteUsdPerMillionTokens?: number
  usdPerCall?: number
  baseBillingExpr?: string
  outputUsdPerSecond?: Record<string, number>
  inputUsdPerSecond?: number
  baseFps?: number
  availableGroups?: string[]
}

export interface ServiceMetrics {
  request_count: number
  success_count: number
  success_rate: number | null
  median_ttft_ms: number | null
}

export interface LiveData {
  serviceStatus?: Partial<Record<'hour' | 'day', { generatedAt: string; overall: ServiceMetrics }>>
  enabled: boolean
  fetchedAt?: string
  lastAttemptAt?: string
  /** 超过 24 小时未同步、上次同步失败或数据不完整 */
  possiblyStale?: boolean
  lastError: string
  systemName: string
  notice: string
  announcements: Announcement[] | null
  monitors: Monitor[] | null
  groups: Array<{ group: string; ratio?: number; description?: string }> | null
  modelCount: number
  models: PriceQuote[] | null
  promptPreview: string
}

export interface Skill {
  id?: string
  name: string
  description: string
  instructions: string
  tools: string[]
  enabled: boolean
  sortOrder: number
}

export interface BuiltinTool {
  name: string
  description: string
  requiresLiveData: boolean
  requiresKnowledgeBase: boolean
}

export interface CustomTool {
  id?: string
  name: string
  description: string
  enabled: boolean
  method: 'GET' | 'POST'
  url: string
  headerNames?: string[]
  timeoutSeconds: number
  parameters: Record<string, unknown>
}

/** 一条问答、候选或回复带的素材（按顺序发出） */
export interface Material {
  id: string
  kind: 'image' | 'video'
  mime?: string
  url: string
  filename?: string
  sizeBytes?: number
  posterUrl?: string | null
}

/** 编辑中的素材：已保存的（existing）或新选的文件（file），数组顺序就是发送顺序 */
export interface MaterialDraft {
  key: string
  existing?: Material
  file?: File
}

export interface EntryRevision {
  version: number
  question: string
  aliases?: string[]
  answer: string
  source?: string
  updatedAt: string
  replacedBySource?: string
  reason?: string
}

export interface Candidate {
  id: string
  materials?: Material[]
  knowledgeBaseId?: string
  knowledgeBaseName?: string
  question: string
  aliases: string[]
  answer: string
  source: string
  evidence: Array<Record<string, string>>
  confidence: number
  status: string
  reviewNote: string
  createdAt: string
  targetEntryId?: string | null
  mergeAction?: 'create' | 'update' | string
  mergeReason?: string
  targetQuestion?: string
  targetAnswer?: string
  targetUpdatedAt?: string
}

export interface Entry {
  id: string
  materials?: Material[]
  knowledgeBaseId: string
  knowledgeBaseName: string
  question: string
  aliases: string[]
  answer: string
  source: string
  status: string
  indexStatus: string
  indexError: string
  version: number
  hitCount: number
  helpfulCount: number
  unhelpfulCount: number
  updatedAt: string
  revisionHistory?: EntryRevision[]
}

export interface Gap {
  id: string
  question: string
  occurrences: number
  status: string
  firstSeenAt: string
  lastSeenAt: string
  knowledgeBaseId?: string | null
  knowledgeBaseName?: string
}

export interface Feedback {
  id: string
  source: string
  rating: string
  comment: string
  correctedAnswer: string
  createdAt: string
  answer: string
  question: string
  messageId?: string
  conversationName: string
  read?: boolean
  knowledgeBaseId?: string | null
  knowledgeBaseName?: string
}

export interface Memory {
  id: string
  subjectId?: string
  botId: string
  botName: string
  conversationId?: string
  sourceConversationName?: string
  sourceBotName?: string
  userId: string
  displayName: string
  kind: string
  content: string
  hasEmbedding: boolean
  confidence: number
  importance?: number
  emotionTag?: string
  accessCount?: number
  resolvedAt?: string | null
  pinned: boolean
  source: string
  updatedAt: string
  lastUsedAt?: string
  eventAt?: string
}

export interface IdentityLink {
  id: string
  botId?: string | null
  botName: string
  identityType: 'qq_union_id' | 'member_openid' | 'user_openid' | string
  identityValue: string
  displayName: string
  conversationId?: string | null
  conversationName?: string
}

export interface UserMoodState {
  currentMood?: string
  intensity?: number
  valence?: number
  negativeStreak?: number
  updatedAt?: string
}

/** 一个人格维度：0-100 分，confidence 0-1，evidence 是来自对话的一句依据；还看不出来时为 null */
export type PersonaTrait = { score: number; confidence: number; evidence?: string } | null

export interface Persona {
  summary?: string
  observedTurns?: number
  updatedAt?: string
  bigFive?: Partial<Record<'openness' | 'conscientiousness' | 'extraversion' | 'agreeableness' | 'stability', PersonaTrait>>
  communication?: Partial<Record<'verbosity' | 'formality' | 'directness' | 'patience' | 'emotion' | 'humor' | 'decision', PersonaTrait>>
  expertise?: (NonNullable<PersonaTrait> & { domains?: string[] }) | null
  relationship?: { satisfaction?: PersonaTrait; trust?: PersonaTrait; mood?: string; trend?: 'up' | 'flat' | 'down' } | null
  roles?: string[]
  interests?: string[]
  habits?: string[]
  needs?: string[]
  avoid?: string[]
  tips?: string[]
}

export interface SubjectSummary {
  id: string
  displayName: string
  nicknames: string[]
  profileContent: string
  persona?: Persona | null
  familiarity: number
  affinity: number
  trust: number
  relationshipStage: RelationshipStage
  interactionTurns: number
  interactionDays: number
  turnsSinceReflection: number
  lastReflectedAt?: string | null
  lastInteractionAt?: string | null
  moodState?: UserMoodState
  updatedAt?: string
  memoryCount: number
  links: IdentityLink[]
}

export interface GroupMemoryItem {
  id: string
  kind: string
  content: string
  importance: number
  expiresAt?: string | null
  createdAt?: string
  updatedAt?: string
}

export interface ProactiveTrigger {
  id: string
  subjectId?: string | null
  subjectName?: string
  conversationId: string
  conversationName: string
  botName: string
  kind: string
  topic: string
  scheduledAt: string
  status: 'pending' | 'sent' | 'skipped' | 'failed' | 'cancelled' | string
  skipReason?: string
  sentMessageId?: string | null
  createdAt: string
}

export interface TurnPerception {
  replyMode?: string
  socialOnly?: boolean
  needsWebSearch?: boolean
  isChimeIn?: boolean
  userMood?: string
  moodIntensity?: number
  valence?: number
  sarcasm?: boolean
  needEmpathyFirst?: boolean
  memoryFocus?: string
  topicHint?: string
  suggestHandoff?: boolean
}

export interface RecalledMemoryItem {
  id?: string
  kind: string
  content: string
  importance?: number
  emotionTag?: string
  sourceWhere?: string
  resolved?: boolean
  score?: number
}

export interface LearningStats {
  pendingCandidates: number
  publishedEntries: number
  openGaps: number
  feedback7d: number
  negativeFeedback7d: number
  unreadNegativeFeedback?: number
  activeMemories: number
  openHandoffs: number
}

export interface HandoffMessage {
  id: string
  direction: string
  senderName: string
  content: string
  parts?: MessageAttachment[]
  eventType: string
  eventAt: string
  status?: string
  deliveryError?: string
}

export type HandoffCloseMethod = 'qq' | 'web' | 'timeout'

export interface Handoff {
  id: string
  claimedByName?: string | null
  claimedById?: string | null
  claimedVia?: 'qq' | 'web' | null
  claimedAt?: string | null
  closeMethod?: HandoffCloseMethod | null
  conversationName: string
  conversationType: string
  userId: string
  displayName: string
  messageId?: string
  messageContent: string
  reason: string
  status: string
  pausedUntil?: string
  createdAt: string
  resolvedAt?: string
  recent: HandoffMessage[]
  ticketNumber?: string
  humanRepliedBy?: string
  humanReplyContent?: string
  humanRepliedAt?: string
  notifications?: Array<{ conversationId: string; status: string; error?: string }>
}

export interface Member {
  userId: string
  displayName: string
  avatar?: string
  joinedAt?: string
  unionId?: string
  role?: string
  isBot?: boolean
  active: boolean
  isStaff: boolean
  isBlocked?: boolean
  blockedUserIds?: string[]
  lastSeenAt: string
  memoryCount: number
  messageCount: number
  /** 今天在这个会话里用生图模型生成了几张 */
  imagesToday?: number
}

export interface BlockedAction {
  id: string
  conversationId: string
  status: 'pending' | 'kicked' | 'failed' | 'disabled'
  attempts: number
  error: string
  lastAttemptAt: string | null
  updatedAt: string
}

export interface BlockedUser {
  id: string
  botId: string
  botName: string
  conversationId: string | null
  userId: string
  displayName: string
  reason: string
  autoKick: boolean
  createdAt: string
  actions: BlockedAction[]
}

export interface StaffLearningJob {
  id: string
  status: 'pending' | 'processing' | 'completed' | 'failed'
  attempts: number
  error: string
  updatedAt: string
}

export interface StaffLearning {
  staff: Array<{ userId: string; displayName: string; availableMessages: number }>
  style: string
  sampleCount: number
  excludedSampleCount?: number
  sourceMessageIds: string[]
  learnedAt: string | null
  source: string
  job: StaffLearningJob | null
  targetKind?: 'service' | 'global'
  targetServiceId?: string
  targetBotId?: string
  targetName?: string
  absorbedStyle?: string
}

export interface EvalCase {
  id?: string
  question: string
  expected: string
  source?: string
  enabled: boolean
}

export interface EvalRun {
  id: string
  name: string
  chatProfileName: string
  status: string
  total: number
  completed: number
  avgScore?: number
  avgLength?: number
  error?: string
  createdAt: string
  finishedAt?: string
}

export interface EvalResult {
  id: string
  question: string
  expected: string
  answer: string
  score?: number
  verdict: string
  toolsUsed: string[]
  latencyMs: number
  error?: string
}

export interface AgentStep {
  type: string
  name?: string
  input?: string
  output?: string
  error?: string
  latencyMs: number
}

export interface MessageAgentDetail {
  id: string
  question: string
  answer: string
  senderName?: string
  senderIsStaff?: boolean
  eventAt?: string
  agentRuns?: Array<{
    rewrittenQuery?: string
    steps?: AgentStep[]
    evaluation?: Record<string, unknown>
    perception?: TurnPerception
    recalledMemories?: RecalledMemoryItem[]
    directorNotes?: string
  }>
  feedback?: Array<{ id: string; source: string; rating: string; comment: string; correctedAnswer: string; createdAt: string }>
  replies?: Array<{ id: string; eventType: string; content: string; status: string; eventAt: string }>
}
