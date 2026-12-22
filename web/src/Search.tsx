import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { api, type Filter, type Source } from './api'
import { t } from './i18n'
import { Switch } from './Speed'
import { Button, cn, Dialog, DialogRow, Dot, Icon, ICON, Segmented, Spinner, Tabs } from './ui'

export type SearchTab = 'sources' | 'sites' | 'filter'

const note = 'mt-3 rounded-lg border border-bad/40 bg-bad/10 px-3 py-2 text-xs leading-5 text-red-300'

/** Where resources are searched: the search sources, and which public BT sites Prowlarr or Jackett searches. One Save keeps both. */
export function SearchSettings({ tab, onTab, onClose, onSaved }: { tab: SearchTab | null; onTab: (t: SearchTab) => void; onClose: () => void; onSaved: (sources: number) => void }) {
  const open = tab !== null
  const [round, setRound] = useState(0) // each save loads both tabs again, as saved
  const sources = useSources(open, round)
  const sites = useSites(open, tab === 'sites', round)
  const filter = useFilter(open, round)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  useEffect(() => setErr(''), [tab])
  const save = async () => {
    setBusy(true)
    setErr('')
    try {
      const n = await sources.save()
      await sites.save()
      await filter.save()
      onSaved(n)
      setRound((r) => r + 1)
    } catch (e) {
      setErr((e as Error).message)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Dialog
      open={open}
      onClose={onClose}
      wide
      title={t`Search settings`}
      footer={
        <>
          {tab === 'sites' && sites.count !== null && <span className="mr-auto text-[13px] text-sub">{t`${sites.count} selected`}</span>}
          <Button onClick={onClose}>{t`Cancel`}</Button>
          <Button variant="primary" loading={busy} disabled={!sources.ready} onClick={() => void save()}>
            {t`Save`}
          </Button>
        </>
      }
    >
      <div className="-mt-3 mb-5">
        <Tabs
          label={t`Search settings`}
          value={tab ?? 'sources'}
          onChange={onTab}
          items={[
            { id: 'sources', name: t`Search sources` },
            { id: 'sites', name: t`Sites` },
            { id: 'filter', name: t`Content filter` },
          ]}
        />
      </div>
      {tab === 'sites' ? sites.body : tab === 'filter' ? filter.body : sources.body}
      {err && <p className={note}>{err}</p>}
    </Dialog>
  )
}

/** The content filter: kinds of results to hide, and words of one's own. Admins set it for everyone. */
function useFilter(open: boolean, round: number): { body: ReactNode; save: () => Promise<void> } {
  const [f, setF] = useState<Filter | null>(null)
  const [text, setText] = useState('')
  const [err, setErr] = useState('')
  const [dirty, setDirty] = useState(false)
  useEffect(() => {
    if (!open) return
    setF(null)
    setErr('')
    setDirty(false)
    api<Filter>('filter').then(
      (v) => (setF(v), setText(v.words.join('\n'))),
      (e: Error) => setErr(e.message),
    )
  }, [open, round])
  const set = (v: Partial<Filter>) => (setF((o) => o && { ...o, ...v }), setDirty(true))
  const save = async () => {
    if (!f || !dirty) return
    const words = text.split(/[\n,，]/).map((w) => w.trim()).filter(Boolean)
    await api('filter', { method: 'PUT', body: { ...f, words } })
  }
  const body = !f ? (
    <div className="flex justify-center py-10 text-sub">{err ? <span className="text-[13px]">{err}</span> : <Spinner />}</div>
  ) : (
    <div>
      <p className="text-[13px] text-sub">{t`Hides search results for everyone on this NAS. Downloads already added aren't affected.`}</p>
      <div className="mt-4 rounded-lg border border-edge px-4 py-3">
        <DialogRow label={t`Hide adult content`} desc={t`By the category sites give, and by words in the title`}>
          <Switch on={f.adult} onChange={(v) => set({ adult: v })} label={t`Hide adult content`} />
        </DialogRow>
        <DialogRow label={t`Hide violent and gory content`} desc={t`By words in the title, such as gore or 血腥`}>
          <Switch on={f.violence} onChange={(v) => set({ violence: v })} label={t`Hide violent and gory content`} />
        </DialogRow>
      </div>
      <div className="mt-5 mb-2 text-sm font-medium">{t`Blocked words`}</div>
      <textarea
        value={text}
        onChange={(e) => (setText(e.target.value), setDirty(true))}
        rows={5}
        spellCheck={false}
        placeholder={t`One per line, such as CAM or 枪战`}
        aria-label={t`Blocked words`}
        className="field h-28! w-full resize-y py-2 text-[13px] leading-5"
      />
      <p className="mt-1.5 text-xs text-sub">{t`Results whose title has any of these words aren't shown. Words in Latin letters count as whole words.`}</p>
    </div>
  )
  return { body, save }
}

/** The search sources: each one a card that opens to its name, address and key */
function useSources(open: boolean, round: number): { body: ReactNode; ready: boolean; save: () => Promise<number> } {
  const [list, setList] = useState<Source[] | null>(null)
  const [shown, setShown] = useState<Set<number>>(new Set())
  const [tested, setTested] = useState<Record<number, { busy?: boolean; ok?: boolean; error?: string }>>({})
  const [err, setErr] = useState('')
  const [strict, setStrict] = useState(false) // a save was refused: mark the addresses still missing
  useEffect(() => {
    if (!open) return
    setList(null)
    setErr('')
    setStrict(false)
    setTested({})
    api<Source[]>('sources').then(
      (l) => {
        const first = l.length ? l : [{ id: '', name: '', url: '' }]
        setList(first)
        setShown(new Set(first.length === 1 ? [0] : []))
      },
      (e: Error) => setErr(e.message),
    )
  }, [open, round])
  const set = (i: number, v: Partial<Source>) => {
    setList((l) => l && l.map((s, j) => (j === i ? { ...s, ...v } : s)))
    setTested((o) => ({ ...o, [i]: {} }))
  }
  const flip = (i: number) => setShown((o) => (o.has(i) ? (o.delete(i), new Set(o)) : new Set(o.add(i))))
  const add = () => {
    if (!list) return
    setList([...list, { id: '', name: '', url: '' }])
    setShown(new Set([...shown, list.length]))
  }
  const drop = (i: number) => {
    if (!list) return
    setList(list.filter((_, j) => j !== i))
    setShown(new Set([...shown].filter((j) => j !== i).map((j) => (j > i ? j - 1 : j))))
    setTested({})
  }
  const test = async (i: number) => {
    const s = list?.[i]
    if (!s) return
    setTested((o) => ({ ...o, [i]: { busy: true } }))
    try {
      const r = await api<{ ok: boolean; error?: string }>('sources/test', { method: 'POST', body: s })
      setTested((o) => ({ ...o, [i]: r }))
    } catch (e) {
      setTested((o) => ({ ...o, [i]: { ok: false, error: (e as Error).message } }))
    }
  }
  const save = async () => {
    const all = list ?? []
    const missing = all.flatMap((s, i) => (good(s.url) ? [] : [i]))
    if (missing.length) {
      setStrict(true)
      setShown(new Set([...shown, ...missing]))
      throw new Error(t`Fill in an address starting with http:// or https://, or delete the search source`)
    }
    await api('sources', { method: 'PUT', body: all })
    return all.length
  }

  const body = !list ? (
    <div className="flex justify-center py-10 text-sub">{err ? <span className="text-[13px]">{err}</span> : <Spinner />}</div>
  ) : (
    <div>
      <p className="text-[13px] text-sub">{t`Connects to resource index services over Torznab.`}</p>
      <div className="mt-5 mb-2.5 flex items-center justify-between">
        <span className="text-sm font-medium">{t`Search sources`}</span>
        <button type="button" className="flex items-center gap-1.5 text-[13px] text-sub hover:text-ink" onClick={add}>
          <Icon d={ICON.plus} size={14} />
          {t`Add search source`}
        </button>
      </div>
      <div className="space-y-2">
        {list.map((s, i) => {
          const on = shown.has(i)
          const r = tested[i] ?? {}
          return (
            <div key={i} className="rounded-lg border border-edge">
              <button type="button" aria-expanded={on} onClick={() => flip(i)} className="flex w-full items-center gap-3 px-4 py-3 text-left">
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-sm">{s.name || t`New search source`}</span>
                  <span className="mt-0.5 block truncate font-mono text-xs text-sub">{s.url || '—'}</span>
                </span>
                {s.id && <span className="shrink-0 text-xs text-sub">{t`Set up`}</span>}
                <Icon d={ICON.chevronDown} size={15} stroke={2} className={cn('shrink-0 text-mute transition-transform', on && 'rotate-180')} />
              </button>
              {on && (
                <div className="grid grid-cols-[80px_minmax(0,1fr)] items-center gap-x-3 gap-y-2.5 border-t border-edge px-4 pt-3.5 pb-3">
                  <span className="text-[13px] text-sub">{t`Name`}</span>
                  <input value={s.name} onChange={(e) => set(i, { name: e.target.value })} aria-label={t`Name`} className="field h-8 text-[13px]" />
                  <span className="text-[13px] text-sub">{t`Address`}</span>
                  <input
                    value={s.url}
                    onChange={(e) => set(i, { url: e.target.value })}
                    placeholder="http://127.0.0.1:9696"
                    aria-label={t`Address`}
                    aria-invalid={strict && !good(s.url)}
                    spellCheck={false}
                    className={cn('field h-8 font-mono text-xs', strict && !good(s.url) && 'ring-1 ring-bad')}
                  />
                  <span className="text-[13px] text-sub">{t`API key`}</span>
                  <input
                    value={s.apikey ?? ''}
                    onChange={(e) => set(i, { apikey: e.target.value })}
                    placeholder={s.hasKey ? t`API key saved: leave empty to keep it` : ''}
                    aria-label={t`API key`}
                    type="password"
                    autoComplete="off"
                    className="field h-8 font-mono text-xs"
                  />
                  {s.password && <SignIn s={s} />}
                  <span className="col-span-full mt-1 flex items-center gap-3 text-[13px]">
                    <button type="button" disabled={!s.url.trim() || r.busy} className="text-ink-2 hover:text-ink disabled:text-mute" onClick={() => void test(i)}>
                      {t`Test connection`}
                    </button>
                    <span className="h-3 w-px bg-edge" />
                    {s.password && opened(s.url) && (
                      <>
                        <a href={opened(s.url)} target="_blank" rel="noreferrer" className="text-ink-2 hover:text-ink">
                          {t`Open ${s.name}`}
                        </a>
                        <span className="h-3 w-px bg-edge" />
                      </>
                    )}
                    <button type="button" className="text-bad hover:text-red-300" onClick={() => drop(i)}>
                      {t`Delete`}
                    </button>
                    <span className="ml-auto flex min-w-0 items-center gap-1.5 text-xs">
                      {r.busy && <Spinner size={13} />}
                      {r.ok === true && (
                        <>
                          <Dot tone="ok" />
                          <span className="text-sub">{t`Connected`}</span>
                        </>
                      )}
                      {r.ok === false && (
                        <span title={r.error} className="truncate text-red-300">
                          {r.error}
                        </span>
                      )}
                    </span>
                  </span>
                </div>
              )}
            </div>
          )
        })}
      </div>
    </div>
  )
  return { body, ready: !!list, save }
}

/** A search source address the server takes */
const good = (u: string) => /^https?:\/\/[^/\s]+/i.test(u.trim())

type Check = { ok: boolean; ms: number; err?: string; at: number }
type Site = { id: string; src: string; name: string; desc: string; kinds?: string[]; lang: string; url: string; on: boolean; check?: Check }
type Manager = { id: string; name: string; kind: string; error?: string }
type Reply = { managers: Manager[]; sites: Site[]; checking?: { run: boolean; done: number; total: number } }
/** The address of a manager installed beside this app, as this browser reaches it: the NAS's own name with the manager's port */
function opened(url: string) {
  try {
    const u = new URL(url)
    return ['127.0.0.1', 'localhost'].includes(u.hostname) ? `http://${location.hostname}:${u.port}` : u.origin
  } catch {
    return ''
  }
}

/** The sign-in this app gave a manager installed beside it: Prowlarr asks for a user name and password, Jackett for a password */
function SignIn({ s }: { s: Source }) {
  const [see, setSee] = useState(false)
  const [copied, setCopied] = useState(false)
  const copy = () => void navigator.clipboard?.writeText(s.password ?? '').then(() => (setCopied(true), setTimeout(() => setCopied(false), 1500)))
  return (
    <>
      <span className="text-[13px] text-sub">{t`Sign-in`}</span>
      <span className="flex h-8 min-w-0 items-center gap-2 font-mono text-xs">
        {s.user && (
          <>
            <span className="truncate">{s.user}</span>
            <span className="text-mute">/</span>
          </>
        )}
        <span className="truncate">{see ? s.password : '••••••••••'}</span>
        <span className="ml-auto flex shrink-0 items-center gap-3 font-sans text-[13px]">
          <button type="button" className="text-ink-2 hover:text-ink" onClick={() => setSee(!see)}>
            {see ? t`Hide` : t`Show`}
          </button>
          <button type="button" className="text-ink-2 hover:text-ink" onClick={copy}>
            {copied ? t`Copied` : t`Copy password`}
          </button>
        </span>
      </span>
    </>
  )
}

/** One row: a site, with its copy in each manager that has it */
type Row = { key: string; name: string; desc: string; kinds?: string[]; lang: string; url: string; via: Site[]; best?: Check }

const ref = (s: Site) => `${s.src}/${s.id}`
const fastest = (via: Site[]) =>
  via
    .filter((v) => v.check?.ok)
    .sort((x, y) => x.check!.ms - y.check!.ms)[0]

/** Public BT sites from Prowlarr and Jackett in one list: which answer from this NAS, and which to search. A site both
 *  have shows once, and ticking it adds the copy that answered fastest. Loads when its tab is first shown. */
function useSites(open: boolean, shown: boolean, round: number): { body: ReactNode; count: number | null; save: () => Promise<void> } {
  const [data, setData] = useState<Reply | null>(null)
  const [on, setOn] = useState<Set<string>>(new Set()) // the ticked copies, as src/id
  const [changed, setChanged] = useState(false)
  const [show, setShow] = useState<'ok' | 'all'>('ok')
  const [find, setFind] = useState('')
  const [err, setErr] = useState('')
  const [hide, setHide] = useState<Set<string>>(new Set()) // search sources unticked above the list: their sites aren't shown
  const loaded = useRef(false)

  const check = async () => {
    setErr('')
    try {
      await api('sites/check', { method: 'POST' })
      setData((d) => d && { ...d, checking: { run: true, done: 0, total: d.sites.length } })
    } catch (e) {
      setErr((e as Error).message)
    }
  }
  const load = async (first: boolean) => {
    try {
      const r = await api<Reply>('sites')
      setData(r)
      if (first) {
        setOn(new Set(r.sites.filter((s) => s.on).map(ref)))
        setShow(r.sites.some((s) => s.check?.ok) ? 'ok' : 'all')
        // nothing checked yet: check them all now
        if (r.sites.length && !r.sites.some((s) => s.check) && !r.checking?.run) await check()
      }
    } catch (e) {
      setErr((e as Error).message)
    }
  }
  const active = open && shown
  useEffect(() => void (loaded.current = false), [round])
  useEffect(() => {
    if (!open) loaded.current = false // load afresh the next time the dialog opens
    if (!active || loaded.current) return
    loaded.current = true
    setData(null)
    setErr('')
    setFind('')
    setHide(new Set())
    setChanged(false)
    void load(true)
  }, [open, active, round])
  const running = !!data?.checking?.run
  useEffect(() => {
    if (!active || !running) return
    const id = setInterval(() => void load(false), 2000)
    return () => clearInterval(id)
  }, [active, running])

  const rows = useMemo(() => {
    const by = new Map<string, Row>()
    for (const s of data?.sites ?? []) {
      const key = s.name.toLowerCase().replace(/[^\p{L}\p{N}]/gu, '')
      const r = by.get(key)
      if (r) {
        r.via.push(s)
        r.kinds = r.kinds?.length ? r.kinds : s.kinds
        r.desc ||= s.desc
      } else by.set(key, { key, name: s.name, desc: s.desc, kinds: s.kinds, lang: s.lang, url: s.url, via: [s] })
    }
    const out = [...by.values()]
    for (const r of out) r.best = fastest(r.via)?.check ?? r.via.find((v) => v.check)?.check
    return out.sort((x, y) => x.name.toLowerCase().localeCompare(y.name.toLowerCase()))
  }, [data])
  const ticked = (r: Row) => r.via.some((v) => on.has(ref(v)))
  const good = rows.filter((r) => r.best?.ok)
  // working in more than one search source
  const twice = good.filter((r) => r.via.filter((v) => v.check?.ok).length > 1).length
  // with a search source unticked, the list holds only the others' copies
  const seen = (r: Row): Row | null => {
    if (!hide.size) return r
    const via = r.via.filter((v) => !hide.has(v.src))
    return via.length ? { ...r, via, best: fastest(via)?.check ?? via.find((v) => v.check)?.check } : null
  }
  const shownRows = rows.map(seen).filter((r): r is Row => !!r)
  const shownGood = shownRows.filter((r) => r.best?.ok)
  const words = find.trim().toLowerCase()
  // the ticked ones stay in view even when they can't be reached, and come first
  const list = (show === 'ok' ? shownRows.filter((r) => r.best?.ok || ticked(r)) : shownRows)
    .filter((r) => !words || `${r.name} ${r.desc} ${r.lang} ${(r.kinds ?? []).map((k) => t(k)).join(' ')}`.toLowerCase().includes(words))
    .sort((x, y) => Number(ticked(y)) - Number(ticked(x)))
  const flip = (rs: Row[], want: boolean) => {
    setChanged(true)
    setOn((o) => {
      const n = new Set(o)
      for (const r of rs) {
        if (!want) r.via.forEach((v) => n.delete(ref(v)))
        else if (!r.via.some((v) => n.has(ref(v)))) n.add(ref(fastest(r.via) ?? r.via[0]))
      }
      return n
    })
  }
  const allGood = shownGood.length > 0 && shownGood.every(ticked)
  const someGood = shownGood.some(ticked)
  const save = async () => {
    if (!changed || !data) return
    const failed: string[] = []
    for (const m of data.managers) {
      const mine = data.sites.filter((s) => s.src === m.id)
      const want = mine.filter((s) => on.has(ref(s)))
      if (m.error || (want.length === mine.filter((s) => s.on).length && want.every((s) => s.on))) continue
      const r = await api<{ ok: boolean; failed: string[] }>('sites', { method: 'PUT', body: { src: m.id, on: want.map((s) => s.id) } })
      failed.push(...r.failed)
    }
    setChanged(false)
    if (failed.length) throw new Error(t`Couldn't change: ${failed.join(', ')}`)
  }
  const down = data?.managers.filter((m) => m.error) ?? []

  const body = !data ? (
    <div className="flex justify-center py-10 text-sub">{err ? <span className="text-[13px]">{err}</span> : <Spinner />}</div>
  ) : data.managers.length === 0 ? (
    <p className="py-8 text-center text-[13px] text-sub">{t`Add Prowlarr or Jackett as a search source first`}</p>
  ) : (
    <div>
      <div className="flex items-center justify-between text-[13px]">
        {/* a site in both search sources is one row, so this is less than the sum of the counts below */}
        <span className="tabular-nums">{twice ? t`${good.length} working sites, ${twice} of them in both` : t`${good.length} working sites`}</span>
        {running ? (
          <span className="flex items-center gap-2 text-sub">
            <Spinner size={13} />
            {t`Checking ${data.checking?.done ?? 0}/${data.checking?.total || data.sites.length}`}
          </span>
        ) : (
          <button type="button" className="text-ink-2 hover:text-ink" onClick={() => void check()}>
            {t`Check again`}
          </button>
        )}
      </div>
      {/* how many of each search source's sites work; unticking one shows only the others' sites */}
      <div className="mt-2.5 flex flex-wrap gap-x-6 gap-y-1.5 text-[13px] tabular-nums">
        {data.managers.map((m) => {
          const mine = data.sites.filter((s) => s.src === m.id)
          const shownHere = !hide.has(m.id)
          return (
            <label key={m.id} className="flex cursor-pointer items-center gap-2">
              <input
                type="checkbox"
                checked={shownHere}
                disabled={shownHere && data.managers.length - hide.size <= 1}
                onChange={() => setHide((h) => (shownHere ? new Set([...h, m.id]) : new Set([...h].filter((x) => x !== m.id))))}
                className="size-4 shrink-0 accent-[var(--color-accent)]"
              />
              <span className="text-sub">{m.name || m.kind}</span> {t`Working ${mine.filter((s) => s.check?.ok).length} / All ${mine.length}`}
            </label>
          )
        })}
      </div>
      {down.map((m) => (
        <p key={m.id} className="mt-2 text-xs text-red-300">
          {m.name}: {t(m.error!)}
        </p>
      ))}
      <div className="mt-3 flex items-center gap-3">
        <label className="flex h-8 min-w-0 flex-1 items-center gap-2 rounded-md bg-tint/[0.05] px-2.5">
          <Icon d={ICON.search} size={15} className="shrink-0 text-mute" />
          <input value={find} onChange={(e) => setFind(e.target.value)} placeholder={t`Search sites`} aria-label={t`Search sites`} className="h-full min-w-0 flex-1 bg-transparent text-[13px] outline-none placeholder:text-mute" />
        </label>
        <Segmented
          label={t`Show`}
          value={show}
          onChange={setShow}
          options={[
            { id: 'ok', name: t`Working` },
            { id: 'all', name: t`All` },
          ]}
        />
      </div>
      {shownGood.length > 0 && (
        <label className="mt-3 mb-2 flex w-fit cursor-pointer items-center gap-3 px-3 text-[13px]">
          <input
            type="checkbox"
            checked={allGood}
            ref={(el) => void (el && (el.indeterminate = someGood && !allGood))}
            onChange={() => flip(shownGood, !allGood)}
            className="size-4 shrink-0 accent-[var(--color-accent)]"
          />
          {t`Select all working sites`}
        </label>
      )}
      {list.length === 0 ? (
        <p className="py-8 text-center text-[13px] text-sub">{running ? t`Checking which sites can be reached…` : words ? t`No site matches` : t`No site can be reached from here right now`}</p>
      ) : (
        <div className="max-h-[300px] divide-y divide-edge overflow-y-auto rounded-lg border border-edge">
          {list.map((r) => (
            <label key={r.key} className="flex cursor-pointer items-center gap-3 px-3 py-2.5 hover:bg-tint/[0.03]">
              <input type="checkbox" checked={ticked(r)} onChange={() => flip([r], !ticked(r))} className="size-4 shrink-0 accent-[var(--color-accent)]" />
              <span className="min-w-0 flex-1">
                <span className="flex items-baseline gap-2">
                  <span className="truncate text-sm">{r.name}</span>
                  <span className="shrink-0 text-[11px] text-mute">{r.lang}</span>
                </span>
                {/* what the site has; its own description shows on hover */}
                <span title={r.desc} className="mt-0.5 block truncate text-xs text-sub">
                  {r.kinds?.length ? r.kinds.map((k) => t(k)).join(' / ') : r.desc || r.url}
                </span>
              </span>
              <span title={r.best?.err} className="flex shrink-0 items-center gap-1.5 text-xs text-sub tabular-nums">
                <Dot tone={!r.best ? 'mute' : r.best.ok ? 'ok' : 'bad'} />
                {!r.best ? t`Not checked` : r.best.ok ? `${(r.best.ms / 1000).toFixed(1)} s` : t`Unreachable`}
              </span>
            </label>
          ))}
        </div>
      )}
      {err && <p className={note}>{err}</p>}
    </div>
  )
  return { body, count: data ? rows.filter(ticked).length : null, save }
}
