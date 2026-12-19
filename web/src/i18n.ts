/**
 * Code is written in English inside t`...`; Chinese lives in zh.ts, keyed by the English. Values are {0}, {1}.
 * The page sits on the YesNAS site, so it takes YesNAS's language and theme from the same browser storage.
 */
import { ZH } from './zh'

type Prefs = { theme?: string; lang?: string }
const read = (): Prefs => {
  try {
    return JSON.parse(localStorage.getItem('yesnas.ui') ?? '{}') as Prefs
  } catch {
    return {}
  }
}
let prefs: Prefs = read()

export const lang = prefs.lang === 'zh' || prefs.lang === 'en' ? prefs.lang : /^zh\b/i.test(navigator.language) || !navigator.language ? 'zh' : 'en'
export const locale = lang === 'en' ? 'en-US' : 'zh-CN'
document.documentElement.lang = locale

const light = matchMedia('(prefers-color-scheme: light)')
function applyTheme() {
  const v = prefs.theme === 'light' ? 'light' : prefs.theme === 'system' ? (light.matches ? 'light' : 'dark') : 'dark'
  document.documentElement.dataset.theme = v
  document.documentElement.style.colorScheme = v
}
light.addEventListener('change', applyTheme)
applyTheme()

// When the theme is changed in YesNAS, change with it at once: inside YesNAS follow its page, otherwise its saved choice
const host = (() => {
  try {
    return window.parent !== window ? window.parent.document.documentElement : null
  } catch {
    return null // not the same site
  }
})()
if (host) {
  const follow = () => {
    const v = host.dataset.theme
    if (v !== 'light' && v !== 'dark') return
    document.documentElement.dataset.theme = v
    document.documentElement.style.colorScheme = v
  }
  new MutationObserver(follow).observe(host, { attributes: true, attributeFilter: ['data-theme'] })
  follow()
} else {
  window.addEventListener('storage', (e) => {
    if (e.key !== 'yesnas.ui') return
    prefs = read()
    applyTheme()
  })
}

const dict: Record<string, string> = lang === 'zh' ? ZH : {}

function fill(s: string, v: readonly unknown[]) {
  return s.replace(/\{(\d+)\}/g, (m, i: string) => (Number(i) < v.length ? String(v[Number(i)]) : m))
}

/** t`Text ${v}` or t('Text {0}', v); a key may end in @context for a separate translation */
export function t(parts: TemplateStringsArray | string, ...v: unknown[]): string {
  const key = typeof parts === 'string' ? parts : parts.reduce((k, p, i) => (i ? `${k}{${i - 1}}${p}` : p), '')
  return fill(dict[key] ?? key.replace(/@[^@{}]+$/, ''), v)
}
