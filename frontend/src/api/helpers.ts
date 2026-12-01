import { ApiError, mockFallbackEnabled } from './client'
import { connection } from '@/utils/connection'
import type { Material, MaterialDraft, MessageAttachment, Status } from '@/types'

export const clone = <T>(value: T): T => structuredClone(value)

// 选填单价：没填就传 null，让后端清空。
export const price = (value?: number | null) =>
  typeof value === 'number' && Number.isFinite(value) ? value : null

export const dateText = (value?: string) =>
  value ? new Date(value).toLocaleString('zh-CN', { hour12: false }) : '暂无'

export const timeText = (value?: string) =>
  value ? new Date(value).toLocaleTimeString('zh-CN', { hour12: false }) : '—'

export const asStatus = (value: string, enabled = true): Status => {
  if (!enabled) return 'offline'
  if (
    ['online', 'success', 'failed', 'processing', 'pending', 'warning', 'offline', 'unindexed', 'skipped', 'merged'].includes(
      value,
    )
  ) {
    return value as Status
  }
  if (value === 'sent' || value === 'completed' || value === 'ready') return 'success'
  if (value === 'expired') return 'warning'
  return 'pending'
}

// 下载类接口出错时响应体也是 Blob，要读出来才能拿到后端的错误说明。
export async function blobError(error: unknown, fallback: string) {
  const response = (error as { response?: { status?: number; data?: unknown } }).response
  if (response?.data instanceof Blob) {
    try {
      const body = JSON.parse(await response.data.text())
      if (body?.error) return new ApiError(body.error.code, body.error.message, response.status)
    } catch {
      /* 不是 JSON */
    }
  }
  const down = !response || [502, 503, 504].includes(response.status || 0)
  return new ApiError(
    down ? 'NETWORK_ERROR' : 'HTTP_ERROR',
    down ? '暂时无法连接到服务' : `${fallback}（HTTP ${response?.status}）`,
    response?.status,
  )
}

export async function loadOrMock<T>(loader: () => Promise<T>, fallback: T): Promise<T> {
  try {
    return await loader()
  } catch (error) {
    if (mockFallbackEnabled && error instanceof ApiError && error.code === 'NETWORK_ERROR') {
      connection.usingMock = true
      return clone(fallback)
    }
    throw error
  }
}

export type BackendMessagePart = {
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
  url?: string
}

export function mapMessageParts(value: unknown): MessageAttachment[] {
  let parts = value
  if (typeof parts === 'string') {
    try {
      parts = JSON.parse(parts)
    } catch {
      return []
    }
  }
  if (!Array.isArray(parts)) return []
  return parts
    .filter(
      (part): part is BackendMessagePart =>
        Boolean(part) && typeof part === 'object' && ['image', 'voice'].includes((part as BackendMessagePart).type),
    )
    .map(part => ({
      type: part.type,
      waveUrl: part.waveUrl,
      transcript: part.transcript,
      text: part.text,
      filename: part.filename,
      contentType: part.contentType,
      sizeBytes: part.sizeBytes,
      width: part.width,
      height: part.height,
      previewUrl: part.previewUrl || part.url,
    }))
}

export function mapChatAttachments(value: unknown): MessageAttachment[] {
  let parts = value
  if (typeof parts === 'string') {
    try {
      parts = JSON.parse(parts)
    } catch {
      return []
    }
  }
  if (!Array.isArray(parts)) return []
  return parts
    .filter(
      (part): part is BackendMessagePart =>
        Boolean(part) &&
        typeof part === 'object' &&
        ['image', 'voice', 'video', 'attachment'].includes((part as BackendMessagePart).type),
    )
    .map(part => ({
      type: part.type,
      waveUrl: part.waveUrl,
      transcript: part.transcript,
      text: part.text,
      filename: part.filename,
      contentType: part.contentType,
      sizeBytes: part.sizeBytes,
      width: part.width,
      height: part.height,
      previewUrl: part.previewUrl || part.url,
    }))
}

export function sanitizeServiceError(value?: string): string | undefined {
  if (!value) return undefined
  if (value.includes("invalid character '<' looking for beginning of value")) {
    return '模型接口曾返回 HTML/非 JSON，可能是 Base URL 路径、网关路由或请求参数不兼容；OpenAI 兼容地址有时需要包含 /v1。请先在向量测试中核对实际 endpoint。'
  }
  return value
    .replace(/\bsk-[A-Za-z0-9_-]{8,}\b/g, '[已隐藏密钥]')
    .replace(/\bBearer\s+[A-Za-z0-9._~-]+/gi, 'Bearer [已隐藏凭证]')
    .replace(/((?:[?&]|\b)(?:api[_-]?key|token|access[_-]?token)=)[^&\s]+/gi, '$1[已隐藏凭证]')
}

/** 素材数量和大小上限，与后端一致 */
export const materialLimits = { max: 9, imageBytes: 5 << 20, videoBytes: 25 << 20, totalBytes: 64 << 20 }
export const uploadTimeout = 180000

/**
 * 带素材的写请求。drafts 不传：不动原有素材（编辑/审核时保留原组）。
 * 传了：按数组顺序提交最终结果；有新文件时用 multipart（files + materials 顺序），否则 JSON。
 */
export function withMaterials<T extends object>(
  data: T,
  drafts?: MaterialDraft[],
): T | FormData | (T & { materials: string[] }) {
  if (!drafts) return data
  const files = drafts.filter(d => d.file).map(d => d.file!)
  let n = 0
  const order = drafts.map(d => (d.existing ? `keep:${d.existing.id}` : `new:${n++}`))
  if (!files.length) return { ...data, materials: order }
  const form = new FormData()
  for (const [key, value] of Object.entries(data)) {
    if (value === undefined || value === null) continue
    if (Array.isArray(value)) value.forEach(v => form.append(key, String(v)))
    else form.set(key, String(value))
  }
  files.forEach(f => form.append('files', f))
  form.set('materials', JSON.stringify(order))
  return form
}

/** 把已保存的素材转成编辑草稿 */
export function draftsOf(materials?: Material[] | null): MaterialDraft[] {
  return (materials || []).map(m => ({ key: m.id, existing: m }))
}

export function formatTime(value?: string) {
  if (!value) return '—'
  const d = new Date(value)
  if (Number.isNaN(d.getTime())) return value
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

export const sourceText: Record<string, string> = {
  manual: '手动',
  staff: '官方客服',
  feedback: '管理员纠错',
  gap: '缺口补答',
  announcement: '网站公告',
  mined: '挖掘',
}

export const ratingText: Record<string, string> = {
  good: '好',
  bad: '差',
  too_long: '太长',
  stiff: '生硬',
  wrong: '错误',
  helpful: '有帮助',
  unhelpful: '没帮上',
}

export const feedbackSourceText: Record<string, string> = {
  admin: '管理员',
  user_implicit: '用户隐式',
  evaluator: '质检',
  staff: '客服',
}
