import { request } from './client'
import { defaultCompanionSettings, type AgentExample, type CompanionSettings, type LiveData, type LiveDataSettings } from './agent'
import { mockLiveData } from '@/mock/agent'

/** 每个机器人的专属 AI 客服设置。null 表示沿用（技能/工具：全部可用；知识库：跟随群绑定）。 */
export interface ServiceSettings {
  stylePrompt: string
  examples: AgentExample[]
  companion?: CompanionSettings
  toolsEnabled: boolean
  maxToolSteps: number
  skillIds: string[] | null
  toolNames: string[] | null
  knowledgeBaseIds: string[] | null
  evaluationEnabled: boolean
  staffMiningEnabled: boolean
  autoPublishStaff: boolean
  autoOverwriteKnowledge?: boolean
  autoPublishMinConfidence: number
  learningKnowledgeBaseId: string
  handoffPauseMinutes: number
  /** 最后一条消息后静默多少秒再回复 */
  replyQuietSeconds: number
  /** 从第一条起最多等多少秒 */
  replyMaxWaitSeconds: number
  liveData: LiveDataSettings
}

export interface BotService {
  id: string
  name: string
  instructions: string
  chatProfileId: string
  /** 生图技能用的模型（模型页里 kind=image 的配置），空表示不能生图 */
  imageProfileId?: string
  simpleProfileId: string
  decisionProfileId: string
  settings: ServiceSettings
}

const mockService: BotService = {
  id: 'svc-demo', name: '客服小Q', instructions: '回答网站接入、价格和分组问题', chatProfileId: '', simpleProfileId: '', decisionProfileId: '',
  settings: {
    stylePrompt: '像熟练的真人客服一样说话，先给结论，一般 1～3 句话。', examples: [], companion: defaultCompanionSettings(), toolsEnabled: true, maxToolSteps: 4, skillIds: null, toolNames: null, knowledgeBaseIds: null,
    evaluationEnabled: true, staffMiningEnabled: true, autoPublishStaff: false, autoOverwriteKnowledge: true, autoPublishMinConfidence: 0.85, learningKnowledgeBaseId: '', handoffPauseMinutes: 30, replyQuietSeconds: 6, replyMaxWaitSeconds: 20,
    liveData: { enabled: true, baseUrl: 'https://example.com', hasAccessToken: false, userId: '', injectSnapshot: true, priceNote: '', statusPageUrl: '' },
  },
}

export interface HandoffHours { enabled: boolean; start: string; end: string }

/** 一个 QQ 机器人对应唯一一个专属 AI 客服。 */
export function botService(botId: string) {
  const base = `/bots/${botId}/service`
  return {
    get: () => request<BotService>({ url: base }, mockService),
    save: (record: BotService, liveDataAccessToken?: string) => request<{ id: string }>({
      url: base,
      method: 'PUT',
      data: liveDataAccessToken === undefined ? record : { ...record, liveDataAccessToken },
    }),
    // 人工服务时间（北京时间，每天同一段，可跨午夜）。时间外不会转人工，机器人会告诉用户人工在线时间。
    handoffHours: () => ({
      get: () => request<HandoffHours>({ url: `${base}/handoff-hours` }, { enabled: false, start: '09:00', end: '18:00' }),
      save: (hours: HandoffHours) => request<HandoffHours>({ method: 'PUT', url: `${base}/handoff-hours`, data: hours }),
    }),
    liveData: () => ({
      get: () => request<LiveData>({ url: `${base}/live-data` }, mockLiveData),
      refresh: () => request<LiveData>({ method: 'POST', url: `${base}/live-data/refresh`, timeout: 45000 }),
    }),
  }
}
