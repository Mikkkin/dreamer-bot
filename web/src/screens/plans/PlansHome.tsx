import { useEffect, useMemo, useRef, useState } from 'react'
import type { Wish } from '../../api/types'
import { capitalize, formatDayLong, formatDayMonth, relativeDay, type DayKey } from '../../lib/calendar'
import { countOf, type PluralForms } from '../../lib/format'
import { readPref, writePref } from '../../lib/prefs'
import { useData } from '../../state/data'
import { useNav } from '../../state/nav'
import { useMainButton, useTelegram } from '../../telegram/hooks'
import { Chip, ChipGroup } from '../../ui/controls'
import { IconCalendarSync, IconPlus, IconX } from '../../ui/icons'
import { Cell, EmptyState, IconTile, Section } from '../../ui/layout'
import { CalendarStrip } from './CalendarStrip'
import { MomentRow } from './MomentRow'
import { TEMPLATES, occurrencesOn, pastOccurrences, upcomingGroups } from './model'
import { useToday } from './useToday'

const MONTH_PREF = 'plans-month'
const PAST_FORMS: PluralForms = ['прошедший', 'прошедших', 'прошедших']

/** «Сегодня · ср, 14 октября», «вс, 18 октября · через 4 дня». */
export function dayHeading(day: DayKey, today: DayKey): string {
  const rel = relativeDay(day, today)
  const date = formatDayLong(day, today)
  if (rel === 'сегодня' || rel === 'завтра' || rel === 'вчера') return `${capitalize(rel)} · ${date}`
  return rel ? `${date} · ${rel}` : date
}

/** «Планы»: the week strip, then what is coming, grouped by day. */
export function PlansHome({ active, onConnect }: { active: boolean; onConnect: () => void }) {
  const data = useData()
  const nav = useNav()
  const tg = useTelegram()
  const today = useToday()
  const [selected, setSelected] = useState<DayKey | null>(null)
  const [cursor, setCursor] = useState<DayKey>(today)
  const [expanded, setExpanded] = useState(() => readPref(MONTH_PREF) === '1')
  const [pastOpen, setPastOpen] = useState(false)
  const { moments, refresh } = data

  // Switching to the section picks up what the partner planned meanwhile.
  const wasActive = useRef(active)
  useEffect(() => {
    if (active && !wasActive.current) void refresh('moments')
    wasActive.current = active
  }, [active, refresh])

  const wishes = useMemo(() => new Map<number, Wish>(data.wishes.map((w) => [w.id, w])), [data.wishes])
  const groups = useMemo(() => upcomingGroups(moments, today), [moments, today])
  const past = useMemo(() => pastOccurrences(moments, today), [moments, today])
  const dayItems = useMemo(() => (selected ? occurrencesOn(moments, selected) : []), [moments, selected])

  const add = (date?: DayKey) => {
    tg.haptic.impact('light')
    nav.push({ name: 'moment-form', preset: date ? { date } : undefined })
  }
  const open = (id: number) => {
    tg.haptic.impact('light')
    nav.push({ name: 'moment', id })
  }

  useMainButton(
    active
      ? {
          text: selected && selected >= today ? `Добавить на ${formatDayMonth(selected)}` : 'Добавить момент',
          shine: moments.length === 0,
          onClick: () => add(selected && selected >= today ? selected : undefined),
        }
      : null,
  )

  const select = (day: DayKey) => {
    setSelected((cur) => (cur === day ? null : day))
    setCursor(day)
  }
  const toggle = () => {
    setExpanded((on) => {
      writePref(MONTH_PREF, on ? '0' : '1')
      return !on
    })
    // Folding back shows the week of the chosen day, or this week.
    setCursor(selected ?? today)
  }

  return (
    <div className="plans">
      <CalendarStrip
        moments={moments}
        today={today}
        selected={selected}
        cursor={cursor}
        expanded={expanded}
        onSelect={select}
        onCursor={setCursor}
        onToggle={toggle}
      />

      {selected ? (
        <div className="plans__day" key={selected}>
          <div className="plans__day-bar">
            <h2 className="plans__day-title">{dayHeading(selected, today)}</h2>
            <button type="button" className="plans__close" aria-label="Показать все планы" onClick={() => setSelected(null)}>
              <IconX size={16} strokeWidth={2.6} />
              Все
            </button>
          </div>
          {dayItems.length > 0 ? (
            <div className="section__body plans__list">
              {dayItems.map((o) => (
                <MomentRow
                  key={`${o.moment.id}:${o.start}`}
                  occurrence={o}
                  listedOn={selected}
                  wish={o.moment.wish_id !== null ? wishes.get(o.moment.wish_id) : undefined}
                  onOpen={() => open(o.moment.id)}
                />
              ))}
            </div>
          ) : (
            <p className="plans__free">{selected < today ? 'В этот день ничего не было.' : 'Свободный день — можно что-нибудь придумать ✨'}</p>
          )}
          {selected >= today && (
            <button type="button" className="add-row plans__add" onClick={() => add(selected)}>
              <IconPlus size={18} strokeWidth={2.4} />
              Добавить на {formatDayMonth(selected)}
            </button>
          )}
        </div>
      ) : moments.length === 0 ? (
        <EmptyState
          emoji="🗓️"
          title="Планов пока нет"
          text="Ужин, поездка, годовщина — запишите момент, и бот напомнит о нём вам обоим."
        >
          <div className="plans__templates">
            <ChipGroup label="Начать с шаблона" wrap>
              {TEMPLATES.map((t) => (
                <Chip
                  key={t.label}
                  emoji={t.emoji}
                  action
                  onSelect={() => nav.push({ name: 'moment-form', preset: t.preset })}
                >
                  {t.label}
                </Chip>
              ))}
            </ChipGroup>
          </div>
        </EmptyState>
      ) : (
        <>
          {groups.length === 0 && <p className="plans__free plans__free--top">Впереди пока ничего — самое время что-нибудь запланировать ✨</p>}
          {groups.map((g, i) => (
            <Section
              key={g.day}
              className={g.day === today ? 'plans__group plans__group--today' : 'plans__group'}
              header={dayHeading(g.day, today)}
            >
              <div className="plans__list" style={{ animationDelay: `${Math.min(i, 6) * 30}ms` }}>
                {g.items.map((o) => (
                  <MomentRow
                    key={`${o.moment.id}:${o.start}`}
                    occurrence={o}
                    listedOn={g.day}
                    wish={o.moment.wish_id !== null ? wishes.get(o.moment.wish_id) : undefined}
                    onOpen={() => open(o.moment.id)}
                  />
                ))}
              </div>
            </Section>
          ))}

          {past.length > 0 && (
            <div className="plans__past">
              <button
                type="button"
                className="plans__past-toggle"
                aria-expanded={pastOpen}
                onClick={() => {
                  tg.haptic.selection()
                  setPastOpen((o) => !o)
                }}
              >
                {pastOpen ? 'Скрыть прошедшие' : `Показать ${countOf(past.length, PAST_FORMS)}`}
              </button>
              {pastOpen && (
                <Section className="plans__group plans__group--past" header="Прошедшие">
                  {past.map((o) => (
                    <MomentRow
                      key={`${o.moment.id}:${o.start}`}
                      occurrence={o}
                      showDate
                      wish={o.moment.wish_id !== null ? wishes.get(o.moment.wish_id) : undefined}
                      onOpen={() => open(o.moment.id)}
                    />
                  ))}
                </Section>
              )}
            </div>
          )}
        </>
      )}

      <Section className="plans__connect">
        <Cell
          before={
            <IconTile tone="rose">
              <IconCalendarSync size={18} strokeWidth={2.1} />
            </IconTile>
          }
          title="Календарь Apple"
          subtitle="Наши планы на iPhone, Mac и в часах"
          chevron
          onClick={() => {
            tg.haptic.impact('light')
            onConnect()
          }}
        />
      </Section>
    </div>
  )
}
