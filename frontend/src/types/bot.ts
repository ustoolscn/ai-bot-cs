import type { Status } from './common'

export interface BotServiceSummary {
  id: string
  name: string
  instructions?: string
  chatProfileId?: string
  modelName?: string
  liveDataEnabled?: boolean
  liveDataUrl?: string
}

export interface Bot {
  id: string
  name: string
  appId: string
  status: Status
  enabled: boolean
  callbackPath: string
  callbackUrl: string
  lastEventAt: string
  service?: BotServiceSummary | null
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

export interface ModelDecision {
  reply: boolean
  socialOnly: boolean
  needsWebSearch: boolean
}

export type ModelTestResult =
  | {
      kind: 'chat'
      model: string
      content: string
      latencyMs: number
      inputTokens: number
      outputTokens: number
      searched?: boolean
      searchQueries?: string[]
      sources?: ModelSearchSource[]
    }
  | { kind: 'embedding'; model: string; dimensions: number; vectorPreview: number[]; latencyMs: number }
  | { kind: 'image'; model: string; imageUrl?: string; latencyMs: number; endpoint?: string; referenceCount?: number; usedMask?: boolean }
  | { kind: 'decision'; model: string; content: string; decision: ModelDecision; latencyMs: number; inputTokens: number; outputTokens: number }
