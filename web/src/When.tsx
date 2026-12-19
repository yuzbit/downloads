import { useEffect, useRef, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { locale, t } from './i18n'
import { cn, Icon, ICON } from './ui'

const pad = (n: number) => String(n).padStart(2, '0')
const ymd = (d: Date) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`

/** A start time: a date chosen from a month calendar and a time of day. value is "YYYY-MM-DDTHH:MM", local time */
export function When({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  const [date, time] = value.split('T')
  const field = useRef<HTMLButtonElement>(null)
  const clock = useRef<HTMLDivElement>(null)
  const [open, setOpen] = useState<DOMRect | null>(null)
  const [times, setTimes] = useState<DOMRect | null>(null)
  const [typed, setTyped] = useState<string | null>(null) // the time while it is being typed
  const keep = (v: string) => {
    const m = /^(\d{1,2})[:：.]?(\d{2})$/.exec(v.trim())
    if (m && +m[1] < 24 && +m[2] < 60) onChange(`${date}T${pad(+m[1])}:${m[2]}`)
    setTyped(null)
  }
  return (
    <div className="flex items-center gap-2">
      <button
        ref={field}
        type="button"
        aria-label={t`Date`}
        aria-expanded={!!open}
        onClick={() => setOpen(open ? null : field.current!.getBoundingClientRect())}
        className={cn('field flex h-8 w-36 items-center justify-between text-left text-[13px] tabular-nums', open && 'border-accent')}
      >
        {date}
        <Icon d={ICON.calendar} size={15} className="text-sub" />
      </button>
      <div ref={clock} className="relative">
        <input
          aria-label={t`Time`}
          inputMode="numeric"
          value={typed ?? time}
          onChange={(e) => setTyped(e.target.value)}
          onBlur={(e) => keep(e.target.value)}
          onKeyDown={(e) => e.key === 'Enter' && (e.preventDefault(), keep(e.currentTarget.value))}
          className={cn('field h-8 w-24 pr-8 text-[13px] tabular-nums', times && 'border-accent')}
        />
        <button
          type="button"
          aria-label={t`Choose a time`}
          onClick={() => setTimes(times ? null : clock.current!.getBoundingClientRect())}
          className="absolute top-1/2 right-1.5 flex size-6 -translate-y-1/2 items-center justify-center rounded text-sub hover:text-ink"
        >
          <Icon d={ICON.clock} size={15} />
        </button>
      </div>
      {open && <Month at={open} value={date} onPick={(d) => (onChange(`${d}T${time}`), setOpen(null))} onClose={() => setOpen(null)} />}
      {times && <Times at={times} value={time} onPick={(v) => (onChange(`${date}T${v}`), setTimes(null))} onClose={() => setTimes(null)} />}
    </div>
  )
}

/** A day picked from a month calendar, shown as one field like ClockTime; value is "YYYY-MM-DD" */
export function DayField({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  const field = useRef<HTMLButtonElement>(null)
  const [open, setOpen] = useState<DOMRect | null>(null)
  return (
    <>
      <button
        ref={field}
        type="button"
        aria-label={t`Date`}
        aria-expanded={!!open}
        onClick={() => setOpen(open ? null : field.current!.getBoundingClientRect())}
        className={cn('flex h-8 items-center gap-2 rounded-md bg-tint/[0.05] pr-2 pl-2.5 text-[13px] tabular-nums transition-colors hover:bg-tint/[0.08]', open && 'ring-1 ring-accent')}
      >
        <Icon d={ICON.calendar} size={15} className="text-sub" />
        <span>{value}</span>
        <Icon d={ICON.chevronDown} size={14} stroke={2} className="text-mute" />
      </button>
      {open && <Month at={open} value={value} onPick={(d) => (onChange(d), setOpen(null))} onClose={() => setOpen(null)} />}
    </>
  )
}

/** A time of day picked from a list, shown as one field with a clock; value is "HH:MM" */
export function ClockTime({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  const field = useRef<HTMLButtonElement>(null)
  const [open, setOpen] = useState<DOMRect | null>(null)
  return (
    <>
      <button
        ref={field}
        type="button"
        aria-label={t`Time`}
        aria-expanded={!!open}
        onClick={() => setOpen(open ? null : field.current!.getBoundingClientRect())}
        className={cn('flex h-8 items-center gap-2 rounded-md bg-tint/[0.05] pr-2 pl-2.5 text-[13px] tabular-nums transition-colors hover:bg-tint/[0.08]', open && 'ring-1 ring-accent')}
      >
        <Icon d={ICON.clock} size={15} className="text-sub" />
        <span className="w-10 text-left">{value}</span>
        <Icon d={ICON.chevronDown} size={14} stroke={2} className="text-mute" />
      </button>
      {open && <Times at={open} value={value} onPick={(v) => (onChange(v), setOpen(null))} onClose={() => setOpen(null)} />}
    </>
  )
}

/** A box under a field, or above it when there is no room below; closes on a click outside or Escape */
function Pop({ at, width, height, label, onClose, children }: { at: DOMRect; width: number; height: number; label: string; onClose: () => void; children: ReactNode }) {
  const box = useRef<HTMLDivElement>(null)
  const close = useRef(onClose)
  close.current = onClose
  useEffect(() => {
    const down = (e: PointerEvent) => !box.current?.contains(e.target as Node) && close.current()
    const key = (e: KeyboardEvent) => e.key === 'Escape' && (e.stopPropagation(), close.current())
    const id = setTimeout(() => window.addEventListener('pointerdown', down))
    window.addEventListener('keydown', key, true)
    return () => (clearTimeout(id), window.removeEventListener('pointerdown', down), window.removeEventListener('keydown', key, true))
  }, [])
  const below = at.bottom + 6 + height <= window.innerHeight - 8 || at.top < height + 14
  return createPortal(
    <div
      ref={box}
      role="dialog"
      aria-label={label}
      style={{ width, maxHeight: height, top: below ? at.bottom + 6 : at.top - 6 - height, left: Math.max(8, Math.min(at.left, window.innerWidth - width - 8)) }}
      className="fixed z-[100] overflow-y-auto rounded-xl border border-edge bg-card p-3 shadow-2xl"
    >
      {children}
    </div>,
    document.body,
  )
}

/** Every half hour of the day, the chosen one scrolled into view */
function Times({ at, value, onPick, onClose }: { at: DOMRect; value: string; onPick: (time: string) => void; onClose: () => void }) {
  const list = Array.from({ length: 48 }, (_, i) => `${pad(Math.floor(i / 2))}:${i % 2 ? '30' : '00'}`)
  const near = list.findLast((x) => x <= value) ?? list[0]
  return (
    <Pop at={at} width={112} height={240} label={t`Choose a time`} onClose={onClose}>
      <div className="-m-1.5 flex flex-col">
        {list.map((x) => (
          <button
            key={x}
            type="button"
            ref={x === near ? (el) => void (el?.offsetParent && (el.offsetParent.scrollTop = el.offsetTop - 96)) : undefined}
            onClick={() => onPick(x)}
            className={cn('rounded-md px-2.5 py-1.5 text-left text-[13px] tabular-nums transition-colors', x === value ? 'bg-accent text-white' : 'hover:bg-tint/[0.08]')}
          >
            {x}
          </button>
        ))}
      </div>
    </Pop>
  )
}

/** The calendar under the date field; days before today can't be chosen */
function Month({ at, value, onPick, onClose }: { at: DOMRect; value: string; onPick: (date: string) => void; onClose: () => void }) {
  const [y, m] = value.split('-').map(Number)
  const [shown, setShown] = useState(new Date(y, m - 1, 1))
  const today = ymd(new Date())
  const first = new Date(shown.getFullYear(), shown.getMonth(), 1)
  // six weeks from the Sunday on or before the 1st
  const days = Array.from({ length: 42 }, (_, i) => new Date(first.getFullYear(), first.getMonth(), 1 - first.getDay() + i))
  const weekday = new Intl.DateTimeFormat(locale, { weekday: 'narrow' })
  const step = (n: number) => setShown(new Date(shown.getFullYear(), shown.getMonth() + n, 1))
  return (
    <Pop at={at} width={288} height={330} label={t`Date`} onClose={onClose}>
      <div className="mb-2 flex items-center justify-between">
        <button type="button" aria-label={t`Previous month`} onClick={() => step(-1)} className="flex size-7 items-center justify-center rounded-md text-sub hover:bg-tint/[0.06] hover:text-ink">
          <Icon d={ICON.chevronLeft} size={15} stroke={2} />
        </button>
        <span className="text-[13px] font-medium">{new Intl.DateTimeFormat(locale, { year: 'numeric', month: 'long' }).format(shown)}</span>
        <button type="button" aria-label={t`Next month`} onClick={() => step(1)} className="flex size-7 items-center justify-center rounded-md text-sub hover:bg-tint/[0.06] hover:text-ink">
          <Icon d={ICON.chevron} size={15} stroke={2} />
        </button>
      </div>
      <div className="grid grid-cols-7 text-center text-[13px]">
        {days.slice(0, 7).map((d) => (
          <span key={d.getDay()} className="py-1 text-xs text-mute">
            {weekday.format(d)}
          </span>
        ))}
        {days.map((d) => {
          const id = ymd(d)
          const past = id < today
          const other = d.getMonth() !== shown.getMonth()
          return (
            <button
              key={id}
              type="button"
              disabled={past}
              onClick={() => onPick(id)}
              className={cn(
                'm-0.5 h-8 rounded-md tabular-nums transition-colors',
                id === value ? 'bg-accent text-white' : 'hover:bg-tint/[0.08]',
                (other || past) && id !== value && 'text-mute',
                past && 'cursor-default opacity-50 hover:bg-transparent',
                id === today && id !== value && 'font-semibold text-accent',
              )}
            >
              {d.getDate()}
            </button>
          )
        })}
      </div>
    </Pop>
  )
}
