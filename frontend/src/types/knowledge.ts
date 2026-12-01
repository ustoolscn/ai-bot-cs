import type { Status } from './common'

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
