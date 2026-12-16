import type { HandoffStatus } from './bot'
import type { Status } from './common'

export interface ChatPreview {
  content: string
  senderName?: string
  direction: 'inbound' | 'outbound'
  at: string
  mentionNames?: Record<string, string>
}

export interface QQBotState {
  memberOpenId: string
  joinedAt?: string
  allowProactiveMsg?: boolean
  recvMsgSetting?: 'all' | 'only_mention' | 'mention_and_context'
  memberRole?: 'admin' | 'member' | 'owner'
  adminPermissions?: Partial<Record<'remove_member' | 'recall_others_message' | 'at_all_members', boolean>>
  updatedAt: string
  syncedAt?: string
}

export interface QQAnnouncementPage {
  nextCursor: string
  items: {
    type: 'instruction' | 'announcement'
    content: string
    publishedAt: string
    pinned: boolean
    publisherName: string
    publisherOpenId: string
    readCount: number
    images: string[]
  }[]
}

export interface Conversation {
  qqBotState?: QQBotState
  welcomeEnabled?: boolean
  serviceName?: string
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

export interface MessageAttachment {
  waveUrl?: string
  transcript?: string
  type: string
  text?: string
  filename?: string
  contentType?: string
  sizeBytes?: number
  width?: number
  height?: number
  previewUrl?: string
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

export interface ChatPage {
  items: ChatItem[]
  nextBefore: string | null
}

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

export interface ContextMessage {
  name?: string
  replyTo?: string
  role: 'system' | 'developer' | 'user' | 'assistant' | string
  content: string
  parts?: MessageAttachment[]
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
