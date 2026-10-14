import { useMemo, type CSSProperties } from 'react'
import type { Moment } from '../../api/types'
import {
  WEEKDAYS_SHORT,
  addDays,
  formatDayFull,
  formatMonthTitle,
  monthWeeks,
  parseDay,
  shiftMonth,
  toDayKey,
  weekOf,
  type DayKey,
} from '../../lib/calendar'
import { countOf, type PluralForms } from '../../lib/format'
import { useMe } from '../../state/data'
import { useTelegram } from '../../telegram/hooks'
import { IconChevron, IconChevronDown, IconChevronLeft } from '../../ui/icons'
import { dotsByDay } from './model'

const MOMENT_FORMS: PluralForms = ['момент', 'момента', 'моментов']

interface CalendarStripProps {
  moments: readonly Moment[]
  today: DayKey
  selected: DayKey | null
  /** Any day of the shown week (collapsed) or month (expanded). */
  cursor: DayKey
  expanded: boolean
  onSelect: (day: DayKey) => void
  onCursor: (day: DayKey) => void
  onToggle: () => void
}

/**
 * The week the agenda is about, one tap from the whole month. Each day shows
 * up to three dots in the colour of whom its moments are for.
 */
export function CalendarStrip({ moments, today, selected, cursor, expanded, onSelect, onCursor, onToggle }: CalendarStripProps) {
  const me = useMe()
  const tg = useTelegram()
  const at = parseDay(cursor) ?? parseDay(today) ?? { year: 2026, month: 1, day: 1 }

  const weeks = useMemo(() => (expanded ? monthWeeks(at.year, at.month) : [weekOf(cursor)]), [expanded, at.year, at.month, cursor])
  const first = weeks[0]?.[0] ?? cursor
  const last = weeks.at(-1)?.[6] ?? cursor
  const dots = useMemo(() => dotsByDay(moments, me, first, last), [moments, me, first, last])
  const showsToday = today >= first && today <= last

  // The title follows the shown period: a week that straddles two months is named by its Thursday.
  const titleDay = expanded ? toDayKey({ ...at, day: 1 }) : (weeks[0]?.[3] ?? cursor)
  const titleAt = parseDay(titleDay) ?? at

  const step = (dir: -1 | 1) => {
    tg.haptic.selection()
    if (expanded) {
      const next = shiftMonth(at.year, at.month, dir)
      onCursor(toDayKey({ ...next, day: 1 }))
    } else {
      onCursor(addDays(cursor, dir * 7))
    }
  }

  return (
    <section className="cal" aria-label="Календарь" data-expanded={expanded}>
      <div className="cal__bar">
        <h2 className="cal__title" aria-live="polite">
          {formatMonthTitle(titleAt.year, titleAt.month)}
        </h2>
        {!showsToday && (
          <button
            type="button"
            className="cal__today"
            onClick={() => {
              tg.haptic.selection()
              onCursor(today)
            }}
          >
            Сегодня
          </button>
        )}
        <button type="button" className="cal__nav" aria-label={expanded ? 'Предыдущий месяц' : 'Предыдущая неделя'} onClick={() => step(-1)}>
          <IconChevronLeft size={20} strokeWidth={2.3} />
        </button>
        <button type="button" className="cal__nav" aria-label={expanded ? 'Следующий месяц' : 'Следующая неделя'} onClick={() => step(1)}>
          <IconChevron size={20} strokeWidth={2.3} />
        </button>
        <button
          type="button"
          className="cal__nav cal__toggle"
          aria-label={expanded ? 'Свернуть до недели' : 'Показать месяц'}
          aria-expanded={expanded}
          onClick={() => {
            tg.haptic.impact('light')
            onToggle()
          }}
        >
          <IconChevronDown size={20} strokeWidth={2.3} />
        </button>
      </div>

      <div className="cal__weekdays" aria-hidden="true">
        {WEEKDAYS_SHORT.map((d, i) => (
          <span key={d} className={i >= 5 ? 'cal__weekday cal__weekday--end' : 'cal__weekday'}>
            {d}
          </span>
        ))}
      </div>

      <div className="cal__grid" key={`${expanded ? 'm' : 'w'}:${first}`}>
        {weeks.map((week) => (
          <div key={week[0]} className="cal__week">
            {week.map((day) => {
              const d = parseDay(day)
              const tints = dots.get(day) ?? []
              const label = `${formatDayFull(day)}${tints.length ? `, ${countOf(tints.length, MOMENT_FORMS)}` : ''}`
              return (
                <button
                  key={day}
                  type="button"
                  className="cal__day"
                  aria-label={day === today ? `Сегодня, ${label}` : label}
                  aria-pressed={day === selected}
                  data-today={day === today || undefined}
                  data-outside={(expanded && d?.month !== at.month) || undefined}
                  data-past={day < today || undefined}
                  onClick={() => {
                    tg.haptic.selection()
                    onSelect(day)
                  }}
                >
                  <span className="cal__num num">{d?.day}</span>
                  <span className="cal__dots" aria-hidden="true">
                    {tints.map((t, i) => (
                      <span key={i} className="cal__dot" data-tint={t} style={{ '--i': i } as CSSProperties} />
                    ))}
                  </span>
                </button>
              )
            })}
          </div>
        ))}
      </div>
    </section>
  )
}
