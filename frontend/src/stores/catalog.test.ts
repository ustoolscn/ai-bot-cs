import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { useCatalogStore } from './catalog'
import { api } from '@/api'

describe('useCatalogStore', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.restoreAllMocks()
  })

  it('caches and deduplicates concurrent catalog loads until invalidated or forced', async () => {
    const listSpy = vi.spyOn(api.bots, 'list').mockResolvedValue([
      {
        id: 'b1',
        name: '测试机器人',
        appId: '1001',
        status: 'online',
        enabled: true,
        callbackPath: '/callbacks/qq/b1',
        callbackUrl: 'https://example.com/callbacks/qq/b1',
        lastEventAt: '暂无',
      },
    ])

    const store = useCatalogStore()
    const [first, second] = await Promise.all([store.fetchBots(), store.fetchBots()])
    expect(first).toHaveLength(1)
    expect(second).toHaveLength(1)
    expect(listSpy).toHaveBeenCalledTimes(1)

    await store.fetchBots()
    expect(listSpy).toHaveBeenCalledTimes(1)

    store.invalidate('bots')
    await store.fetchBots()
    expect(listSpy).toHaveBeenCalledTimes(2)

    await store.fetchBots(true)
    expect(listSpy).toHaveBeenCalledTimes(3)
  })
})
