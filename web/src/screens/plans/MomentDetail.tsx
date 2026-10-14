import { ApiError } from '../../api/errors'
import type { Moment } from '../../api/types'
import { categoryBackdrop, categoryEmoji } from '../../lib/categoryStyle'
import {
  WEEKDAYS_SHORT,
  capitalize,
  deviceTimeZone,
  formatDayFull,
  formatDayRange,
  formatMonthShort,
  formatTimeRange,
  nextOccurrence,
  parseDay,
  relativeDay,
  weekdayIndex,
  yearsLabel,
  zoneOffsetLabel,
  type DayKey,
  type Occurrence,
} from '../../lib/calendar'
import { formatByline } from '../../lib/format'
import { glueShortWords } from '../../lib/typo'
import { everyone, personSlot, useData, useMe } from '../../state/data'
import { useNav } from '../../state/nav'
import { useStillOnTop } from '../../state/screen'
import { useToast } from '../../state/toast'
import { useMainButton, useTelegram } from '../../telegram/hooks'
import { Backdrop, Sticker } from '../../ui/art'
import { IconBell, IconCalendar, IconCalendarPlus, IconCalendarRange, IconClock, IconExternal, IconRepeat } from '../../ui/icons'
import { Cell, IconTile, Section } from '../../ui/layout'
import { Avatar, PairAvatars } from '../../ui/media'
import { categoryMap, categoryOf } from '../wishes/model'
import { LoadState } from '../shared/LoadState'
import { useEntity } from '../shared/useEntity'
import { forWhomName, momentEmoji, reminderText, tintOf, type Tint } from './model'
import { useToday } from './useToday'

export function MomentDetail({ id }: { id: number }) {
  const data = useData()
  const nav = useNav()
  const lookup = useEntity(data.moments, id, (momentId) => data.api.moment(momentId))
  const moment = lookup.entity

  useMainButton(moment ? { text: 'Изменить', onClick: () => nav.push({ name: 'moment-form', id: moment.id }) } : null)

  if (!moment) return <LoadState lookup={lookup} missingTitle="Момент не найден" missingText="Возможно, его уже удалили." />
  return <MomentView moment={moment} />
}

/** The occurrence the screen is about: the next one, or the last one when it is all in the past. */
function shownOccurrence(moment: Moment, today: DayKey): Occurrence {
  return (
    nextOccurrence(moment, today) ?? {
      moment,
      start: moment.date,
      end: moment.end_date ?? moment.date,
      years: 0,
    }
  )
}

function MomentView({ moment }: { moment: Moment }) {
  const data = useData()
  const me = useMe()
  const nav = useNav()
  const tg = useTelegram()
  const toast = useToast()
  const stillOnTop = useStillOnTop()
  const today = useToday()

  const occ = shownOccurrence(moment, today)
  const tint = tintOf(me, moment)
  const allDay = moment.time === null
  const span = occ.start !== occ.end
  const over = occ.end < today
  const rel = over ? 'прошло' : occ.start <= today && today <= occ.end && span ? 'идёт сейчас' : relativeDay(occ.start, today)
  const first = parseDay(moment.date)
  const wish = moment.wish_id !== null ? data.wishes.find((w) => w.id === moment.wish_id) : undefined
  const otherZone = moment.time !== null && moment.tz !== deviceTimeZone()

  const exportIcs = () => {
    tg.haptic.impact('light')
    tg.openLink(new URL(moment.ics_url, window.location.origin).toString())
  }

  const remove = async () => {
    tg.haptic.notify('warning')
    if (!(await tg.confirm(`Удалить «${moment.title}»?`, 'Удалить'))) return
    try {
      await data.api.deleteMoment(moment.id)
      if (stillOnTop()) nav.pop()
      data.dropMoment(moment.id)
      toast('Удалено', { tone: 'success' })
    } catch (err) {
      tg.haptic.notify('error')
      if (err instanceof ApiError && !err.isAuth) toast(err.message, { tone: 'error' })
    }
  }

  return (
    <article className="detail moment-detail" data-tint={tint}>
      <header className="moment-hero">
        <DateTile day={occ.start} tint={tint} />
        <Sticker emoji={momentEmoji(moment.title)} size={34} tilt={8} className="moment-hero__sticker" />
        <div className="moment-hero__text">
          <p className="detail__overline">{rel || formatDayRange(occ.start, occ.end)}</p>
          <h1 className="detail__title">{glueShortWords(moment.title)}</h1>
          <div className="detail__byline">
            <Avatar name={moment.author.name} slot={personSlot(me, moment.author.id)} />
            <span>{formatByline(moment.author.name, moment.created_at)}</span>
          </div>
        </div>
      </header>

      {moment.why && (
        <Section header="Почему" className="moment-why">
          <p className="prose">{moment.why}</p>
        </Section>
      )}

      <Section header="Когда">
        <Cell
          before={
            <IconTile tone="accent">{span ? <IconCalendarRange size={18} strokeWidth={2.1} /> : <IconCalendar size={18} strokeWidth={2.1} />}</IconTile>
          }
          title={capitalize(span ? formatDayRange(occ.start, occ.end) : formatDayFull(occ.start))}
        />
        <Cell
          before={
            <IconTile tone="violet">
              <IconClock size={18} strokeWidth={2.1} />
            </IconTile>
          }
          title={allDay ? 'Весь день' : formatTimeRange(moment.time, moment.end_time)}
          after={otherZone ? zoneOffsetLabel(moment.tz, new Date(`${occ.start}T12:00:00Z`)) : undefined}
        />
        {moment.repeat === 'yearly' && (
          <Cell
            before={
              <IconTile tone="rose">
                <IconRepeat size={18} strokeWidth={2.1} />
              </IconTile>
            }
            title="Каждый год"
            subtitle={first && occ.years > 0 ? `С ${first.year} года · в этот раз ${yearsLabel(occ.years)}` : 'В этот день каждый год'}
          />
        )}
        <Cell
          before={
            <IconTile tone="amber">
              <IconBell size={18} strokeWidth={2.1} />
            </IconTile>
          }
          title={reminderText(moment.remind, allDay)}
          subtitle={moment.remind !== null ? 'Бот напишет вам обоим' : undefined}
        />
      </Section>

      <Section header="Для кого">
        <Cell
          before={
            <span aria-hidden="true">
              {moment.for_user === null ? (
                <PairAvatars people={everyone(me).map((p) => ({ name: p.name, slot: personSlot(me, p.id) }))} size={26} />
              ) : (
                <Avatar name={forWhomName(me, moment)} slot={tint === 'a' ? 'a' : 'b'} size={26} />
              )}
            </span>
          }
          title={forWhomName(me, moment)}
        />
      </Section>

      {wish && (
        <Section header="Мечта">
          <WishLinkCell wishId={wish.id} onOpen={() => nav.push({ name: 'wish', id: wish.id })} />
        </Section>
      )}

      <Section className="section--actions" footer="Добавит этот момент в Календарь на телефоне. Чтобы видеть все планы, подключите подписку.">
        <Cell
          before={
            <IconTile tone="accent">
              <IconCalendarPlus size={18} strokeWidth={2.1} />
            </IconTile>
          }
          title="В Календарь Apple"
          chevron={<IconExternal size={16} strokeWidth={2.2} />}
          onClick={exportIcs}
        />
      </Section>

      <Section className="section--actions">
        <Cell tone="destructive" title="Удалить момент" onClick={() => void remove()} />
      </Section>
    </article>
  )
}

/** A page-a-day tile: the month on a band of whom it is for, the day big, the weekday below. */
export function DateTile({ day, tint, size = 'hero' }: { day: DayKey; tint: Tint; size?: 'hero' | 'small' }) {
  const d = parseDay(day)
  return (
    <span className={`date-tile date-tile--${size}`} data-tint={tint} aria-hidden="true">
      <span className="date-tile__month">{formatMonthShort(day)}</span>
      <span className="date-tile__day num">{d?.day}</span>
      <span className="date-tile__weekday">{WEEKDAYS_SHORT[weekdayIndex(day)]}</span>
    </span>
  )
}

/** The wish a moment is planned for, with the wish's own cover art. */
function WishLinkCell({ wishId, onOpen }: { wishId: number; onOpen: () => void }) {
  const data = useData()
  const wish = data.wishes.find((w) => w.id === wishId)
  if (!wish) return null
  const category = categoryOf(wish, categoryMap(data.categories))
  return (
    <Cell
      before={
          <span className="emoji-tile">
            <Backdrop emoji={categoryEmoji(category)} {...categoryBackdrop(category)} size="tile" />
          </span>
        }
      title={wish.title}
      subtitle={category ? category.name : undefined}
      chevron
      onClick={onOpen}
    />
  )
}
