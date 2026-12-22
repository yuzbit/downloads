import { useEffect, useRef, useState } from 'react'
import { api, fromField, nextHour, toField, type Task } from './api'
import { When, ClockTime, DayField } from './When'
import { embedded, pickFiles, pickFolder, placeName, report, toast } from './host'
import { t } from './i18n'
import { Button, cn, Dialog, DialogRow, Icon, ICON, Segmented, Spinner } from './ui'

const note = 'mt-3 rounded-lg border border-bad/40 bg-bad/10 px-3 py-2 text-xs leading-5 text-red-300'

/** A torrent to add: picked on the NAS (already read) or uploaded from this computer */
type Torrent = { name: string; data?: string; file?: File }

const base64 = (file: File) =>
  new Promise<string>((ok, bad) => {
    const r = new FileReader()
    r.onload = () => ok(String(r.result).replace(/^data:[^,]*,/, ''))
    r.onerror = () => bad(r.error)
    r.readAsDataURL(file)
  })

/** A scheduled download starts at this time of day unless the user picks another */
const DEFAULT_TIME = '01:00'
const KEPT = 'downloads.new'
/** The folder and schedule chosen last time, so the next download needs no choosing */
const recall = (): { dir: string; later: boolean; time: string } => {
  try {
    const k = JSON.parse(localStorage.getItem(KEPT) ?? '{}')
    return { dir: typeof k.dir === 'string' ? k.dir : '', later: k.later === true, time: /^\d\d:\d\d$/.test(k.time) ? k.time : DEFAULT_TIME }
  } catch {
    return { dir: '', later: false, time: DEFAULT_TIME }
  }
}
const remember = (k: { dir: string; later: boolean; time: string }) => localStorage.setItem(KEPT, JSON.stringify(k))
/** Tomorrow's date as "YYYY-MM-DD", local time */
const tomorrow = () => {
  const d = new Date(Date.now() + 86_400_000)
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
}

/** New download: links (one per line) and .torrent files, and where to save */
/** A folder as YesNAS's Files shows it (My Files/Downloads), the path until it says */
function usePlaceName(path: string) {
  const [name, setName] = useState(path)
  useEffect(() => {
    let on = true
    setName(path)
    void placeName(path).then((n) => on && setName(n))
    return () => void (on = false)
  }, [path])
  return name
}

export function NewDialog({ open, links, dir, onClose, onAdded }: { open: boolean; links: string[]; dir: string; onClose: () => void; onAdded: (dir: string, count: number, later: boolean) => void }) {
  const [text, setText] = useState('')
  const [torrents, setTorrents] = useState<Torrent[]>([])
  const [menu, setMenu] = useState(false) // where to add torrents from
  const [tab, setTab] = useState<'links' | 'torrents'>('links')
  const [over, setOver] = useState(false) // files are being dragged over the torrent area
  const [to, setTo] = useState('')
  const shownTo = usePlaceName(to)
  const [picking, setPicking] = useState(false)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const [later, setLater] = useState(false)
  const [clock, setClock] = useState(DEFAULT_TIME)
  const [day, setDay] = useState(tomorrow) // scheduled downloads start tomorrow unless another day is picked
  const pick = useRef<HTMLInputElement>(null)
  const [last, setLast] = useState(false)
  if (open !== last) {
    setLast(open)
    if (open) {
      const kept = recall()
      ;(setText(links.join('\n')), setTorrents([]), setMenu(false), setTab('links'), setTo(kept.dir || dir), setErr(''), setLater(kept.later), setClock(kept.time), setDay(tomorrow()))
    }
  }
  const when = later ? fromField(`${day}T${clock}`) : 0
  const start = async () => {
    setBusy(true)
    setErr('')
    let n = 0
    const failed: Torrent[] = []
    const why: string[] = []
    for (const x of torrents) {
      try {
        const data = x.data ?? (await base64(x.file!))
        await api('torrent', { method: 'POST', body: { data, dir: to, at: when } })
        n++
      } catch (e) {
        failed.push(x)
        why.push(`${x.name}: ${(e as Error).message}`)
      }
    }
    try {
      const list = text.split('\n').map((s) => s.trim()).filter(Boolean)
      if (list.length) n += (await api<{ added: number }>('tasks', { method: 'POST', body: { links: list, dir: to, at: when } })).added
      setText('')
    } catch (e) {
      why.push((e as Error).message)
    }
    remember({ dir: to, later, time: clock })
    setBusy(false)
    if (!why.length) return onAdded(to, n, later)
    setTorrents(failed)
    setErr(why.join('\n'))
    if (n) toast(t`Added ${n} downloads`)
  }
  const lines = text.split('\n').filter((l) => l.trim()).length
  const count = lines + torrents.length // what pressing start will add
  // inside YesNAS a menu offers its own files as well; on its own the app asks the browser
  const choose = () => (embedded ? setMenu(true) : pick.current?.click())
  const ready = count > 0 && to && (!later || when > Date.now() / 1000)
  return (
    <Dialog
      open={open}
      onClose={onClose}
      wide
      title={t`New download`}
      footer={
        <>
          <span className="mr-auto text-xs text-sub tabular-nums">{t`${count} downloads`}</span>
          <Button variant="ghost" onClick={onClose}>
            {t`Cancel`}
          </Button>
          <Button variant="primary" onClick={() => void start()} loading={busy} disabled={!ready}>
            {later ? t`Schedule download` : t`Start download`}
          </Button>
        </>
      }
    >
      <div>
        {/* links or torrent files: one at a time on screen, both kept; the area is the same height for either, so the dialog doesn't jump */}
        <Segmented
          label={t`Add from`}
          value={tab}
          onChange={setTab}
          options={[
            { id: 'links', name: <>{t`Links`}{lines > 0 && <span className="text-xs font-normal text-mute tabular-nums">{lines}</span>}</> },
            { id: 'torrents', name: <>{t`Torrent files`}{torrents.length > 0 && <span className="text-xs font-normal text-mute tabular-nums">{torrents.length}</span>}</> },
          ]}
        />
        <div className="relative mt-3 h-32">
          {tab === 'links' ? (
            <textarea
              aria-label={t`Links`}
              value={text}
              onChange={(e) => setText(e.target.value)}
              spellCheck={false}
              placeholder={t`Paste links, one per line`}
              className="field size-full resize-none py-2 font-mono text-xs leading-5"
            />
          ) : (
            <div
              onDragOver={(e) => (e.preventDefault(), setOver(true))}
              onDragLeave={() => setOver(false)}
              onDrop={(e) => {
                e.preventDefault()
                setOver(false)
                const l = [...e.dataTransfer.files].filter((f) => f.name.toLowerCase().endsWith('.torrent')).map((f) => ({ name: f.name, file: f }))
                setTorrents((now) => [...now, ...l])
              }}
              className={cn('size-full overflow-hidden rounded-lg bg-tint/[0.035] transition-shadow', over && 'ring-2 ring-accent/60')}
            >
              {torrents.length ? (
                <ul className="h-full divide-y divide-edge overflow-y-auto">
                  {torrents.map((x, i) => (
                    <li key={i} className="flex h-10 items-center gap-2.5 px-3 text-[13px]">
                      <Icon d={ICON.magnet} size={14} className="shrink-0 text-sub" />
                      <span className="min-w-0 flex-1 truncate" title={x.name}>
                        {x.name}
                      </span>
                      <button type="button" aria-label={t`Remove`} title={t`Remove`} className="text-mute transition-colors hover:text-ink" onClick={() => setTorrents((l) => l.filter((_, j) => j !== i))}>
                        <Icon d={ICON.close} size={14} />
                      </button>
                    </li>
                  ))}
                  <li>
                    <button type="button" onClick={choose} className="flex h-10 w-full items-center gap-2.5 px-3 text-[13px] text-sub transition-colors hover:text-ink">
                      <Icon d={ICON.plus} size={14} stroke={2} />
                      {t`Add more`}
                    </button>
                  </li>
                </ul>
              ) : (
                <button type="button" onClick={choose} className="flex size-full flex-col items-center justify-center gap-1 text-center transition-colors hover:bg-tint/[0.03]">
                  <Icon d={ICON.upload} size={20} className="mb-1 text-sub" />
                  <span className="text-[13px] font-medium">{t`Choose .torrent files`}</span>
                  <span className="text-xs text-mute">{t`Or drop .torrent files here`}</span>
                </button>
              )}
            </div>
          )}
          {menu && (
            <>
              <div className="fixed inset-0 z-10" onClick={() => setMenu(false)} />
              <div role="menu" className="panel absolute top-1/2 left-1/2 z-20 w-44 -translate-x-1/2 rounded-lg border border-edge p-1 text-[13px] shadow-lg">
                <button
                  type="button"
                  role="menuitem"
                  className="flex h-8 w-full items-center gap-2 rounded-md px-2.5 text-left hover:bg-tint/[0.06]"
                  onClick={() => {
                    setMenu(false)
                    void pickFiles(t`Choose .torrent files`, '.torrent', true).then((l) => l && setTorrents((now) => [...now, ...l]))
                  }}
                >
                  <Icon d={ICON.folder} size={14} className="text-sub" />
                  {t`From the NAS`}
                </button>
                <button type="button" role="menuitem" className="flex h-8 w-full items-center gap-2 rounded-md px-2.5 text-left hover:bg-tint/[0.06]" onClick={() => (setMenu(false), pick.current?.click())}>
                  <Icon d={ICON.upload} size={14} className="text-sub" />
                  {t`From this computer`}
                </button>
              </div>
            </>
          )}
        </div>
        {/* the note line stays for torrents too, empty, so both look alike */}
        <p className="mt-1.5 h-4 text-xs text-mute">{tab === 'links' && t`HTTP, HTTPS, FTP and magnet links work`}</p>
        <input
          ref={pick}
          type="file"
          multiple
          accept=".torrent,application/x-bittorrent"
          hidden
          onChange={(e) => {
            const l = [...(e.target.files ?? [])].map((f) => ({ name: f.name, file: f }))
            setTorrents((now) => [...now, ...l])
            e.target.value = ''
          }}
        />

        {/* where and when: the value on the right; the whole folder row opens the picker */}
        <div className="mt-5 border-t border-edge">
          <button
            type="button"
            onClick={() => (embedded ? void pickFolder(t`Save to`).then((p) => p && setTo(p)) : setPicking(true))}
            className="group flex h-12 w-full items-center gap-3 border-b border-edge text-left"
          >
            <span className="shrink-0 text-sm">{t`Save to`}</span>
            <span className="ml-auto min-w-0 truncate text-[13px] text-sub group-hover:text-ink" title={to}>
              {shownTo || '—'}
            </span>
            <Icon d={ICON.chevronRight} size={14} stroke={2} className="shrink-0 text-mute" />
          </button>
          <div className="flex h-12 items-center gap-3">
            <label className="flex cursor-pointer items-center gap-2.5 text-sm">
              {/* drawn here: a plain checkbox takes the dark theme's colors in some browsers */}
              <span className="relative flex size-4 shrink-0">
                <input
                  type="checkbox"
                  checked={later}
                  onChange={(e) => setLater(e.target.checked)}
                  className="peer size-4 cursor-pointer appearance-none rounded border border-dash bg-field transition-colors checked:border-accent checked:bg-accent"
                />
                <Icon d={ICON.check} size={12} stroke={3} className="pointer-events-none absolute inset-0 m-auto text-white opacity-0 peer-checked:opacity-100" />
              </span>
              {t`Schedule download`}
            </label>
            {later && (
              <div className="ml-auto flex items-center gap-2">
                <DayField value={day} onChange={setDay} />
                <ClockTime value={clock} onChange={setClock} />
              </div>
            )}
          </div>
        </div>
      </div>
      {err && <p className={note}>{err}</p>}
      <FolderPicker open={picking} start={to} onClose={() => setPicking(false)} onPick={(p) => (setTo(p), setPicking(false))} />
    </Dialog>
  )
}

/** Choose a folder the user may write in, walking down from where they are */
function FolderPicker({ open, start, onClose, onPick }: { open: boolean; start: string; onClose: () => void; onPick: (p: string) => void }) {
  const [at, setAt] = useState('')
  const [list, setList] = useState<{ path: string; write: boolean; folders: string[] } | null>(null)
  const [err, setErr] = useState('')
  const go = (p: string) => {
    setAt(p)
    setList(null)
    setErr('')
    api<{ path: string; write: boolean; folders: string[] }>(`folders?path=${encodeURIComponent(p)}`).then(setList, (e: Error) => setErr(e.message))
  }
  useEffect(() => {
    if (!open) return
    // a folder that doesn't exist yet opens at the one above it
    const p = start || '/data'
    api<{ path: string; write: boolean; folders: string[] }>(`folders?path=${encodeURIComponent(p)}`).then(
      (r) => (setAt(p), setList(r), setErr('')),
      () => go(p.replace(/\/[^/]+$/, '') || '/'),
    )
  }, [open, start])
  const up = at.replace(/\/[^/]+$/, '')
  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={t`Choose a folder`}
      desc={<span className="font-mono text-xs">{at}</span>}
      footer={
        <>
          <Button onClick={onClose}>{t`Cancel`}</Button>
          <Button variant="primary" disabled={!list?.write} onClick={() => onPick(at)}>
            {t`Save here`}
          </Button>
        </>
      }
    >
      <div className="-mx-2 min-h-48">
        {up && up !== at && (
          <button type="button" onClick={() => go(up)} className="flex w-full items-center gap-2.5 rounded-md px-2 py-2 text-left text-sm text-sub hover:bg-tint/[0.05] hover:text-ink">
            <Icon d={ICON.up} size={15} />
            {t`Up one level`}
          </button>
        )}
        {err ? (
          <p className="px-2 py-6 text-center text-[13px] text-sub">{err}</p>
        ) : !list ? (
          <div className="flex justify-center py-10 text-sub">
            <Spinner />
          </div>
        ) : list.folders.length === 0 ? (
          <p className="px-2 py-6 text-center text-[13px] text-sub">{t`No folders inside`}</p>
        ) : (
          list.folders.map((f) => (
            <button key={f} type="button" onClick={() => go(`${at === '/' ? '' : at}/${f}`)} className="flex w-full items-center gap-2.5 rounded-md px-2 py-2 text-left text-sm hover:bg-tint/[0.05]">
              <Icon d={ICON.folder} size={15} className="shrink-0 text-sub" />
              <span className="min-w-0 flex-1 truncate">{f}</span>
              <Icon d={ICON.chevron} size={13} className="text-mute" />
            </button>
          ))
        )}
      </div>
      {list && !list.write && <p className="mt-3 text-xs text-sub">{t`You can't save in this folder.`}</p>}
    </Dialog>
  )
}

/** Remove a download from the list, and its files too when asked */
/** Something to remove: a download, or a folder with the downloads in it; check offers to delete their files too */
export type Removal = { title: string; desc?: string; urls: string[]; check: boolean; files: boolean }

export function RemoveDialog({ item, onClose, onRemove }: { item: Removal | null; onClose: () => void; onRemove: (files: boolean) => Promise<void> }) {
  const [files, setFiles] = useState(false)
  const [busy, setBusy] = useState(false)
  const [last, setLast] = useState<Removal | null>(null)
  if (item !== last) (setLast(item), setFiles(item?.files ?? false))
  const go = async () => {
    setBusy(true)
    await onRemove(files)
    setBusy(false)
  }
  return (
    <Dialog
      open={!!item}
      onClose={onClose}
      title={item?.title ?? ''}
      desc={item?.desc}
      footer={
        <>
          <Button onClick={onClose}>{t`Cancel`}</Button>
          <Button variant="danger" loading={busy} onClick={() => void go()}>
            {t`Remove`}
          </Button>
        </>
      }
    >
      {item?.check && (
        <label className="flex cursor-pointer items-center gap-2.5 text-sm">
          <input type="checkbox" checked={files} onChange={(e) => setFiles(e.target.checked)} className="size-4 accent-[var(--color-bad)]" />
          {t`Also delete the downloaded files`}
        </label>
      )}
    </Dialog>
  )
}

/** Choose when a download starts; it waits paused until then */
/** One time for one download or several ticked ones */
export function ScheduleDialog({ tasks, onClose, onDone }: { tasks: Task[] | null; onClose: () => void; onDone: () => void }) {
  const task = tasks?.[0] ?? null
  const [at, setAt] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const [last, setLast] = useState<Task[] | null>(null)
  if (tasks !== last) (setLast(tasks), setAt(toField((tasks?.length === 1 && task?.at) || nextHour())), setErr(''))
  const when = fromField(at)
  const go = async () => {
    if (!task) return
    setBusy(true)
    try {
      const list = tasks!
      let failed = ''
      await report(
        list.map((x) => x.name),
        'schedule',
        (i) => api(`tasks/${list[i].id}/schedule`, { method: 'POST', body: { at: when } }).catch((e: Error) => Promise.reject((failed = e.message, e))),
      )
      if (failed) throw new Error(failed)
      onDone()
    } catch (e) {
      setErr((e as Error).message)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Dialog
      open={!!task}
      onClose={onClose}
      title={t`Schedule download`}
      desc={tasks && tasks.length > 1 ? t`${tasks.length} downloads` : task?.name}
      footer={
        <>
          <Button onClick={onClose}>{t`Cancel`}</Button>
          <Button variant="primary" loading={busy} disabled={when <= Date.now() / 1000} onClick={() => void go()}>
            {t`Save`}
          </Button>
        </>
      }
    >
      <DialogRow label={t`Start at`}>
        <When value={at} onChange={setAt} />
      </DialogRow>
      {err && <p className={note}>{err}</p>}
    </Dialog>
  )
}
