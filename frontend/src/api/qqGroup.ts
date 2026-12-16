import type { QQAnnouncementPage, QQBotState } from '@/types'
import { request } from './client'

const base = (id: string) => '/conversations/' + id + '/qq/'
export const qqGroup = {
  refresh: (id: string) => request<QQBotState>({ url: base(id) + 'state' }),
  welcome: (id: string, enabled: boolean) => request<{ enabled: boolean }>({ url: base(id) + 'welcome', method: 'POST', data: { enabled } }),
  announcements: (id: string, cursor = '') => request<QQAnnouncementPage>({ url: base(id) + 'announcements', params: { cursor } }),
}
