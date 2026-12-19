/**
 * Talking to YesNAS when the page sits in its frame (see YesNAS web/src/pages/WebApp.tsx): YesNAS says how tall its
 * see-through navigation is (app:inset), and lets the app use its own folder picker, questions and messages.
 * Opened on its own, the page uses its own dialogs instead.
 */
export const embedded = window.parent !== window

export const send = (m: Record<string, unknown>) => window.parent.postMessage(m, location.origin)
let seq = 0
const waiting = new Map<string, (m: Record<string, unknown>) => void>()

// Safari sometimes gives the frame's own window as the source of YesNAS's messages, so both count; the origin is checked
const fromHost = (e: MessageEvent) => e.origin === location.origin && (e.source === window.parent || e.source === window)

// the last height, so the page doesn't jump while it waits for YesNAS's answer
const INSET = 'downloads.inset'
const setInset = (px: number) => document.documentElement.style.setProperty('--inset', `${px}px`)
if (embedded) {
  document.documentElement.classList.add('embedded')
  setInset(Number(localStorage.getItem(INSET)) || 0)
}

window.addEventListener('message', (e: MessageEvent) => {
  if (!fromHost(e)) return
  const m = e.data as Record<string, unknown> | null
  if (m?.type === 'app:inset' && typeof m.top === 'number') {
    setInset(m.top)
    localStorage.setItem(INSET, String(Math.round(m.top)))
  }
  if ((m?.type === 'app:folder-picked' || m?.type === 'app:confirmed' || m?.type === 'app:files-picked') && typeof m.id === 'string') {
    waiting.get(m.id)?.(m)
    waiting.delete(m.id)
  }
})
if (embedded) send({ type: 'app:hello' })

function request(m: Record<string, unknown>) {
  const id = `q${++seq}`
  return new Promise<Record<string, unknown>>((done) => {
    waiting.set(id, done)
    send({ ...m, id })
  })
}

/** A dialog of ours is open: YesNAS dims its top bar as our backdrop dims the page */
export const dim = (on: boolean) => embedded && send({ type: 'app:modal', on })
/** A click on that dimmed top bar closes our top dialog, as a click on our backdrop would */
addEventListener('message', (e) => e.source === window.parent && e.data?.type === 'app:dismiss' && dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' })))

/** Whether YesNAS has a dialog of its own open over the app for us: then Esc is its, not ours */
export const hostAsking = () => waiting.size > 0

/** YesNAS's folder picker; null when cancelled */
export const pickFolder = (title: string) => request({ type: 'app:pick-folder', title }).then((m) => (typeof m.path === 'string' ? m.path : null))

/** Files from the NAS in YesNAS's picker, read with the user's own permissions: names and base64 contents; null when cancelled */
export const pickFiles = (title: string, ext: string, multiple: boolean) =>
  request({ type: 'app:pick-files', title, ext, multiple }).then((m) => (Array.isArray(m.files) ? (m.files as { name: string; data: string }[]) : null))

/** A question in YesNAS's own dialog, with an optional checkbox */
export const confirm = (q: { title: string; desc?: string; confirmText?: string; checkText?: string; danger?: boolean }) =>
  request({ type: 'app:confirm', ...q }).then((m) => ({ ok: m.ok === true, checked: m.checked === true }))

/** A message shown like YesNAS's own */
/** Opens what a download made in YesNAS's Files: the file itself (a folder opens as a folder), or, with reveal, the folder it's in */
export const openInFiles = (path: string, reveal = false) => embedded && send({ type: 'app:open', path, reveal })

export const toast = (title: string, tone: 'info' | 'ok' | 'warn' | 'bad' = 'ok') => embedded && send({ type: 'app:toast', title, tone })
