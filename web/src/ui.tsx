/** The few YesNAS building blocks this page uses, with the same classes, so it looks the same inside YesNAS */
import { useEffect, useRef, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { dim, hostAsking, send } from './host'
import { t } from './i18n'

/** The open dialogs, newest last: Esc closes only the one on top */
const stack: object[] = []

export const cn = (...parts: (string | false | null | undefined)[]) => parts.filter(Boolean).join(' ')

export const ICON = {
  check: 'M20 6 9 17l-5-5',
  list: 'M4 6h16M4 12h16M4 18h16',
  clock: 'M12 7v5l3 2M21 12a9 9 0 1 1-18 0 9 9 0 0 1 18 0z',
  alert: 'M12 9v4M12 17h.01M10.3 3.9 1.8 18a2 2 0 0 0 1.7 3h17a2 2 0 0 0 1.7-3L13.7 3.9a2 2 0 0 0-3.4 0z',
  plus: 'M12 5v14M5 12h14',
  close: 'M6 6l12 12M18 6L6 18',
  play: 'M7 5l12 7-12 7z',
  pause: 'M6 5h4v14H6zM14 5h4v14h-4z',
  more: 'M5 12h.01M12 12h.01M19 12h.01',
  sliders: 'M4 6h9M17 6h3M4 12h3M11 12h9M4 18h11M19 18h1M15 4v4M9 10v4M17 16v4',
  search: 'M11 4a7 7 0 1 0 0 14 7 7 0 0 0 0-14zM20 20l-4-4',
  download: 'M12 4v12M7 11l5 5 5-5M5 20h14',
  upload: 'M12 16V4M7 9l5-5 5 5M5 20h14',
  folder: 'M3 6a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z',
  link: 'M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1 1M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1-1',
  magnet: 'M6 4v7a6 6 0 0 0 12 0V4h-4v7a2 2 0 0 1-4 0V4zM6 8h4M14 8h4',
  refresh: 'M20 11a8 8 0 1 0-2.3 5.7M20 5v6h-6',
  trash: 'M4 7h16M10 11v6M14 11v6M6 7l1 13h10l1-13M9 7V4h6v3',
  up: 'M12 19V5M6 11l6-6 6 6',
  chevron: 'M9 6l6 6-6 6',
  chevronLeft: 'M15 6l-6 6 6 6',
  chevronDown: 'M6 9l6 6 6-6',
  chevronRight: 'M9 6l6 6-6 6',
  calendar: 'M8 3v4M16 3v4M4 10h16M5 5h14a1 1 0 0 1 1 1v13a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V6a1 1 0 0 1 1-1z',
  box: 'M12 3l8 4.5v9L12 21l-8-4.5v-9zM4 7.5l8 4.5 8-4.5M12 12v9',
}

export function Icon({ d, size = 20, stroke = 1.6, className }: { d: string; size?: number; stroke?: number; className?: string }) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={stroke} strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" className={className}>
      <path d={d} />
    </svg>
  )
}

export function Spinner({ size = 16 }: { size?: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" className="animate-spin" aria-hidden="true">
      <circle cx="12" cy="12" r="9" fill="none" stroke="currentColor" strokeOpacity="0.25" strokeWidth="2.5" />
      <path d="M21 12a9 9 0 0 0-9-9" fill="none" stroke="currentColor" strokeWidth="2.5" strokeLinecap="round" />
    </svg>
  )
}

export function Bar({ pct, tone = 'bg-ink', className = '' }: { pct: number; tone?: string; className?: string }) {
  return (
    <div className={`h-[3px] overflow-hidden rounded-sm bg-track ${className}`}>
      <div className={`h-full rounded-sm transition-[width] duration-700 ${tone}`} style={{ width: `${Math.min(100, pct)}%` }} />
    </div>
  )
}

export function Dot({ tone }: { tone: 'ok' | 'warn' | 'bad' | 'accent' | 'mute' }) {
  const c = { ok: 'bg-ok', warn: 'bg-warn', bad: 'bg-bad', accent: 'bg-accent', mute: 'bg-mute' }[tone]
  return <span aria-hidden="true" className={`size-[7px] shrink-0 rounded-full ${c}`} />
}

export function IconButton({ label, d, onClick, danger, disabled }: { label: string; d: string; onClick?: () => void; danger?: boolean; disabled?: boolean }) {
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      disabled={disabled}
      onClick={onClick}
      className={cn(
        'flex size-9 shrink-0 items-center justify-center rounded-md text-sub transition hover:bg-tint/[0.07] disabled:pointer-events-none disabled:opacity-40',
        danger ? 'hover:text-red-300' : 'hover:text-ink',
      )}
    >
      <Icon d={d} size={15} stroke={2} />
    </button>
  )
}

const BTN = {
  primary: 'bg-ink text-canvas hover:bg-ink/85',
  secondary: 'btn-2 border border-edge bg-field text-ink hover:border-dash hover:bg-track',
  ghost: 'text-sub hover:bg-tint/[0.06] hover:text-ink',
  danger: 'bg-bad text-white hover:bg-[#e5372a]',
}

export function Button({
  children,
  onClick,
  variant = 'secondary',
  size = 'md',
  icon,
  disabled,
  loading,
  className,
}: {
  children?: ReactNode
  onClick?: () => void
  variant?: keyof typeof BTN
  size?: 'sm' | 'md'
  icon?: string
  disabled?: boolean
  loading?: boolean
  className?: string
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      disabled={disabled || loading}
      className={cn(
        'inline-flex shrink-0 items-center justify-center gap-1.5 rounded-md text-[13px] font-medium whitespace-nowrap transition-colors active:scale-[0.98] disabled:pointer-events-none disabled:opacity-40',
        size === 'sm' ? 'h-8 px-3' : 'h-9 px-3.5',
        BTN[variant],
        className,
      )}
    >
      {loading ? <Spinner size={14} /> : icon && <Icon d={icon} size={14} stroke={2} />}
      {children}
    </button>
  )
}

export function Tabs<T extends string>({ items, value, onChange, label }: { items: { id: T; name: string; count?: ReactNode }[]; value: T; onChange: (id: T) => void; label: string }) {
  return (
    <nav aria-label={label} className="flex gap-7 overflow-x-auto [scrollbar-width:none] shadow-[inset_0_-1px_0_var(--color-edge)]">
      {items.map((i) => {
        const on = i.id === value
        return (
          <button
            key={i.id}
            type="button"
            onClick={() => onChange(i.id)}
            aria-current={on ? 'page' : undefined}
            className={cn(
              'flex h-11 shrink-0 items-center gap-2 text-sm font-medium whitespace-nowrap transition-colors',
              on ? 'text-ink shadow-[inset_0_-2px_0_var(--color-ink)]' : 'text-sub hover:text-ink',
            )}
          >
            {i.name}
            {i.count != null && <span className="font-mono text-[11px] font-normal text-mute">{i.count}</span>}
          </button>
        )
      })}
    </nav>
  )
}

export function Segmented<T extends string>({ value, onChange, options, label }: { value: T; onChange: (v: T) => void; options: { id: T; name: ReactNode }[]; label: string }) {
  return (
    <div role="radiogroup" aria-label={label} className="inline-flex h-8 rounded-md border border-edge bg-seg-bg p-0.5">
      {options.map((o) => {
        const on = o.id === value
        return (
          <button
            key={o.id}
            type="button"
            role="radio"
            aria-checked={on}
            onClick={() => onChange(o.id)}
            className={cn('flex items-center gap-1.5 rounded-[4px] px-3 text-[13px] whitespace-nowrap transition-colors', on ? 'bg-seg font-medium text-ink shadow-sm' : 'text-sub hover:text-ink')}
          >
            {o.name}
          </button>
        )
      })}
    </div>
  )
}

export function EmptyState({ icon = ICON.box, title, desc, action }: { icon?: string; title: ReactNode; desc?: ReactNode; action?: ReactNode }) {
  return (
    <div className="flex flex-col items-center justify-center px-6 py-16 text-center">
      <div className="flex size-12 items-center justify-center rounded-lg border border-edge bg-field text-sub">
        <Icon d={icon} size={22} stroke={1.5} />
      </div>
      <div className="mt-4 text-[15px] font-medium">{title}</div>
      {desc && <p className="mt-1.5 max-w-sm text-[13px] leading-5 text-sub">{desc}</p>}
      {action && <div className="mt-5">{action}</div>}
    </div>
  )
}

/** Centered dialog: title, content and buttons; Esc and the backdrop close it */
export function Dialog({
  open,
  onClose,
  title,
  desc,
  children,
  footer,
  wide,
}: {
  open: boolean
  onClose: () => void
  title: ReactNode
  desc?: ReactNode
  children?: ReactNode
  footer?: ReactNode
  wide?: boolean
}) {
  const ref = useRef<HTMLDivElement>(null)
  // the latest onClose, so a parent drawing again (the list refreshes every few seconds) doesn't set the dialog up again and take the focus from a field
  const close = useRef(onClose)
  close.current = onClose
  useEffect(() => {
    if (!open) return
    const onClose = () => close.current()
    const me = {}
    stack.push(me)
    dim(true)
    // while YesNAS has its own dialog open for us, Esc pressed here goes to that one
    const key = (e: KeyboardEvent) => e.key === 'Escape' && stack.at(-1) === me && (hostAsking() ? send({ type: 'app:escape' }) : onClose())
    addEventListener('keydown', key)
    ref.current?.focus()
    return () => {
      stack.splice(stack.indexOf(me), 1)
      if (!stack.length) dim(false)
      removeEventListener('keydown', key)
    }
  }, [open])
  if (!open) return null
  return createPortal(
    <div className="fixed inset-0 z-[60] flex items-center justify-center p-4 pt-[calc(var(--inset,0px)+16px)]">
      <div aria-hidden="true" onClick={onClose} className="scrim absolute inset-0 animate-fade-in bg-black/60 backdrop-blur-sm" />
      <div
        ref={ref}
        role="dialog"
        aria-modal="true"
        tabIndex={-1}
        className={`panel relative flex max-h-[calc(100dvh-var(--inset,0px)-32px)] w-full ${wide ? 'max-w-[560px]' : 'max-w-[420px]'} animate-pop-in flex-col overflow-hidden outline-none`}
      >
        <div className="flex items-start justify-between gap-4 px-6 pt-5">
          <div className="min-w-0">
            <h2 className="text-lg font-semibold tracking-tight">{title}</h2>
            {desc && <p className="mt-1.5 text-sm leading-6 [overflow-wrap:anywhere] text-sub">{desc}</p>}
          </div>
          <IconButton label={t`Close`} d={ICON.close} onClick={onClose} />
        </div>
        <div className="min-h-0 flex-1 overflow-y-auto px-6 pt-5 pb-6">{children}</div>
        {footer && <div className="flex items-center justify-end gap-2 border-t border-edge px-6 py-3.5">{footer}</div>}
      </div>
    </div>,
    document.body,
  )
}

/** One row of a dialog: label and note on the left, a control on the right */
export function DialogRow({ label, desc, children }: { label: ReactNode; desc?: ReactNode; children?: ReactNode }) {
  return (
    <div className="flex items-center justify-between gap-3 border-b border-edge py-3 first:pt-0 last:border-b-0 last:pb-0">
      <div className="min-w-0">
        <div className="text-sm">{label}</div>
        {desc && <div className="mt-0.5 truncate text-xs text-sub">{desc}</div>}
      </div>
      {children}
    </div>
  )
}
