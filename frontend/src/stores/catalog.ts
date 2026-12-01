import { defineStore } from 'pinia'
import { ref } from 'vue'
import { api } from '@/api'
import type { Bot, Conversation, KnowledgeBase, ModelProfile } from '@/types'

/**
 * 跨页面共享的基础目录缓存（机器人、模型、知识库、会话），
 * 避免多页面切换时各自重复请求并统一并发去重。
 */
export const useCatalogStore = defineStore('catalog', () => {
  const bots = ref<Bot[]>([])
  const models = ref<ModelProfile[]>([])
  const knowledgeBases = ref<KnowledgeBase[]>([])
  const conversations = ref<Conversation[]>([])

  const loaded = ref({
    bots: false,
    models: false,
    knowledgeBases: false,
    conversations: false,
  })

  const inflight: Partial<Record<'bots' | 'models' | 'knowledgeBases' | 'conversations', Promise<unknown>>> = {}

  async function loadResource<K extends keyof typeof loaded.value, T>(
    key: K,
    fetcher: () => Promise<T>,
    target: { value: T },
    force = false,
  ): Promise<T> {
    if (!force && loaded.value[key]) return target.value
    if (!force && inflight[key]) return inflight[key] as Promise<T>
    const task = fetcher()
      .then(result => {
        target.value = result
        loaded.value[key] = true
        return result
      })
      .finally(() => {
        delete inflight[key]
      })
    inflight[key] = task
    return task
  }

  const fetchBots = (force = false) => loadResource('bots', () => api.bots.list(), bots, force)
  const fetchModels = (force = false) => loadResource('models', () => api.models.list(), models, force)
  const fetchKnowledgeBases = (force = false) =>
    loadResource('knowledgeBases', () => api.knowledge.list(), knowledgeBases, force)
  const fetchConversations = (force = false) =>
    loadResource('conversations', () => api.conversations.list(), conversations, force)

  function invalidate(key?: keyof typeof loaded.value) {
    if (key) {
      loaded.value[key] = false
      return
    }
    loaded.value.bots = false
    loaded.value.models = false
    loaded.value.knowledgeBases = false
    loaded.value.conversations = false
  }

  return {
    bots,
    models,
    knowledgeBases,
    conversations,
    loaded,
    fetchBots,
    fetchModels,
    fetchKnowledgeBases,
    fetchConversations,
    invalidate,
  }
})
