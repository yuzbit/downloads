/** Calls to this app's server; the addresses are relative, as the page sits under /apps/<id>/ */
import { t } from './i18n'

export type Task = {
  id: string
  name: string
  kind: 'url' | 'bt'
  state: 'run' | 'wait' | 'paused' | 'fail' | 'done' | 'seed' | 'meta' | 'sched' | 'held'
  total: number
  done: number
  down: number
  up: number
  peers: number
  seeds: number
  dir: string
  /** what it made: its one file, or the folder holding its files */
  path?: string
  error?: string
  owner: string
  added: number
  ended?: number
  /** when a scheduled download starts */
  at?: number
  /** it was scheduled */
  planned?: boolean
}
export type Hit = { name: string; size: number; seeds: number; peers: number; source: string; when?: number; link: string; page?: string; poster?: string }
// user and password: the sign-in this app gave a manager installed beside it, sent to admins only
export type Source = { id: string; name: string; url: string; hasKey?: boolean; apikey?: string; user?: string; password?: string }
export type Me = { name: string; admin: boolean; dir: string; sources: boolean }

/** A sign-in that ended sends the page to sign in again; YesNAS's single sign-on needs no clicks when signed in there */
function signIn() {
  location.href = `auth/login?back=${encodeURIComponent('/' + location.hash)}`
}

export async function api<T>(path: string, init?: { method?: string; body?: unknown }): Promise<T> {
  const res = await fetch(`api/${path}`, {
    method: init?.method ?? 'GET',
    headers: init?.body ? { 'Content-Type': 'application/json' } : undefined,
    body: init?.body ? JSON.stringify(init.body) : undefined,
  })
  if (res.status === 401) {
    signIn()
    throw new Error(t`Sign in again`)
  }
  const data = (await res.json().catch(() => ({}))) as T & { error?: string }
  if (!res.ok) throw new Error(data.error ? t(data.error) : t`Something went wrong`)
  return data
}

// hidden: how many of the site's results the content filter left out
export type SearchEvent = { total?: number; site?: string; hits?: Hit[]; hidden?: number; failed?: boolean; end?: boolean }

/** The content filter, set by admins for everyone */
export type Filter = { adult: boolean; violence: boolean; words: string[] }

/** Searches all sites; on gets the number of sites first, then each site's results as it answers, then the end */
export async function searchStream(q: string, signal: AbortSignal, on: (e: SearchEvent) => void) {
  const res = await fetch(`api/search?q=${encodeURIComponent(q)}`, { signal })
  if (res.status === 401) {
    signIn()
    throw new Error(t`Sign in again`)
  }
  if (!res.ok || !res.body) throw new Error(t`Something went wrong`)
  const reader = res.body.pipeThrough(new TextDecoderStream()).getReader()
  let buf = ''
  for (;;) {
    const { value, done } = await reader.read()
    if (done) break
    buf += value
    let i
    while ((i = buf.indexOf('\n\n')) >= 0) {
      const line = buf.slice(0, i)
      buf = buf.slice(i + 2)
      if (line.startsWith('data: ')) on(JSON.parse(line.slice(6)) as SearchEvent)
    }
  }
}

export function size(n: number) {
  if (!n) return '—'
  const u = ['B', 'KB', 'MB', 'GB', 'TB']
  let i = 0
  while (n >= 1000 && i < u.length - 1) ((n /= 1000), i++)
  return `${n >= 100 || i === 0 ? Math.round(n) : n.toFixed(1)} ${u[i]}`
}

export const speed = (n: number) => `${size(n)}/s`

export function left(sec: number) {
  if (!isFinite(sec) || sec <= 0) return ''
  if (sec < 60) return t`${Math.ceil(sec)} s`
  if (sec < 3600) return t`${Math.ceil(sec / 60)} min`
  if (sec < 86400) return t`${Math.floor(sec / 3600)} h ${Math.round((sec % 3600) / 60)} min`
  return t`${Math.floor(sec / 86400)} d ${Math.floor((sec % 86400) / 3600)} h ${Math.round((sec % 3600) / 60)} min`
}

/** The time format YesNAS uses everywhere: 2026-12-17 10:42 */
export function when(unix?: number) {
  if (!unix) return ''
  const d = new Date(unix * 1000)
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`
}

/** A time as the value of a datetime-local field, and back */
export function toField(unix: number) {
  return when(unix).replace(' ', 'T')
}
export const fromField = (v: string) => (v ? Math.floor(new Date(v).getTime() / 1000) : 0)
/** The next whole hour, a first guess for when to start */
export const nextHour = () => (Math.floor(Date.now() / 3_600_000) + 1) * 3600

export const day = (unix?: number) => when(unix).slice(0, 10)
