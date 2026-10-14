import type { Me, Moment } from '../../api/types'
import { addDays, compareOccurrences, occurrencesBetween, type DayKey, type Occurrence } from '../../lib/calendar'
import { formatDay } from '../../lib/format'
import { foldText } from '../../lib/search'

/** Whose colour a moment wears: person A, person B, or the duo gradient when it is for both. */
export type Tint = 'a' | 'b' | 'duo'

/** Same slots as personSlot: the lower Telegram id is "A" on both phones. */
export function tintOf(me: Me, moment: Moment): Tint {
  if (moment.for_user === null) return 'duo'
  const ids = [me.user.id, ...me.partners.map((p) => p.id)].sort((x, y) => x - y)
  return ids.indexOf(moment.for_user) === 0 ? 'a' : 'b'
}

/** «Мы оба», or the name of the one person it is for. */
export function forWhomName(me: Me, moment: Moment): string {
  if (moment.for_user === null) return 'Мы оба'
  return [me.user, ...me.partners].find((p) => p.id === moment.for_user)?.name ?? 'Кто-то'
}

export interface RemindOption {
  minutes: number | null
  label: string
}

/** Choices in the form; «за час» only makes sense for a moment with a time. */
export function remindOptions(allDay: boolean): RemindOption[] {
  return [
    { minutes: null, label: 'Нет' },
    { minutes: 0, label: allDay ? 'В тот же день' : 'В начале' },
    ...(allDay ? [] : [{ minutes: 60, label: 'За час' }]),
    { minutes: 1440, label: 'За день' },
    { minutes: 10080, label: 'За неделю' },
  ]
}

/** Spelled out for the detail screen; all-day reminders arrive at 9:00. */
export function reminderText(remind: number | null, allDay: boolean): string {
  const at = allDay ? ', в 9:00' : ''
  switch (remind) {
    case null:
      return 'Без напоминания'
    case 0:
      return allDay ? 'В тот же день, в 9:00' : 'В момент начала'
    case 60:
      return 'За час'
    case 1440:
      return `За день${at}`
    case 10080:
      return `За неделю${at}`
    default:
      return `За ${remind} мин`
  }
}

export interface DayGroup {
  day: DayKey
  items: Occurrence[]
}

/** How far ahead yearly moments are listed: 365 days in all, so each appears once. */
export const AGENDA_DAYS = 364
/** The last day a moment may have (the server's year limit). */
const LAST_DAY = '2100-12-31'

/**
 * Upcoming occurrences grouped by day: the next year of yearly moments and
 * every one-off moment still ahead, however far. A trip that has already
 * started sits under today, so what is happening now is always at the top.
 */
export function upcomingGroups(moments: readonly Moment[], today: DayKey, days = AGENDA_DAYS): DayGroup[] {
  const yearly = moments.filter((m) => m.repeat === 'yearly')
  const once = moments.filter((m) => m.repeat !== 'yearly')
  const groups = new Map<DayKey, Occurrence[]>()
  for (const o of [...occurrencesBetween(yearly, today, addDays(today, days)), ...occurrencesBetween(once, today, LAST_DAY)]) {
    const day = o.start < today ? today : o.start
    const list = groups.get(day)
    if (list) list.push(o)
    else groups.set(day, [o])
  }
  return [...groups.entries()]
    .sort(([a], [b]) => (a < b ? -1 : 1))
    .map(([day, items]) => ({ day, items: items.sort(compareOccurrences) }))
}

/** Occurrences that ended within the last year, the most recent first. */
export function pastOccurrences(moments: readonly Moment[], today: DayKey, days = 365): Occurrence[] {
  return occurrencesBetween(moments, addDays(today, -days), addDays(today, -1))
    .filter((o) => o.end < today)
    .sort((a, b) => compareOccurrences(b, a))
}

/** Everything that happens on one day, spans included. */
export function occurrencesOn(moments: readonly Moment[], day: DayKey): Occurrence[] {
  return occurrencesBetween(moments, day, day)
}

/** Up to three coloured dots per day for the calendar strip. */
export function dotsByDay(moments: readonly Moment[], me: Me, from: DayKey, to: DayKey): Map<DayKey, Tint[]> {
  const dots = new Map<DayKey, Tint[]>()
  for (const o of occurrencesBetween(moments, from, to)) {
    const tint = tintOf(me, o.moment)
    for (let day = o.start < from ? from : o.start; day <= o.end && day <= to; day = addDays(day, 1)) {
      const list = dots.get(day) ?? []
      if (list.length < 3) list.push(tint)
      dots.set(day, list)
    }
  }
  return dots
}

/** The moments planned for a wish, nearest first. */
export function momentsForWish(moments: readonly Moment[], wishId: number): Moment[] {
  return moments.filter((m) => m.wish_id === wishId)
}

/** What a new moment starts from: a day picked in the calendar, a template or a wish. */
export interface MomentPreset {
  date?: string
  title?: string
  wishId?: number
  /** A start time turns «Указать время» on. */
  time?: string
  yearly?: boolean
  multiDay?: boolean
}

export interface Template {
  emoji: string
  label: string
  preset: MomentPreset
}

/** One-tap starts in the empty state. */
export const TEMPLATES: readonly Template[] = [
  { emoji: '🍝', label: 'Ужин', preset: { title: 'Ужин вдвоём', time: '19:00' } },
  { emoji: '✈️', label: 'Поездка', preset: { title: 'Поездка', multiDay: true } },
  { emoji: '💍', label: 'Годовщина', preset: { title: 'Наша годовщина', yearly: true } },
  { emoji: '🎂', label: 'День рождения', preset: { title: 'День рождения', yearly: true } },
]

/** JavaScript's \b only knows ASCII letters; these guard Cyrillic word edges (as in recipeEmoji). */
const B = '(?:^|[^а-я])'
const E = '(?![а-я])'

const EMOJI: readonly (readonly [RegExp, string])[] = [
  [new RegExp(`годовщин|свадьб|${B}помолвк`), '💍'],
  [new RegExp(`рождени|${B}др${E}|юбиле`), '🎂'],
  [/поездк|путешеств|отпуск|самолет|рейс|перелет|аэропорт|отел/, '✈️'],
  [/ужин|обед|завтрак|ресторан|кафе|бранч/, '🍝'],
  [/врач|доктор|стоматолог|зубн|анализ|больниц|клиник|прием/, '🩺'],
  [/кино|фильм|сериал/, '🎬'],
  [/концерт|музык|фестивал/, '🎵'],
  [/театр|спектакл|балет|опер/, '🎭'],
  [new RegExp(`трениров|спорт|${B}йог|${B}бег${E}|пробежк|бассейн|марафон`), '🏃'],
  [/новый год|рождеств|праздник|вечеринк/, '🎉'],
  [/переезд|ремонт|квартир/, '🏡'],
  [/свидани|романтик/, '💞'],
  [/подар/, '🎁'],
  [/экзамен|защит|сессия|диплом|учеб/, '🎓'],
  [/работ|дедлайн|встреч|созвон/, '💼'],
]

export const DEFAULT_MOMENT_EMOJI = '🗓️'

/** A sticker for the detail screen, picked from words in the title. */
export function momentEmoji(title: string): string {
  const t = foldText(title)
  for (const [re, emoji] of EMOJI) if (re.test(t)) return emoji
  return DEFAULT_MOMENT_EMOJI
}

/** The footer of the subscription: when a calendar app last fetched it. */
export function lastFetchText(iso: string | null, now: Date = new Date()): string {
  if (!iso) return 'Ещё не добавлена ни на одно устройство — откройте её в Календаре.'
  const at = new Date(iso)
  if (Number.isNaN(at.getTime())) return ''
  const minutes = Math.floor((now.getTime() - at.getTime()) / 60_000)
  if (minutes < 2) return 'Календарь обновлялся только что'
  if (minutes < 60) return `Календарь обновлялся ${minutes} мин назад`
  if (minutes < 24 * 60) return `Календарь обновлялся ${Math.floor(minutes / 60)} ч назад`
  return `Календарь обновлялся ${formatDay(iso, now)}`
}
