import type { Wish } from '../../api/types'
import { formatDayMonthShort, formatDayRange, yearsLabel, type DayKey, type Occurrence } from '../../lib/calendar'
import { glueShortWords } from '../../lib/typo'
import { everyone, personSlot, useMe } from '../../state/data'
import { IconBell, IconChevron, IconRepeat, IconSparkles } from '../../ui/icons'
import { Avatar, PairAvatars } from '../../ui/media'
import { forWhomName, tintOf } from './model'

interface MomentRowProps {
  occurrence: Occurrence
  /** The day the row is listed under; a span that started earlier says until when it lasts. */
  listedOn?: DayKey
  /** In the past list the time column carries the day instead. */
  showDate?: boolean
  wish?: Wish
  onOpen: () => void
}

/**
 * One moment in the agenda: the time on the left, «почему» right under the
 * title, and a rail in the colour of whom it is for (the duo gradient when
 * it is for both).
 */
export function MomentRow({ occurrence, listedOn, showDate, wish, onOpen }: MomentRowProps) {
  const me = useMe()
  const { moment, start, end, years } = occurrence
  const tint = tintOf(me, moment)
  const span = start !== end
  const forName = forWhomName(me, moment)
  const ongoing = listedOn !== undefined && start < listedOn

  let when: string
  if (showDate) when = formatDayMonthShort(start)
  else if (moment.time) when = moment.time
  else when = 'весь день'

  return (
    <button type="button" className="moment-row" data-tint={tint} onClick={onOpen}>
      <span className="moment-row__rail" aria-hidden="true" />
      <span className="moment-row__when">
        <span className={moment.time || showDate ? 'moment-row__time num' : 'moment-row__allday'}>{when}</span>
        {!showDate && moment.end_time && <span className="moment-row__until num">{moment.end_time}</span>}
        {showDate && moment.time && <span className="moment-row__until num">{moment.time}</span>}
      </span>
      <span className="moment-row__main">
        <span className="moment-row__title">{glueShortWords(moment.title)}</span>
        {moment.why && <span className="moment-row__why">{moment.why}</span>}
        <span className="moment-row__meta">
          <span className="moment-row__who">
            <span className="moment-row__avatars" aria-hidden="true">
              {moment.for_user === null ? (
                <PairAvatars people={everyone(me).map((p) => ({ name: p.name, slot: personSlot(me, p.id) }))} size={18} />
              ) : (
                <Avatar name={forName} slot={tint === 'a' ? 'a' : 'b'} size={18} />
              )}
            </span>
            <span>{forName}</span>
          </span>
          {span && (
            <span className="moment-row__tag num">{ongoing ? `до ${formatDayMonthShort(end)}` : formatDayRange(start, end)}</span>
          )}
          {moment.repeat === 'yearly' && (
            <span className="moment-row__tag">
              <IconRepeat size={13} strokeWidth={2.4} />
              <span className="visually-hidden">Каждый год</span>
              {yearsLabel(years) && <span className="num">{yearsLabel(years)}</span>}
            </span>
          )}
          {moment.remind !== null && (
            <span className="moment-row__tag">
              <IconBell size={13} strokeWidth={2.4} />
              <span className="visually-hidden">С напоминанием</span>
            </span>
          )}
          {wish && (
            <span className="moment-row__tag moment-row__wish">
              <IconSparkles size={13} strokeWidth={2.4} />
              <span>{wish.title}</span>
            </span>
          )}
        </span>
      </span>
      <span className="moment-row__chevron" aria-hidden="true">
        <IconChevron size={18} strokeWidth={2.2} />
      </span>
    </button>
  )
}
