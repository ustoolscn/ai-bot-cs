import { request } from './client'
import { asStatus, dateText, loadOrMock, mapChatAttachments, mapMessageParts, price, sanitizeServiceError } from './helpers'
import { modelProviderPresets } from '@/utils/model-providers'
import { rememberMentionNames } from '@/utils/mentions'
import {
  mockBots,
  mockChat,
  mockConversations,
  mockCosts,
  mockHumanOperators,
  mockMessages,
  mockModels,
  mockProxies,
} from '@/mock/data'
import type {
  Bot,
  BotServiceSummary,
  ChatItem,
  ChatPage,
  ChatPreview,
  Conversation,
  CostRange,
  CostSummary,
  HandoffStatus,
  HumanOperator,
  MessageRecord,
  MessageTimeline,
  ModelKind,
  ModelProfile,
  ModelProviderId,
  ModelProviderPreset,
  ModelProxy,
  ModelProxyInput,
  ModelTestInput,
  ModelTestResult,
  ProxyTestResult,
  SystemSettings,
  WebSearchMode,
} from '@/types'

type BackendBot = {
  id: string
  name: string
  appId: string
  enabled: boolean
  status: string
  lastEventAt?: string
  hasSecret: boolean
  callbackUrl?: string
  service?: BotServiceSummary | null
  operatorCount?: number
}

type BackendModel = {
  id: string
  name: string
  kind: ModelKind
  baseUrl: string
  model: string
  dimension?: number
  enabled: boolean
  isDefault: boolean
  hasApiKey: boolean
  provider?: ModelProviderId
  webSearchMode?: WebSearchMode
  reasoningEffort?: 'default' | 'none' | 'minimal' | 'low' | 'medium' | 'high'
  extraBody?: Record<string, unknown>
  inputPricePerMillion?: number | null
  outputPricePerMillion?: number | null
  cacheReadPricePerMillion?: number | null
  cacheWritePricePerMillion?: number | null
  pricePerImage?: number | null
  proxyId?: string | null
}

type BackendConversation = {
  avatar?: string
  lastMessage?: ChatPreview | null
  imageDailyLimit?: number | null
  id: string
  botId: string
  serviceName?: string
  channel: string
  platformId: string
  type: 'group' | 'private'
  name: string
  enabled: boolean
  triggerMode: 'mention_only' | 'always' | 'smart'
  contextLimit: number
  systemPrompt: string
  chatProfileId?: string
  botName: string
  updatedAt?: string
  messageCount?: number | string
  memberCount?: number | string
  qqBotState?: Conversation['qqBotState'] | null
  welcomeEnabled?: boolean
  hasFullMessageEvents?: boolean
  knowledgeBaseIds?: string[]
}

type BackendContextMessage = {
  name?: string
  Name?: string
  replyTo?: string
  ReplyTo?: string
  role?: string
  Role?: string
  content?: string
  Content?: string
  parts?: unknown
  Parts?: unknown
}

type BackendAgentRun = {
  contextMessages?: BackendContextMessage[]
  retrievedChunks?: Array<{ content?: string; score?: number; documentId?: string; id?: string }>
}

type BackendMessage = {
  mentionNames?: Record<string, string>
  timeline?: MessageTimeline
  id: string
  question: string
  parts?: unknown
  answer?: string
  answerParts?: unknown
  senderName?: string
  senderId?: string
  senderBlockedIds?: string[] | null
  botId?: string
  conversationId?: string
  conversationType?: string
  eventType?: string
  status: string
  eventAt?: string
  platformMessageId?: string
  conversationName: string
  botName: string
  model?: string
  inputTokens?: number
  outputTokens?: number
  cachedInputTokens?: number
  cacheWriteTokens?: number
  cacheHitRate?: number | null
  estimatedCost?: number | null
  modelLatencyMs?: number
  contextLatencyMs?: number
  retrievalLatencyMs?: number
  deliveryLatencyMs?: number
  latencyMs?: number
  knowledgeHits?: number
  deliveryStatus?: string
  deliveryError?: string
  traceId?: string
  agentRuns?: BackendAgentRun[]
  handoffStatus?: HandoffStatus | null
  ticketNumber?: string | null
  humanRepliedAt?: string | null
  humanRepliedBy?: string | null
  humanReplyContent?: string | null
  humanDeliveryStatus?: MessageRecord['humanDeliveryStatus']
  humanDeliveryError?: string | null
}

function mapBot(item: BackendBot): Bot {
  return {
    id: item.id,
    name: item.name,
    appId: item.appId,
    enabled: item.enabled,
    status: asStatus(item.status, item.enabled),
    callbackPath: `/callbacks/qq/${item.id}`,
    callbackUrl: item.callbackUrl || `/callbacks/qq/${item.id}`,
    lastEventAt: dateText(item.lastEventAt),
    service: item.service || null,
    operatorCount: Number(item.operatorCount || 0),
  }
}

function mapModel(item: BackendModel): ModelProfile {
  return {
    id: item.id,
    name: item.name,
    kind: item.kind,
    provider: item.provider || 'compatible',
    model: item.model,
    baseUrl: item.baseUrl,
    maskedKey: item.hasApiKey ? '••••••••••••' : '未配置',
    status: item.enabled ? 'online' : 'offline',
    latency: 0,
    dimension: item.dimension,
    webSearchMode: item.webSearchMode || 'disabled',
    reasoningEffort: item.reasoningEffort || 'default',
    extraBody: item.extraBody || {},
    inputPricePerMillion: item.inputPricePerMillion ?? null,
    outputPricePerMillion: item.outputPricePerMillion ?? null,
    cacheReadPricePerMillion: item.cacheReadPricePerMillion ?? null,
    cacheWritePricePerMillion: item.cacheWritePricePerMillion ?? null,
    pricePerImage: item.pricePerImage ?? null,
    proxyId: item.proxyId || null,
  }
}

function mapConversation(item: BackendConversation): Conversation {
  return {
    id: item.id,
    botId: item.botId,
    serviceName: item.serviceName || '',
    platformId: item.platformId,
    botName: item.botName,
    name: item.name || item.platformId,
    platform: 'QQ',
    type: item.type === 'private' ? 'c2c' : 'group',
    triggerMode: item.enabled
      ? item.triggerMode === 'always' && item.type === 'group'
        ? 'smart'
        : item.triggerMode
      : 'disabled',
    messageCount: Number(item.messageCount || 0),
    memberCount: Number(item.memberCount || 0),
    qqBotState: item.qqBotState ?? undefined,
    welcomeEnabled: Boolean(item.welcomeEnabled),
    hasFullMessageEvents: Boolean(item.hasFullMessageEvents),
    contextLimit: item.contextLimit,
    knowledgeBaseNames: [],
    knowledgeBaseIds: item.knowledgeBaseIds || [],
    chatProfileId: item.chatProfileId || '',
    systemPrompt: item.systemPrompt,
    lastActiveAt: dateText(item.updatedAt),
    enabled: item.enabled,
    lastMessage: item.lastMessage ? (rememberMentionNames(item.lastMessage.mentionNames), item.lastMessage) : null,
    imageDailyLimit: item.imageDailyLimit ?? null,
    avatar: item.avatar || '',
  }
}

function mapMessage(item: BackendMessage): MessageRecord {
  rememberMentionNames(item.mentionNames)
  const inputTokens = Number(item.inputTokens || 0)
  const outputTokens = Number(item.outputTokens || 0)
  const run = item.agentRuns?.[0]
  const contextMessages = (run?.contextMessages || []).map(message => ({
    name: message.name || message.Name || undefined,
    replyTo: message.replyTo || message.ReplyTo || undefined,
    role: message.role || message.Role || 'user',
    content: message.content || message.Content || '',
    parts: mapMessageParts(message.parts || message.Parts || []),
  }))
  const attachments = mapMessageParts(item.parts || [])
  const answerAttachments = mapMessageParts(item.answerParts || [])
  return {
    mentionNames: item.mentionNames,
    id: item.id,
    time: dateText(item.eventAt),
    botName: item.botName,
    conversationName: item.conversationName,
    botId: item.botId,
    conversationId: item.conversationId,
    conversationType:
      item.conversationType === 'private' ? 'private' : item.conversationType === 'group' ? 'group' : undefined,
    sender: item.senderName || 'QQ用户',
    senderId: item.senderId || undefined,
    senderBlockedIds: item.senderBlockedIds || [],
    question:
      item.question ||
      (attachments.some(p => p.type === 'voice') ? '语音消息' : attachments.length ? '图片消息' : '空消息'),
    answer: item.answer || '',
    eventType: item.eventType || 'QQ_MESSAGE',
    model: item.model || '未调用',
    status: item.handoffStatus ? 'pending' : asStatus(item.status),
    latency: Number(item.timeline?.totalMs ?? item.latencyMs ?? 0),
    tokens: inputTokens + outputTokens,
    inputTokens,
    outputTokens,
    cachedInputTokens: Number(item.cachedInputTokens || 0),
    cacheWriteTokens: Number(item.cacheWriteTokens || 0),
    cacheHitRate: item.cacheHitRate ?? null,
    estimatedCost: item.estimatedCost ?? null,
    knowledgeHits: Number(item.knowledgeHits || 0),
    deliveryStatus:
      item.status === 'merged'
        ? 'merged'
        : item.status === 'skipped' && !item.answer
          ? 'skipped'
          : asStatus(item.deliveryStatus || 'pending'),
    deliveryError: sanitizeServiceError(item.deliveryError),
    contextLatency: Number(item.contextLatencyMs || 0),
    retrievalLatency: Number(item.retrievalLatencyMs || 0),
    modelLatency: Number(item.modelLatencyMs || 0),
    deliveryLatency: Number(item.deliveryLatencyMs || 0),
    timeline: item.timeline,
    traceId: item.traceId || item.id,
    platformMessageId: item.platformMessageId,
    attachments,
    answerAttachments,
    contextMessages,
    retrievedChunks: run?.retrievedChunks || [],
    handoffStatus: item.handoffStatus || null,
    ticketNumber: item.ticketNumber || undefined,
    humanRepliedAt: item.humanRepliedAt ? dateText(item.humanRepliedAt) : undefined,
    humanRepliedBy: item.humanRepliedBy || undefined,
    humanReplyContent: item.humanReplyContent || undefined,
    humanDeliveryStatus: item.humanDeliveryStatus || null,
    humanDeliveryError: sanitizeServiceError(item.humanDeliveryError || undefined),
  }
}

export const authApi = {
  login: (username: string, password: string) =>
    request<{ id: string; username: string }>({ method: 'POST', url: '/auth/login', data: { username, password } }),
  logout: () => request<void>({ method: 'POST', url: '/auth/logout' }, undefined),
  me: () => request<{ id: string; username: string }>({ url: '/auth/me' }),
  changePassword: (currentPassword: string, newPassword: string) =>
    request<{ changed: boolean }>({ method: 'PUT', url: '/auth/password', data: { currentPassword, newPassword } }),
}

export const botsApi = {
  list: () => loadOrMock(async () => (await request<BackendBot[]>({ url: '/bots' })).map(mapBot), mockBots),
  save: async (bot: Partial<Bot>, appSecret = '') =>
    request<{ id: string }>(
      {
        method: bot.id ? 'PUT' : 'POST',
        url: bot.id ? `/bots/${bot.id}` : '/bots',
        data: { name: bot.name, appId: bot.appId, appSecret, enabled: bot.enabled },
      },
      { id: bot.id || `bot-${Date.now()}` },
    ),
  remove: (id: string) => request<{ deleted: boolean }>({ method: 'DELETE', url: `/bots/${id}` }),
  humanOperators: (id: string) => request<HumanOperator[]>({ url: `/bots/${id}/human-operators` }, mockHumanOperators),
  setHumanOperator: (id: string, conversationId: string, enabled: boolean) =>
    request<{ enabled: boolean }>({
      method: 'PUT',
      url: `/bots/${id}/human-operators/${conversationId}`,
      data: { enabled },
    }),
}

export const modelsApi = {
  list: () => loadOrMock(async () => (await request<BackendModel[]>({ url: '/model-profiles' })).map(mapModel), mockModels),
  save: (profile: Partial<ModelProfile>, apiKey = '') =>
    request<{ id: string }>(
      {
        method: profile.id ? 'PUT' : 'POST',
        url: profile.id ? `/model-profiles/${profile.id}` : '/model-profiles',
        data: {
          name: profile.name,
          kind: profile.kind,
          provider: profile.provider || 'compatible',
          baseUrl: profile.baseUrl,
          apiKey,
          model: profile.model,
          dimension: profile.dimension,
          enabled: profile.status !== 'offline',
          isDefault: false,
          webSearchMode: profile.kind === 'chat' ? profile.webSearchMode || 'disabled' : 'disabled',
          reasoningEffort: profile.kind === 'chat' ? profile.reasoningEffort || 'default' : 'default',
          extraBody: profile.kind === 'chat' ? profile.extraBody || {} : {},
          inputPricePerMillion: price(profile.inputPricePerMillion),
          outputPricePerMillion: price(profile.outputPricePerMillion),
          cacheReadPricePerMillion: price(profile.cacheReadPricePerMillion),
          cacheWritePricePerMillion: price(profile.cacheWritePricePerMillion),
          pricePerImage: profile.kind === 'image' ? price(profile.pricePerImage) : null,
          proxyId: profile.proxyId || null,
        },
      },
      { id: profile.id || `model-${Date.now()}` },
    ),
  discover: (input: {
    provider: ModelProviderId
    baseUrl?: string
    apiKey?: string
    profileId?: string
    proxyId?: string
  }) => request<string[]>({ method: 'POST', url: '/model-profiles/discover', data: input, timeout: 30000 }),
  presets: () =>
    request<ModelProviderPreset[]>({ url: '/model-provider-presets' })
      .then(list => (Array.isArray(list) && list.length ? list : modelProviderPresets))
      .catch(() => modelProviderPresets),
  test: (id: string, input: ModelTestInput) => {
    if (input.images?.length || input.mask) {
      const data = new FormData()
      data.set('input', input.input)
      if (input.size) data.set('size', input.size)
      if (input.quality) data.set('quality', input.quality)
      for (const file of input.images || []) data.append('images', file)
      if (input.mask) data.set('mask', input.mask)
      return request<ModelTestResult>({ method: 'POST', url: `/model-profiles/${id}/test`, data, timeout: 610000 })
    }
    return request<ModelTestResult>({ method: 'POST', url: `/model-profiles/${id}/test`, data: input, timeout: 610000 })
  },
}

export const conversationsApi = {
  syncName: (id: string) => request<{ name: string }>({ method: 'POST', url: `/conversations/${id}/name/sync`, timeout: 45000 }),
  remove: (id: string) => request<{ deleted: boolean }>({ method: 'DELETE', url: `/conversations/${id}` }),
  list: () =>
    loadOrMock(async () => (await request<BackendConversation[]>({ url: '/conversations' })).map(mapConversation), mockConversations),
  chat: async (id: string, before?: string | null, limit = 50): Promise<ChatPage> => {
    const page = await request<{ items?: Array<Omit<ChatItem, 'attachments'> & { attachments?: unknown }>; nextBefore?: string | null }>(
      { url: `/conversations/${id}/chat`, params: { before: before || undefined, limit } },
      before ? { items: [], nextBefore: null } : mockChat(id),
    )
    const items = (page.items || []).map(item => {
      rememberMentionNames(item.mentionNames)
      return { ...item, content: item.content || '', attachments: mapChatAttachments(item.attachments) }
    })
    return { items, nextBefore: page.nextBefore ?? null }
  },
  sendText: (id: string, text: string, target?: { reply?: string; reference?: string }) =>
    request<unknown>({
      method: 'POST',
      url: `/conversations/${id}/delivery/send`,
      data: {
        kind: 'text',
        text,
        title: '',
        description: '',
        url: '',
        picture: '',
        keyboard: '',
        reference: target?.reference || '',
        event: '',
        reply: target?.reply || '',
        asset: '',
        seconds: 10,
        privateReply: false,
        wakeup: false,
      },
    }),
  sendImage: (id: string, file: File) => {
    const data = new FormData()
    data.set('kind', '1')
    data.set('direct', 'true')
    data.set('file', file)
    return request<unknown>({ method: 'POST', url: `/conversations/${id}/delivery/upload`, data, timeout: 600000 })
  },
  save: (id: string, data: Partial<Conversation>) =>
    request<{ id: string }>(
      {
        method: 'PUT',
        url: `/conversations/${id}`,
        data: {
          name: data.name,
          enabled: data.triggerMode !== 'disabled',
          triggerMode: data.triggerMode === 'disabled' ? 'mention_only' : data.triggerMode,
          contextLimit: data.contextLimit,
          systemPrompt: data.systemPrompt || '',
          chatProfileId: data.chatProfileId || '',
          knowledgeBaseIds: data.knowledgeBaseIds || [],
          imageDailyLimit: data.imageDailyLimit === undefined ? undefined : data.imageDailyLimit,
        },
      },
      { id },
    ),
}

export const messagesApi = {
  list: (params?: { status?: string; limit?: number }) =>
    loadOrMock(async () => (await request<BackendMessage[]>({ url: '/messages', params })).map(mapMessage), mockMessages),
  detail: (id: string) =>
    loadOrMock(
      async () => mapMessage(await request<BackendMessage>({ url: `/messages/${id}` })),
      mockMessages.find(m => m.id === id) || { ...mockMessages[0], id },
    ),
  remove: (id: string) => request<{ deleted: boolean }>({ method: 'DELETE', url: `/messages/${id}` }),
}

export const systemApi = {
  retryFailed: () => request<{ queued: number }>({ method: 'POST', url: '/system/retry-failed' }, { queued: 0 }),
  dismissFailed: (id?: string) =>
    request<{ dismissed: number }>(
      { method: 'POST', url: id ? `/system/dismiss-failed/${id}` : '/system/dismiss-failed' },
      { dismissed: 0 },
    ),
  costs: (range: CostRange = 'all') =>
    loadOrMock(() => request<CostSummary>({ url: '/system/costs', params: { range } }), mockCosts),
  getSettings: () => request<SystemSettings>({ method: 'GET', url: '/system/settings' }),
  proxies: {
    list: () => request<ModelProxy[]>({ url: '/system/proxies' }, mockProxies),
    save: (proxy: ModelProxyInput) =>
      request<{ id: string }>({
        method: proxy.id ? 'PUT' : 'POST',
        url: proxy.id ? `/system/proxies/${proxy.id}` : '/system/proxies',
        data: {
          name: proxy.name,
          address: proxy.address,
          username: proxy.username,
          password: proxy.password || undefined,
          clearPassword: proxy.clearPassword || undefined,
        },
      }),
    remove: (id: string) => request<{ deleted: boolean }>({ method: 'DELETE', url: `/system/proxies/${id}` }),
    test: (id: string) => request<ProxyTestResult>({ method: 'POST', url: `/system/proxies/${id}/test`, timeout: 15000 }),
  },
  updateSettings: (settings: SystemSettings) =>
    request<SystemSettings>({
      method: 'PUT',
      url: '/system/settings',
      data: {
        publicBaseUrl: settings.publicBaseUrl,
        defaultContextLimit: settings.defaultContextLimit,
        aiRequestTimeoutSeconds: settings.aiRequestTimeoutSeconds,
        messageRetentionDays: settings.messageRetentionDays,
        imageDailyLimitDefault: settings.imageDailyLimitDefault,
      },
    }),
}
