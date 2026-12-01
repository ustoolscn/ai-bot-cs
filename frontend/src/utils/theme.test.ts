import { beforeEach, describe, expect, it } from 'vitest'
import { initTheme } from './theme'

describe('theme engine', () => {
  beforeEach(() => {
    window.localStorage.clear()
    document.documentElement.className = ''
    delete document.documentElement.dataset.theme
  })

  it('locks to dark sci-fi theme when localStorage is empty', () => {
    expect(initTheme()).toBe('dark')
    expect(document.documentElement.dataset.theme).toBe('dark')
    expect(document.documentElement.classList.contains('dark')).toBe(true)
    expect(window.localStorage.getItem('ai-bot-theme')).toBe('dark')
  })

  it('overrides legacy light storage and enforces dark sci-fi mode', () => {
    window.localStorage.setItem('ai-bot-theme', 'light')
    expect(initTheme()).toBe('dark')
    expect(document.documentElement.dataset.theme).toBe('dark')
    expect(document.documentElement.classList.contains('dark')).toBe(true)
    expect(window.localStorage.getItem('ai-bot-theme')).toBe('dark')
  })
})
