import { request } from './client'
import {
  draftsOf,
  feedbackSourceText,
  formatTime,
  materialLimits,
  ratingText,
  sourceText,
  uploadTimeout,
  withMaterials,
} from './helpers'
import * as mock from '@/mock/agent'
import { mockMemories } from '@/mock/data'
import type {
  AgentSettings,
  BlockedUser,
  BuiltinTool,
  Candidate,
  CompanionSettings,
  CustomTool,
  Entry,
  EvalCase,
  EvalResult,
  EvalRun,
  Feedback,
  Gap,
  GroupMemoryItem,
  Handoff,
  LearningStats,
  MaterialDraft,
  Member,
  Memory,
  MessageAgentDetail,
  ProactiveTrigger,
  Skill,
  StaffLearning,
  SubjectSummary,
} from '@/types/agent'

export * from '@/types/agent'
export { draftsOf, feedbackSourceText, formatTime, materialLimits, ratingText, sourceText }

export function defaultCompanionSettings(): CompanionSettings {
  return {
    enabled: true,
    backstory: '',
    personalityTraits: ['真诚', '幽默', '懂行', '不端着'],
    catchphrases: [],
    humorLevel: 45,
    warmthLevel: 70,
    emojiPolicy: 'natural',
    circadianAware: true,
    realTimeEmotion: true,
    groupChimeIn: 'moderate',
    chimeInCooldownMinutes: 8,
    quietHoursStart: '01:00',
    quietHoursEnd: '08:00',
    reflectionIntervalTurns: 6,
    proactiveEnabled: true,
    proactiveDailyBudget: 1,
    typingIndicator: false,
    dynamicTypingDelay: true,
  }
}

export const agentApi = {
  settings: {
    get: () => request<AgentSettings>({ url: '/agent/settings' }, mock.mockAgentSettings),
    save: (settings: AgentSettings, accessToken?: string) =>
      request<AgentSettings>({
        method: 'PUT',
        url: '/agent/settings',
        data: accessToken === undefined ? settings : { ...settings, liveDataAccessToken: accessToken },
      }),
  },
  skills: {
    list: () => request<Skill[]>({ url: '/skills' }, mock.mockSkills),
    save: (skill: Skill) =>
      request<{ saved: boolean }>({ method: skill.id ? 'PUT' : 'POST', url: skill.id ? `/skills/${skill.id}` : '/skills', data: skill }),
    remove: (id: string) => request<{ deleted: boolean }>({ method: 'DELETE', url: `/skills/${id}` }),
  },
  tools: {
    list: () => request<{ builtin: BuiltinTool[]; custom: CustomTool[] }>({ url: '/tools' }, mock.mockTools),
    save: (tool: CustomTool, headers: Record<string, string> | null) =>
      request<{ saved: boolean }>({
        method: tool.id ? 'PUT' : 'POST',
        url: tool.id ? `/tools/${tool.id}` : '/tools',
        data: { ...tool, headers: headers || {}, keepHeaders: headers === null },
      }),
    remove: (id: string) => request<{ deleted: boolean }>({ method: 'DELETE', url: `/tools/${id}` }),
    test: (id: string, args: Record<string, unknown>) =>
      request<{ result: string }>({ method: 'POST', url: `/tools/${id}/test`, data: { arguments: args }, timeout: 40000 }),
  },
  learning: {
    stats: () => request<LearningStats>({ url: '/learning/stats' }, mock.mockLearningStats),
    candidates: (status = 'pending', conversationId?: string) =>
      request<Candidate[]>(
        { url: '/knowledge/candidates', params: { status, conversationId: conversationId || undefined } },
        mock.mockCandidates,
      ),
    approve: (
      id: string,
      data: {
        knowledgeBaseId: string
        question: string
        aliases: string[]
        answer: string
        note?: string
        targetEntryId?: string
        mergeAction?: 'create' | 'update'
      },
      materials?: MaterialDraft[],
    ) =>
      request<{ entryId: string }>({
        method: 'POST',
        url: `/knowledge/candidates/${id}/approve`,
        data: withMaterials(data, materials),
        timeout: uploadTimeout,
      }),
    reject: (id: string, note: string) =>
      request<{ rejected: boolean }>({ method: 'POST', url: `/knowledge/candidates/${id}/reject`, data: { note } }),
    entries: (params: { knowledgeBaseId?: string; status?: string; q?: string }) =>
      request<Entry[]>({ url: '/knowledge/entries', params }, mock.mockEntries),
    createEntry: (
      data: { knowledgeBaseId: string; question: string; aliases: string[]; answer: string },
      materials?: MaterialDraft[],
    ) =>
      request<{ id: string }>({
        method: 'POST',
        url: '/knowledge/entries',
        data: withMaterials(data, materials?.length ? materials : undefined),
        timeout: uploadTimeout,
      }),
    updateEntry: (
      id: string,
      data: { question: string; aliases: string[]; answer: string; status: string },
      materials?: MaterialDraft[],
    ) =>
      request<{ updated: boolean }>({
        method: 'PUT',
        url: `/knowledge/entries/${id}`,
        data: withMaterials(data, materials),
        timeout: uploadTimeout,
      }),
    deleteEntry: (id: string) => request<{ deleted: boolean }>({ method: 'DELETE', url: `/knowledge/entries/${id}` }),
    gaps: (status = 'open', knowledgeBaseId = '') =>
      request<Gap[]>(
        { url: '/knowledge/gaps', params: { status, ...(knowledgeBaseId ? { knowledgeBaseId } : {}) } },
        mock.mockGaps,
      ),
    answerGap: (
      id: string,
      data: { knowledgeBaseId: string; question: string; answer: string; aliases: string[] },
      materials?: MaterialDraft[],
    ) =>
      request<{ entryId: string }>({
        method: 'POST',
        url: `/knowledge/gaps/${id}/answer`,
        data: withMaterials(data, materials?.length ? materials : undefined),
        timeout: uploadTimeout,
      }),
    ignoreGap: (id: string) => request<{ ignored: boolean }>({ method: 'POST', url: `/knowledge/gaps/${id}/ignore` }),
    feedback: (rating = '', knowledgeBaseId = '') =>
      request<Feedback[]>(
        { url: '/feedback', params: { rating, ...(knowledgeBaseId ? { knowledgeBaseId } : {}) } },
        mock.mockFeedback,
      ),
    markFeedbackRead: (target: { ids: string[] } | { all: true }) =>
      request<{ updated: number }>({ method: 'POST', url: '/feedback/read', data: target }, { updated: 0 }),
  },
  memories: {
    list: (params: { subjectId?: string; userId?: string; botId?: string; conversationId?: string; q?: string }) =>
      request<Memory[]>({ url: '/memories', params }, mockMemories),
    update: (
      id: string,
      data: { content: string; kind: string; pinned: boolean; importance?: number; emotionTag?: string; resolved?: boolean },
    ) => request<{ updated: boolean }>({ method: 'PUT', url: `/memories/${id}`, data }),
    remove: (id: string) => request<{ deleted: boolean }>({ method: 'DELETE', url: `/memories/${id}` }),
  },
  subjects: {
    list: (params: { q?: string; stage?: string; botId?: string } = {}) =>
      request<SubjectSummary[]>({ url: '/subjects', params }, mock.mockSubjects),
    update: (id: string, data: { displayName?: string; profileContent?: string; nicknames?: string[] }) =>
      request<{ updated: boolean }>({ method: 'PUT', url: `/subjects/${id}`, data }),
    remove: (id: string, mode?: 'clear_profile') =>
      request<{ deleted?: boolean; cleared?: boolean }>({
        method: 'DELETE',
        url: `/subjects/${id}`,
        params: mode ? { mode } : undefined,
      }),
    merge: (primaryId: string, secondaryId: string) =>
      request<{ merged: boolean; subjectId: string }>({
        method: 'POST',
        url: '/subjects/merge',
        data: { primaryId, secondaryId },
      }),
    unlink: (id: string, linkId: string) =>
      request<{ unlinked: boolean; newSubjectId: string }>({
        method: 'POST',
        url: `/subjects/${id}/unlink`,
        data: { linkId },
      }),
    reflect: (id: string) => request<{ reflected: boolean }>({ method: 'POST', url: `/subjects/${id}/reflect` }),
  },
  groupMemories: {
    list: (conversationId: string) =>
      request<{ groupVibe: string; lastDigestAt?: string; items: GroupMemoryItem[] }>(
        { url: `/conversations/${conversationId}/group-memories` },
        mock.mockGroupMemories,
      ),
    digest: (conversationId: string) =>
      request<{ digested: boolean }>({ method: 'POST', url: `/conversations/${conversationId}/group-memories/digest` }),
    remove: (id: string) => request<{ deleted: boolean }>({ method: 'DELETE', url: `/group-memories/${id}` }),
  },
  proactive: {
    list: (status = 'all') =>
      request<ProactiveTrigger[]>({ url: '/proactive-triggers', params: { status } }, mock.mockProactiveTriggers),
    cancel: (id: string) => request<{ cancelled: boolean }>({ method: 'DELETE', url: `/proactive-triggers/${id}` }),
  },
  handoffs: {
    list: (status = 'active') =>
      request<Handoff[]>(
        { url: '/handoffs', params: { status } },
        status === 'active' || status === 'all' ? mock.mockHandoffs : [],
      ),
    claim: (id: string) => request<{ status: string }>({ method: 'POST', url: `/handoffs/${id}/claim` }),
    resolve: (id: string) => request<{ status: string; resolved: boolean }>({ method: 'POST', url: `/handoffs/${id}/resolve` }),
  },
  messages: {
    detail: (id: string) =>
      request<MessageAgentDetail>({ url: `/messages/${id}` }, { ...mock.mockMessageAgentDetail, id }),
    reply: (id: string, text: string, learn: boolean, materials?: MaterialDraft[]) =>
      request<{ id: string; messageIds?: string[] }>({
        method: 'POST',
        url: `/messages/${id}/reply`,
        data: withMaterials({ text, learn }, materials?.length ? materials : undefined),
        timeout: uploadTimeout,
      }),
    feedback: (
      id: string,
      data: { rating: string; comment?: string; correctedAnswer?: string; publish?: boolean; knowledgeBaseId?: string; question?: string },
      materials?: MaterialDraft[],
    ) =>
      request<{ saved: boolean; entryId?: string; candidateId?: string }>({
        method: 'POST',
        url: `/messages/${id}/feedback`,
        data: withMaterials(data, materials?.length ? materials : undefined),
        timeout: uploadTimeout,
      }),
  },
  members: {
    sync: (id: string, refresh: boolean) =>
      request<{ syncedAt: string }>({ url: `/conversations/${id}/members/sync`, method: 'POST', params: { refresh }, timeout: 600000 }),
    list: (conversationId: string) => request<Member[]>({ url: `/conversations/${conversationId}/members` }),
    setStaff: (conversationId: string, userId: string, isStaff: boolean) =>
      request<{ updated: boolean }>({
        method: 'PUT',
        url: `/conversations/${conversationId}/members/${encodeURIComponent(userId)}`,
        data: { isStaff },
      }),
    staffLearning: (conversationId: string) =>
      request<StaffLearning>({ url: `/conversations/${conversationId}/staff-learning` }),
    startStaffLearning: (conversationId: string) =>
      request<{ jobId: string; source: string; maxMessages: number }>({
        method: 'POST',
        url: `/conversations/${conversationId}/staff-learning`,
        data: {},
      }),
    applyStaffLearning: (conversationId: string) =>
      request<{ applied: boolean; targetKind: string; targetServiceId?: string; targetName: string; absorbedStyle: string }>({
        method: 'POST',
        url: `/conversations/${conversationId}/staff-learning/apply`,
        data: {},
      }),
  },
  blacklist: {
    list: (params: { botId?: string; conversationId?: string } = {}) =>
      request<BlockedUser[]>({ url: '/blocked-users', params }),
    add: (data: { botId: string; conversationId?: string; userId: string; reason?: string; autoKick?: boolean }) =>
      request<{ id: string; autoKick: boolean; identityType: string }>({ method: 'POST', url: '/blocked-users', data }),
    remove: (id: string) => request<{ deleted: boolean }>({ method: 'DELETE', url: `/blocked-users/${id}` }),
  },
  eval: {
    cases: () => request<EvalCase[]>({ url: '/eval/cases' }, mock.mockEvalCases),
    saveCase: (c: EvalCase) =>
      request<{ saved: boolean }>({ method: c.id ? 'PUT' : 'POST', url: c.id ? `/eval/cases/${c.id}` : '/eval/cases', data: c }),
    removeCase: (id: string) => request<{ deleted: boolean }>({ method: 'DELETE', url: `/eval/cases/${id}` }),
    fromEntries: () => request<{ created: number }>({ method: 'POST', url: '/eval/cases/from-entries' }),
    runs: () => request<EvalRun[]>({ url: '/eval/runs' }, mock.mockEvalRuns),
    createRun: (data: { name?: string; chatProfileId?: string; knowledgeBaseIds: string[] }) =>
      request<{ id: string }>({ method: 'POST', url: '/eval/runs', data }),
    results: (id: string) => request<EvalResult[]>({ url: `/eval/runs/${id}/results` }),
  },
}
