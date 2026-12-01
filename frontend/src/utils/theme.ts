const THEME_STORAGE_KEY = 'ai-bot-theme'

export function initTheme(): 'dark' {
  if (typeof document !== 'undefined') {
    const root = document.documentElement
    root.dataset.theme = 'dark'
    root.classList.add('dark')
    root.style.colorScheme = 'dark'
  }
  try {
    if (typeof window !== 'undefined' && window.localStorage) {
      window.localStorage.setItem(THEME_STORAGE_KEY, 'dark')
    }
  } catch {
    // 忽略存储写入异常
  }
  return 'dark'
}
