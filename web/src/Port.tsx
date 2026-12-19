import { useEffect, useState, type ReactNode } from 'react'
import { api } from './api'
import { t } from './i18n'
import { Button, Dialog, Dot, Spinner } from './ui'

/** The BT port as the server sees it: whether the router passes it on, and whether the internet can reach it */
type PortState = {
  port: string
  map: '' | 'mapped' | 'none' | 'cgnat' | 'failed'
  router?: string
  public?: string
  local?: string
  err?: string
  ipv6: boolean
  check?: { ok: boolean; at: number }
}

/** One line: a name on the left, its state on the right, and a note under it that may wrap */
function Line({ label, tone, value, note, children }: { label: string; tone?: 'ok' | 'warn' | 'bad' | 'mute'; value?: ReactNode; note?: ReactNode; children?: ReactNode }) {
  return (
    <div className="border-b border-edge py-3 first:pt-0 last:border-b-0 last:pb-0">
      <div className="flex items-center justify-between gap-3">
        <span className="text-sm">{label}</span>
        <span className="flex items-center gap-2 text-[13px]">
          {tone && <Dot tone={tone} />}
          {value}
          {children}
        </span>
      </div>
      {note && <p className="mt-1 text-xs leading-5 text-sub">{note}</p>}
    </div>
  )
}

export function PortDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const [s, setS] = useState<PortState | null>(null)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  useEffect(() => {
    if (!open) return
    setS(null)
    setErr('')
    api<PortState>('port').then(setS, (e: Error) => setErr(e.message))
  }, [open])
  const check = async () => {
    setBusy(true)
    setErr('')
    try {
      setS(await api<PortState>('port/check', { method: 'POST' }))
    } catch (e) {
      setErr((e as Error).message)
    } finally {
      setBusy(false)
    }
  }
  const where = s?.local ? t`this NAS (${s.local})` : t`this NAS`
  const map =
    s &&
    {
      '': { tone: 'mute' as const, value: t`Mapping…`, note: undefined },
      mapped: { tone: 'ok' as const, value: t`Mapped by UPnP`, note: s.public ? t`Router ${s.router ?? ''} · public IP ${s.public}` : undefined },
      none: { tone: 'warn' as const, value: t`No UPnP router found`, note: t`Turn on UPnP in the router, or forward TCP and UDP port ${s.port} to ${where} by hand.` },
      cgnat: { tone: 'bad' as const, value: t`No public IP`, note: t`The router's internet address ${s.public ?? ''} is shared by the carrier, so peers can't connect in. Ask the carrier for a public IP, or use IPv6.` },
      failed: { tone: 'bad' as const, value: t`Mapping failed`, note: t`${s.err ?? ''}. Forward TCP and UDP port ${s.port} to ${where} in the router by hand.` },
    }[s.map]
  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={t`BT port`}
      desc={t`When peers on the internet can connect in, downloads find more peers; rare ones start faster.`}
      footer={<Button onClick={onClose}>{t`Close`}</Button>}
    >
      {!s ? (
        <div className="flex justify-center py-8 text-sub">{err ? <span className="text-[13px]">{err}</span> : <Spinner />}</div>
      ) : (
        <div>
          <Line label={t`Listening port`} value={<span className="font-mono">{s.port}</span>} note={t`TCP and UDP`} />
          {map && <Line label={t`Router mapping`} tone={map.tone} value={map.value} note={map.note} />}
          <Line label="IPv6" tone={s.ipv6 ? 'ok' : 'mute'} value={s.ipv6 ? t`On` : t`Off`} note={s.ipv6 ? t`Peers can also be found and reached over IPv6.` : t`This NAS has no public IPv6 address.`} />
          <Line
            label={t`Reachable from the internet`}
            tone={s.check ? (s.check.ok ? 'ok' : 'bad') : undefined}
            value={s.check ? (s.check.ok ? t`Yes` : t`No`) : undefined}
            note={t`Asks portcheck.transmissionbt.com to connect to port ${s.port} once; it sees this network's public IP.`}
          >
            <button type="button" disabled={busy} onClick={() => void check()} className="ml-1 flex items-center gap-1.5 text-ink-2 hover:text-ink disabled:text-mute">
              {busy && <Spinner size={13} />}
              {s.check ? t`Check again` : t`Check`}
            </button>
          </Line>
          {err && <p className="mt-3 text-xs text-red-300">{err}</p>}
        </div>
      )}
    </Dialog>
  )
}
