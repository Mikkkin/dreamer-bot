import { useMemo } from 'react'
import type { Wish } from '../../api/types'
import { capitalize, formatDayLong, formatDayRange, formatTimeRange, nextOccurrence, relativeDay } from '../../lib/calendar'
import { useData, useMe } from '../../state/data'
import { useNav } from '../../state/nav'
import { useTelegram } from '../../telegram/hooks'
import { IconCalendarPlus } from '../../ui/icons'
import { Cell, Section } from '../../ui/layout'
import { DateTile } from './MomentDetail'
import { momentsForWish, tintOf } from './model'
import { useToday } from './useToday'

/** «В планах» on a wish: the moments planned for it and a way to plan one more. */
export function WishPlans({ wish }: { wish: Wish }) {
  const data = useData()
  const me = useMe()
  const nav = useNav()
  const tg = useTelegram()
  const today = useToday()
  const planned = useMemo(() => momentsForWish(data.moments, wish.id), [data.moments, wish.id])

  const plan = () => {
    tg.haptic.impact('light')
    nav.push({ name: 'moment-form', preset: { title: wish.title, wishId: wish.id } })
  }

  return (
    <Section header="В планах" className="wish-plans">
      {planned.map((m) => {
        const occ = nextOccurrence(m, today)
        const day = occ?.start ?? m.date
        const when = occ && occ.start !== occ.end ? formatDayRange(occ.start, occ.end) : formatDayLong(day, today)
        const rel = occ ? relativeDay(day, today) : 'прошло'
        const time = formatTimeRange(m.time, m.end_time)
        return (
          <Cell
            key={m.id}
            before={<DateTile day={day} tint={tintOf(me, m)} size="small" />}
            title={m.title}
            subtitle={[capitalize(when), time, rel].filter(Boolean).join(' · ')}
            chevron
            onClick={() => {
              tg.haptic.impact('light')
              nav.push({ name: 'moment', id: m.id })
            }}
          />
        )
      })}
      <Cell
        before={<IconCalendarPlus size={22} strokeWidth={2.1} />}
        title={planned.length > 0 ? 'Запланировать ещё' : 'Запланировать'}
        tone="accent"
        onClick={plan}
      />
    </Section>
  )
}
