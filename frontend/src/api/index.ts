import { authApi, botsApi, conversationsApi, messagesApi, modelsApi, systemApi } from './core'
import { defaultChunkSettings, knowledgeApi, mapDocument } from './knowledge'
import { fetchOverview } from './overview'
import { sanitizeServiceError } from './helpers'

export { defaultChunkSettings, mapDocument, sanitizeServiceError }
export { authApi, botsApi, conversationsApi, fetchOverview, knowledgeApi, messagesApi, modelsApi, systemApi }

export const api = {
  auth: authApi,
  overview: fetchOverview,
  bots: botsApi,
  models: modelsApi,
  conversations: conversationsApi,
  messages: messagesApi,
  knowledge: knowledgeApi,
  system: systemApi,
}
