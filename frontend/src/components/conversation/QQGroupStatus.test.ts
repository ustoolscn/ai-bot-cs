import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import { mockConversations } from '@/mock/data'
import { qqGroup } from '@/api/qqGroup'
import QQGroupStatus from './QQGroupStatus.vue'
import QQGroupAnnouncements from './QQGroupAnnouncements.vue'

vi.mock('@/api/qqGroup', () => ({ qqGroup: { welcome: vi.fn(), refresh: vi.fn(), announcements: vi.fn() } }))
vi.mock('element-plus', () => ({ ElMessage: { error: vi.fn(), success: vi.fn() } }))

const global = { stubs: {
  ElButton: { template: '<button><slot /></button>' },
  ElSwitch: { template: '<input type="checkbox" @change="$emit(\'change\', true)" />', emits: ['change'] },
} }

describe('QQ 群管理', () => {
  it('按群保存欢迎，状态查询失败仍展示事件中的权限', async () => {
    vi.mocked(qqGroup.welcome).mockResolvedValue({ enabled: true })
    vi.mocked(qqGroup.refresh).mockRejectedValue(new Error('接口未获白名单'))
    const conversation = { ...mockConversations[0]!, id: 'room', enabled: true, qqBotState: {
      memberOpenId: 'bot', updatedAt: '2026-12-16T08:00:00Z', allowProactiveMsg: false, adminPermissions: { remove_member: false },
    } }
    const wrapper = mount(QQGroupStatus, { props: { conversation }, global })
    expect(qqGroup.refresh).not.toHaveBeenCalled()
    await wrapper.get('input').trigger('change')
    await flushPromises()
    expect(qqGroup.welcome).toHaveBeenCalledWith('room', true)
    expect(wrapper.emitted('updated')).toHaveLength(1)
    await wrapper.get('button').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('接口未获白名单')
    expect(wrapper.text()).toContain('欢迎暂停')
    expect(wrapper.text()).toContain('移除成员未授权')
    expect(wrapper.text()).toContain('撤回他人消息未知')
  })

  it('点击才读取公告，翻页保留须知，正文只渲染为文本', async () => {
    const item = { content: '<b>测试</b>', pinned: false, publisherName: '群主', publisherOpenId: 'owner', images: [], readCount: 2, publishedAt: '2026-12-01T00:00:00Z' }
    vi.mocked(qqGroup.announcements)
      .mockResolvedValueOnce({ items: [{ ...item, type: 'instruction' }], nextCursor: 'a+b' })
      .mockResolvedValueOnce({ items: [{ ...item, content: '第二页', type: 'announcement' }], nextCursor: '' })
    const wrapper = mount(QQGroupAnnouncements, { props: { conversationId: 'room' }, global })
    expect(qqGroup.announcements).not.toHaveBeenCalled()
    await wrapper.get('button').trigger('click')
    await flushPromises()
    expect(wrapper.find('b').exists()).toBe(false)
    await wrapper.findAll('button')[1]!.trigger('click')
    await flushPromises()
    expect(qqGroup.announcements).toHaveBeenLastCalledWith('room', 'a+b')
    expect(wrapper.findAll('article')).toHaveLength(2)
    expect(wrapper.text()).toContain('第二页')
    expect(wrapper.text()).not.toContain('加载更多公告')
  })
})
