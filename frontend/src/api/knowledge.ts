import client, { request } from './client'
import { asStatus, blobError, dateText, loadOrMock, sanitizeServiceError } from './helpers'
import { mockKnowledgeBases } from '@/mock/data'
import type {
  ChunkPreviewResponse,
  KnowledgeBase,
  KnowledgeChunkSettings,
  KnowledgeDocument,
  KnowledgeDocumentChunk,
  KnowledgeMapData,
  KnowledgeSearchHit,
} from '@/types'

type BackendKnowledgeBase = {
  id: string
  name: string
  description: string
  embeddingProfileId?: string
  embeddingModel: string
  chunkSettings?: KnowledgeChunkSettings
  documentCount: number | string
  entryCount?: number | string
  chunkCount: number | string
  createdAt?: string
}

type BackendKnowledgeDocument = {
  id: string
  name: string
  status: string
  sizeBytes: number
  chunkCount?: number | string
  imageCount?: number | string
  lastError?: string
  createdAt?: string
  updatedAt?: string
}

type BackendKnowledgeDetail = BackendKnowledgeBase & {
  documents: BackendKnowledgeDocument[]
  boundConversations?: Array<{ id: string; name: string }>
  boundAgents?: Array<{ id: string; name: string }>
}

export const defaultChunkSettings = (): KnowledgeChunkSettings => ({
  mode: 'smart',
  chunkSize: 600,
  chunkOverlap: 80,
  parentSize: 1200,
  childSize: 240,
  childOverlap: 30,
  semanticThreshold: 85,
  separators: ['\n\n', '\n'],
  prependTitle: true,
  cleanWhitespace: true,
  contextualEnrich: false,
  contextualProfileId: '',
})

export function mapDocument(item: BackendKnowledgeDocument): KnowledgeDocument {
  return {
    id: item.id,
    name: item.name,
    type: (item.name.split('.').pop() || 'TXT').toUpperCase().replace('JPEG', 'JPG'),
    size: `${Math.max(1, Math.round(item.sizeBytes / 1024))} KB`,
    chunks: Number(item.chunkCount || 0),
    images: Number(item.imageCount || 0),
    status: asStatus(item.status),
    updatedAt: dateText(item.updatedAt || item.createdAt),
    lastError: sanitizeServiceError(item.lastError),
  }
}

function mapKnowledgeBase(item: BackendKnowledgeBase, documents: BackendKnowledgeDocument[] = []): KnowledgeBase {
  const documentCount = Number(item.documentCount ?? documents.length)
  const chunkCount = Number(
    item.chunkCount ?? documents.reduce((total, document) => total + Number(document.chunkCount || 0), 0),
  )
  const ready = documents.filter(document => document.status === 'ready').length
  const progress = documents.length ? Math.round((ready / documents.length) * 100) : chunkCount > 0 ? 100 : 0
  const hasFailure = documents.some(document => document.status === 'failed')
  return {
    id: item.id,
    name: item.name,
    description: item.description,
    scope: 'global',
    documents: documentCount,
    entries: Number(item.entryCount || 0),
    chunks: chunkCount,
    progress,
    status: hasFailure
      ? 'failed'
      : progress === 100
        ? 'success'
        : documents.some(document => document.status === 'processing')
          ? 'processing'
          : 'pending',
    model: item.embeddingModel,
    embeddingProfileId: item.embeddingProfileId || '',
    chunkSettings: item.chunkSettings ? { ...defaultChunkSettings(), ...item.chunkSettings } : defaultChunkSettings(),
    updatedAt: dateText(item.createdAt),
    documentList: documents.map(mapDocument),
  }
}

export const knowledgeApi = {
  list: () =>
    loadOrMock(async () => (await request<BackendKnowledgeBase[]>({ url: '/knowledge-bases' })).map(item => mapKnowledgeBase(item)), mockKnowledgeBases),
  get: async (id: string) => {
    const detail = await request<BackendKnowledgeDetail>({ url: `/knowledge-bases/${id}` })
    return {
      ...mapKnowledgeBase(detail, detail.documents || []),
      boundConversations: detail.boundConversations || [],
      boundAgents: detail.boundAgents || [],
    }
  },
  create: (name: string, description: string, embeddingProfileId: string, chunkSettings?: KnowledgeChunkSettings) =>
    request<{ id: string }>(
      {
        method: 'POST',
        url: '/knowledge-bases',
        data: { name, description, embeddingProfileId, ...(chunkSettings ? { chunkSettings } : {}) },
      },
      { id: `kb-${Date.now()}` },
    ),
  upload: (id: string, file: File) => {
    const data = new FormData()
    data.append('file', file)
    return request<{ id: string; status: string }>(
      { method: 'POST', url: `/knowledge-bases/${id}/documents`, data },
      { id: `doc-${Date.now()}`, status: 'pending' },
    )
  },
  retryDocument: (id: string, documentId: string) =>
    request<{ queued: boolean }>({ method: 'POST', url: `/knowledge-bases/${id}/documents/${documentId}/retry` }, { queued: true }),
  remove: (id: string) => request<{ deleted: boolean }>({ method: 'DELETE', url: `/knowledge-bases/${id}` }, { deleted: true }),
  deleteDocument: (id: string, documentId: string) =>
    request<{ deleted: boolean }>({ method: 'DELETE', url: `/knowledge-bases/${id}/documents/${documentId}` }, { deleted: true }),
  deleteDocumentIndex: (id: string, documentId: string) =>
    request<{ deleted: boolean }>({ method: 'DELETE', url: `/knowledge-bases/${id}/documents/${documentId}/index` }, { deleted: true }),
  changeModel: (id: string, embeddingProfileId: string) =>
    request<{ changed: boolean }>({ method: 'PUT', url: `/knowledge-bases/${id}/embedding-profile`, data: { embeddingProfileId } }),
  exportArchive: async (id: string) => {
    try {
      const response = await client.get<Blob>(`/knowledge-bases/${id}/export`, {
        responseType: 'blob',
        timeout: 30 * 60 * 1000,
      })
      const name = /filename\*?=(?:UTF-8'')?"?([^";]+)"?/i.exec(String(response.headers['content-disposition'] || ''))?.[1]
      return { blob: response.data, filename: name ? decodeURIComponent(name) : `knowledge-${id}.zip` }
    } catch (error) {
      throw await blobError(error, '导出失败')
    }
  },
  importArchive: async (
    file: File,
    embeddingProfileId: string,
    name: string,
    onProgress?: (ratio: number) => void,
  ) => {
    const data = new FormData()
    data.append('file', file)
    data.append('embeddingProfileId', embeddingProfileId)
    if (name.trim()) data.append('name', name.trim())
    return request<{ id: string; name: string; documentCount: number; entryCount: number }>({
      method: 'POST',
      url: '/knowledge-bases/import',
      data,
      timeout: 60 * 60 * 1000,
      onUploadProgress: e => onProgress?.(e.total ? e.loaded / e.total : 0),
    })
  },
  map: (id: string) => request<KnowledgeMapData>({ url: `/knowledge-bases/${id}/map` }),
  documentChunks: (id: string, documentId: string) =>
    request<KnowledgeDocumentChunk[]>({ url: `/knowledge-bases/${id}/documents/${documentId}/chunks` }),
  updateChunkSettings: (id: string, chunkSettings: KnowledgeChunkSettings, reindex = false) =>
    request<{ chunkSettings: KnowledgeChunkSettings; requeuedDocuments: number }>({
      method: 'PUT',
      url: `/knowledge-bases/${id}/chunk-settings`,
      data: { chunkSettings, reindex },
    }),
  previewChunks: (
    id: string,
    payload: {
      documentId?: string
      sampleText?: string
      fileName?: string
      file?: File
      chunkSettings?: KnowledgeChunkSettings
      runAI?: boolean
    },
  ) => {
    if (payload.file) {
      const data = new FormData()
      data.append('file', payload.file)
      if (payload.chunkSettings) data.append('chunkSettings', JSON.stringify(payload.chunkSettings))
      if (payload.runAI) data.append('runAI', 'true')
      return request<ChunkPreviewResponse>({
        method: 'POST',
        url: `/knowledge-bases/${id}/preview-chunks`,
        data,
        timeout: 120000,
      })
    }
    return request<ChunkPreviewResponse>({
      method: 'POST',
      url: `/knowledge-bases/${id}/preview-chunks`,
      data: payload,
      timeout: 120000,
    })
  },
  createChunk: (id: string, documentId: string, data: { content: string; heading?: string; parentContent?: string }) =>
    request<KnowledgeDocumentChunk>({ method: 'POST', url: `/knowledge-bases/${id}/documents/${documentId}/chunks`, data }),
  updateChunk: (
    id: string,
    documentId: string,
    chunkId: string,
    data: { content: string; heading?: string; parentContent?: string },
  ) =>
    request<KnowledgeDocumentChunk>({
      method: 'PUT',
      url: `/knowledge-bases/${id}/documents/${documentId}/chunks/${chunkId}`,
      data,
    }),
  deleteChunk: (id: string, documentId: string, chunkId: string) =>
    request<{ deleted: boolean }>({ method: 'DELETE', url: `/knowledge-bases/${id}/documents/${documentId}/chunks/${chunkId}` }),
  test: (id: string, query: string) =>
    loadOrMock(
      () => request<KnowledgeSearchHit[]>({ method: 'POST', url: `/knowledge-bases/${id}/search`, data: { query, limit: 8 } }),
      [{ content: '命中知识片段：机器人通过统一消息入口接收 QQ Webhook 事件。', score: 0.92 }],
    ),
}
