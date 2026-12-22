/**
 * Talking to YesNAS when the page sits in its frame (see YesNAS web/src/pages/WebApp.tsx): YesNAS says how tall its
 * see-through navigation is (app:inset), and lets the app use its own folder picker, questions and messages.
 * Opened on its own, the page uses its own dialogs instead.
 */
import { t } from './i18n'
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
  if (m?.type === 'app:placed' && typeof m.id === 'string') {
    naming.get(m.id)?.(Array.isArray(m.names) ? m.names : [])
    naming.delete(m.id)
  }
})

// kept apart from waiting: these are no dialogs, and an older YesNAS never answers
const naming = new Map<string, (names: unknown[]) => void>()

/** How YesNAS's Files shows a folder (My Files/Downloads); the path itself on our own or when YesNAS doesn't say */
export function placeName(path: string): Promise<string> {
  if (!embedded || !path) return Promise.resolve(path)
  const id = `p${++seq}`
  return new Promise((done) => {
    const late = setTimeout(() => (naming.delete(id), done(path)), 2000)
    naming.set(id, (names) => (clearTimeout(late), done(typeof names[0] === 'string' && names[0] ? names[0] : path)))
    send({ type: 'app:places', id, paths: [path] })
  })
}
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

/** A download's name in a message, cut short when long */
const short = (name: string) => (name.length > 40 ? `${name.slice(0, 38)}…` : name)

/** What an action on downloads says once done: for one, by name; for several, how many */
const DONE: Record<string, [(name: string) => string, (n: number) => string]> = {
  pause: [(s) => t`Paused ${s}`, (n) => t`Paused ${n} downloads`],
  resume: [(s) => t`Resumed ${s}`, (n) => t`Resumed ${n} downloads`],
  start: [(s) => t`Started ${s}`, (n) => t`Started ${n} downloads`],
  retry: [(s) => t`Retrying ${s}`, (n) => t`Retrying ${n} downloads`],
  remove: [(s) => t`Removed ${s}`, (n) => t`Removed ${n} downloads`],
  removeFiles: [(s) => t`Removed ${s} and its files`, (n) => t`Removed ${n} downloads and their files`],
  schedule: [(s) => t`Scheduled ${s}`, (n) => t`Scheduled ${n} downloads`],
}

/** Runs an action on each download and says in a message how it went; failures say why. */
export async function report(names: string[], what: string, each: (i: number) => Promise<unknown>) {
  const why = await Promise.all(names.map((_, i) => each(i).then(() => '', (e: Error) => e.message || t`Something went wrong`)))
  const bad = why.filter(Boolean)
  const ok = names.length - bad.length
  const [one, many] = DONE[what] ?? [(s: string) => s, (n: number) => String(n)]
  if (!bad.length) return void toast(names.length === 1 ? one(short(names[0])) : many(names.length))
  if (names.length === 1) return void toast(`${short(names[0])}: ${bad[0]}`, 'bad')
  toast(ok ? t`${ok} done, ${bad.length} failed: ${bad[0]}` : t`None worked: ${bad[0]}`, 'bad')
}
