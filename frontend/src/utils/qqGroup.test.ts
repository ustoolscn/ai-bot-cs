import { describe, expect, it } from 'vitest'
import { grantText, scopeWarning, smartHint } from './qqGroup'

describe('QQ 群状态', () => {
  const base = { memberOpenId: 'bot', updatedAt: '2026-12-16T00:00:00Z' }
  it('平台已收窄接收范围时覆盖历史消息提示', () => {
    expect(scopeWarning({ hasFullMessageEvents: true, qqBotState: { ...base, recvMsgSetting: 'only_mention' } })).toBe('仅接收 @')
    expect(scopeWarning({ hasFullMessageEvents: true, qqBotState: { ...base, recvMsgSetting: 'mention_and_context' } })).toContain('上下文')
  })
  it('区分允许接收、已有记录与未知状态', () => {
    expect(smartHint({ hasFullMessageEvents: false, qqBotState: { ...base, recvMsgSetting: 'all' } })).toContain('尚未收到全量事件')
    expect(smartHint({ hasFullMessageEvents: true })).toContain('当前范围待确认')
    expect([grantText(), grantText(false), grantText(true)]).toEqual(['未知', '未授权', '已授权'])
  })
})
