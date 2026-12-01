export const stageLabel: Record<string, string> = {
  stranger: '初识',
  acquaintance: '脸熟',
  familiar: '熟人',
  close_friend: '老铁',
}

export const stageOptions = [
  { value: 'all', label: '全部关系阶段' },
  { value: 'stranger', label: '初识' },
  { value: 'acquaintance', label: '脸熟' },
  { value: 'familiar', label: '熟人' },
  { value: 'close_friend', label: '老铁' },
] as const

export const linkTypeText: Record<string, string> = {
  qq_union_id: '全局 UnionID',
  member_openid: '群成员',
  user_openid: '私聊用户',
}

export const kindText: Record<string, string> = {
  fact: '事实',
  preference: '偏好',
  issue: '问题',
  episode: '共同经历',
  inside_joke: '老梗默契',
  social: '社交关系',
  profile: '资料',
}

export const memorySourceText: Record<string, string> = {
  extracted: '自动',
  reflection: '反思',
  tool: 'AI 记录',
  admin: '手动',
}

export const groupKindText: Record<string, string> = {
  topic: '话题',
  event: '事件',
  vibe: '氛围',
  meme: '群梗',
  incident: '异常动态',
}

export const proactiveKindText: Record<string, string> = {
  event_care: '日程关怀',
  issue_followup: '问题回访',
  milestone: '重要日子',
  group_warmup: '群内暖场',
}

export const proactiveStatusText: Record<string, string> = {
  pending: '待发送',
  sent: '已发送',
  skipped: '已跳过',
  failed: '发送失败',
  cancelled: '已取消',
}
