import { useEffect, useState } from 'react'
import { api } from './api'
import { ClockTime } from './When'
import { t } from './i18n'
import { Button, cn, Dialog, DialogRow, Spinner } from './ui'

/** How fast and when downloads run, for every download on this machine */
export type Speed = { mode: 'full' | 'net'; down: number; up: number; hours: boolean; from: string; to: string }

/** An on/off switch */
export function Switch({ on, onChange, label }: { on: boolean; onChange: (v: boolean) => void; label: string }) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={on}
      aria-label={label}
      onClick={() => onChange(!on)}
      className={cn('relative h-5 w-9 shrink-0 rounded-full transition-colors', on ? 'bg-accent' : 'bg-tint/[0.15]')}
    >
      <span className={cn('absolute top-0.5 left-0.5 size-4 rounded-full bg-white shadow transition-transform', on && 'translate-x-4')} />
    </button>
  )
}

/** A speed in KB/s; empty is no limit */
function Rate({ value, onChange, label }: { value: number; onChange: (v: number) => void; label: string }) {
  return (
    <label className="flex h-8 w-36 items-center rounded-md bg-tint/[0.05] pr-2.5 text-[13px]">
      <input
        type="number"
        min={0}
        inputMode="numeric"
        aria-label={label}
        value={value || ''}
        placeholder={t`No limit`}
        onChange={(e) => onChange(Math.max(0, Math.floor(Number(e.target.value) || 0)))}
        className="h-full min-w-0 flex-1 bg-transparent pl-2.5 tabular-nums outline-none placeholder:text-mute [appearance:textfield] [&::-webkit-inner-spin-button]:appearance-none"
      />
      <span className="text-sub">KB/s</span>
    </label>
  )
}

export function SpeedDialog({ open, onClose, onSaved }: { open: boolean; onClose: () => void; onSaved: () => void }) {
  const [s, setS] = useState<Speed | null>(null)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  useEffect(() => {
    if (!open) return
    setS(null)
    setErr('')
    api<Speed>('speed').then(setS, (e: Error) => setErr(e.message))
  }, [open])
  const set = (v: Partial<Speed>) => setS((o) => o && { ...o, ...v })
  const save = async () => {
    if (!s) return
    setBusy(true)
    setErr('')
    try {
      await api('speed', { method: 'PUT', body: s })
      onSaved()
    } catch (e) {
      setErr((e as Error).message)
    } finally {
      setBusy(false)
    }
  }
  const capped = s?.mode === 'net'
  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={t`Download speed`}
      desc={t`Caps the download speed and the BT upload speed.`}
      footer={
        <>
          <Button onClick={onClose}>{t`Cancel`}</Button>
          <Button variant="primary" loading={busy} disabled={!s} onClick={() => void save()}>
            {t`Save`}
          </Button>
        </>
      }
    >
      {!s ? (
        <div className="flex justify-center py-10 text-sub">{err ? <span className="text-[13px]">{err}</span> : <Spinner />}</div>
      ) : (
        <div>
          <DialogRow label={t`Limit speed`}>
            <Switch label={t`Limit speed`} on={capped} onChange={(on) => set({ mode: on ? 'net' : 'full' })} />
          </DialogRow>
          {capped && (
            <>
              <DialogRow label={t`Download limit`}>
                <Rate label={t`Download limit`} value={s.down} onChange={(down) => set({ down })} />
              </DialogRow>
              <DialogRow label={t`Upload limit`}>
                <Rate label={t`Upload limit`} value={s.up} onChange={(up) => set({ up })} />
              </DialogRow>
            </>
          )}
          <DialogRow label={t`Download only at set hours`} desc={t`Outside them, downloads pause and carry on later`}>
            <Switch label={t`Download only at set hours`} on={s.hours} onChange={(hours) => set({ hours })} />
          </DialogRow>
          {s.hours && (
            <DialogRow label={t`Hours`}>
              <div className="flex items-center gap-2 text-sub">
                <ClockTime value={s.from} onChange={(from) => set({ from })} />
                <span>–</span>
                <ClockTime value={s.to} onChange={(to) => set({ to })} />
              </div>
            </DialogRow>
          )}
        </div>
      )}
      {err && s && <p className="mt-3 rounded-lg border border-bad/40 bg-bad/10 px-3 py-2 text-xs leading-5 text-red-300">{err}</p>}
    </Dialog>
  )
}
