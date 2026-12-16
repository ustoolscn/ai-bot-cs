import type { Conversation } from '@/types'

export const scopeNames = { all: '全部消息', only_mention: '仅接收 @', mention_and_context: '@ 和相关上下文' }
type Reception = Pick<Conversation, 'qqBotState' | 'hasFullMessageEvents'>

export function scopeWarning(c: Reception) {
  const scope = c.qqBotState?.recvMsgSetting
  if (scope && scope !== 'all') return scopeNames[scope]
  return c.hasFullMessageEvents ? '' : '尚未收到全量消息'
}

export function smartHint(c: Reception) {
  const scope = c.qqBotState?.recvMsgSetting
  if (scope && scope !== 'all') return 'QQ 当前设置为“' + scopeNames[scope] + '”。如需判断所有群消息，请让群主允许接收全部消息。'
  if (!c.hasFullMessageEvents) return (scope === 'all' ? 'QQ 已允许接收全部消息。' : '请确认群主已允许接收全部消息。') + '尚未收到全量事件，请检查开放平台的群聊全量消息订阅。'
  return (scope ? '' : '曾收到全量消息，当前范围待确认。') + '判断模型会决定是否回复收到的群消息。'
}

export function grantText(value?: boolean) {
  return value == null ? '未知' : value ? '已授权' : '未授权'
}
