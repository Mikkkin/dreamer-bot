import type { ReactNode } from 'react'
import { cx } from '../lib/cx'

interface PillProps {
  /** Spoken name of the field; the pill shows `display` instead of the raw value. */
  label: string
  value: string
  display: ReactNode
  icon: ReactNode
  onChange: (value: string) => void
  min?: string
  max?: string
  invalid?: boolean
  /** A muted pill for an optional value that is not set yet. */
  empty?: boolean
}

/**
 * A native date or time picker dressed as a pill: the formatted value is
 * drawn on top and the real <input> covers the whole pill, transparent, so a
 * tap opens the system wheel (iOS) or calendar (Android) and keyboards and
 * screen readers get a real input.
 */
function NativePill({ type, label, value, display, icon, onChange, min, max, invalid, empty }: PillProps & { type: 'date' | 'time' }) {
  return (
    <label className={cx('dt-pill', invalid && 'dt-pill--invalid', empty && 'dt-pill--empty')}>
      <span className="dt-pill__icon" aria-hidden="true">
        {icon}
      </span>
      <span className="dt-pill__text num" aria-hidden="true">
        {display}
      </span>
      <input
        type={type}
        className="dt-pill__input"
        aria-label={label}
        aria-invalid={invalid || undefined}
        value={value}
        min={min}
        max={max}
        step={type === 'time' ? 60 : undefined}
        // A cleared native picker reports ""; keep the last real value.
        onChange={(e) => {
          if (e.target.value) onChange(type === 'time' ? e.target.value.slice(0, 5) : e.target.value)
        }}
      />
    </label>
  )
}

export function DatePill(props: PillProps) {
  return <NativePill type="date" {...props} />
}

export function TimePill(props: PillProps) {
  return <NativePill type="time" {...props} />
}
