// Civil dates of the shared calendar. A moment's day is a "YYYY-MM-DD" string
// without a time zone, so it falls on the same day on both phones; its time is
// the wall clock of the moment's own zone and is shown as written. Day
// arithmetic runs on UTC midnights, where every day is exactly 24 hours long.

import type { Moment } from '../api/types'
import { countOf, type PluralForms } from './format'

export type DayKey = string

export interface CivilDate {
  year: number
  /** 1…12 */
  month: number
  day: number
}

const DAY_MS = 86_400_000
const DAY_RE = /^(\d{4})-(\d{2})-(\d{2})$/

export const DAY_FORMS: PluralForms = ['день', 'дня', 'дней']
export const YEAR_FORMS: PluralForms = ['год', 'года', 'лет']

/** Monday first, as on Russian calendars. Written out: engines disagree on the case Intl gives them. */
export const WEEKDAYS_SHORT: readonly string[] = ['пн', 'вт', 'ср', 'чт', 'пт', 'сб', 'вс']
const WEEKDAYS_LONG: readonly string[] = ['понедельник', 'вторник', 'среда', 'четверг', 'пятница', 'суббота', 'воскресенье']

export function isLeapYear(year: number): boolean {
  return (year % 4 === 0 && year % 100 !== 0) || year % 400 === 0
}

export function daysInMonth(year: number, month: number): number {
  return new Date(Date.UTC(year, month, 0)).getUTCDate()
}

/** Parses a real calendar date; anything else (2026-02-30, 26-1-1) is null. */
export function parseDay(key: string): CivilDate | null {
  const m = DAY_RE.exec(key)
  if (!m) return null
  const year = Number(m[1])
  const month = Number(m[2])
  const day = Number(m[3])
  if (month < 1 || month > 12 || day < 1 || day > daysInMonth(year, month)) return null
  return { year, month, day }
}

export function isDayKey(key: string): boolean {
  return parseDay(key) !== null
}

export function toDayKey({ year, month, day }: CivilDate): DayKey {
  return `${String(year).padStart(4, '0')}-${String(month).padStart(2, '0')}-${String(day).padStart(2, '0')}`
}

function epochDay(key: DayKey): number {
  const d = parseDay(key)
  if (!d) throw new RangeError(`not a calendar date: ${key}`)
  return Date.UTC(d.year, d.month - 1, d.day) / DAY_MS
}

function fromEpochDay(n: number): DayKey {
  const d = new Date(n * DAY_MS)
  return toDayKey({ year: d.getUTCFullYear(), month: d.getUTCMonth() + 1, day: d.getUTCDate() })
}

/** The UTC midnight of a day, for Intl formatting with timeZone "UTC". */
function utcDate(key: DayKey): Date {
  return new Date(epochDay(key) * DAY_MS)
}

/** Today on this device. */
export function todayKey(now: Date = new Date()): DayKey {
  return toDayKey({ year: now.getFullYear(), month: now.getMonth() + 1, day: now.getDate() })
}

export function addDays(key: DayKey, n: number): DayKey {
  return fromEpochDay(epochDay(key) + n)
}

/** Whole days from `from` to `to` (negative when `to` is earlier). */
export function daysBetween(from: DayKey, to: DayKey): number {
  return epochDay(to) - epochDay(from)
}

/** 0 = Monday … 6 = Sunday. */
export function weekdayIndex(key: DayKey): number {
  return (utcDate(key).getUTCDay() + 6) % 7
}

/** Monday … Sunday of the week that contains the day. */
export function weekOf(key: DayKey): DayKey[] {
  const monday = addDays(key, -weekdayIndex(key))
  return Array.from({ length: 7 }, (_, i) => addDays(monday, i))
}

/** The weeks (Monday first) that cover a month, including the neighbours' days at the edges. */
export function monthWeeks(year: number, month: number): DayKey[][] {
  const first = toDayKey({ year, month, day: 1 })
  const last = toDayKey({ year, month, day: daysInMonth(year, month) })
  const weeks: DayKey[][] = []
  for (let monday = weekOf(first)[0] ?? first; daysBetween(monday, last) >= 0; monday = addDays(monday, 7)) {
    weeks.push(weekOf(monday))
  }
  return weeks
}

export function shiftMonth(year: number, month: number, delta: number): { year: number; month: number } {
  const index = year * 12 + (month - 1) + delta
  return { year: Math.floor(index / 12), month: (index % 12) + 1 }
}

/** The day of a yearly moment in a given year: 29 February falls on the 28th in common years. */
export function anniversaryIn(first: CivilDate, year: number): DayKey {
  const day = Math.min(first.day, daysInMonth(year, first.month))
  return toDayKey({ year, month: first.month, day })
}

export interface Occurrence {
  moment: Moment
  /** First day of this occurrence. */
  start: DayKey
  /** Last day (inclusive); the same as start unless the moment spans several days. */
  end: DayKey
  /** Years since the first occurrence: 0 for one-off moments and the first time. */
  years: number
}

/** Sorts like the server: by day, all-day before timed, by time, then by id. */
export function compareOccurrences(a: Occurrence, b: Occurrence): number {
  if (a.start !== b.start) return a.start < b.start ? -1 : 1
  const ta = a.moment.time ?? ''
  const tb = b.moment.time ?? ''
  if (ta !== tb) return ta < tb ? -1 : 1
  return a.moment.id - b.moment.id
}

/** Every occurrence that overlaps [from, to] (both inclusive), yearly moments expanded. */
export function occurrencesBetween(moments: readonly Moment[], from: DayKey, to: DayKey): Occurrence[] {
  const out: Occurrence[] = []
  const fromYear = parseDay(from)?.year
  const toYear = parseDay(to)?.year
  if (fromYear === undefined || toYear === undefined || from > to) return out
  for (const moment of moments) {
    const first = parseDay(moment.date)
    if (!first) continue
    const span = moment.end_date && isDayKey(moment.end_date) ? Math.max(0, daysBetween(moment.date, moment.end_date)) : 0
    const push = (start: DayKey, years: number) => {
      const end = addDays(start, span)
      if (start <= to && end >= from) out.push({ moment, start, end, years })
    }
    if (moment.repeat !== 'yearly') {
      push(moment.date, 0)
      continue
    }
    // A span reaching into `from` may have started the year before.
    for (let year = Math.max(first.year, fromYear - 1); year <= toYear; year++) {
      push(anniversaryIn(first, year), year - first.year)
    }
  }
  return out.sort(compareOccurrences)
}

/** The next occurrence that has not ended before `today`, or null. */
export function nextOccurrence(moment: Moment, today: DayKey): Occurrence | null {
  const last = moment.end_date ?? moment.date
  // A year ahead always holds the next yearly occurrence, unless the series only starts later.
  const yearAhead = addDays(today, 366)
  const horizon = moment.repeat === 'yearly' && yearAhead > last ? yearAhead : last
  if (horizon < today) return null
  return occurrencesBetween([moment], today, horizon)[0] ?? null
}

/** «сегодня», «завтра», «через 4 дня», «3 дня назад»; "" for days further than two months away. */
export function relativeDay(key: DayKey, today: DayKey): string {
  const n = daysBetween(today, key)
  switch (n) {
    case 0:
      return 'сегодня'
    case 1:
      return 'завтра'
    case 2:
      return 'послезавтра'
    case -1:
      return 'вчера'
    case 7:
      return 'через неделю'
  }
  if (n > 2 && n <= 60) return `через ${countOf(n, DAY_FORMS)}`
  if (n < -1 && n >= -60) return `${countOf(-n, DAY_FORMS)} назад`
  return ''
}

export function capitalize(s: string): string {
  return s ? s.charAt(0).toLocaleUpperCase('ru') + s.slice(1) : s
}

const fmtDayMonth = new Intl.DateTimeFormat('ru-RU', { day: 'numeric', month: 'long', timeZone: 'UTC' })
const fmtDayMonthShort = new Intl.DateTimeFormat('ru-RU', { day: 'numeric', month: 'short', timeZone: 'UTC' })
const fmtMonth = new Intl.DateTimeFormat('ru-RU', { month: 'long', timeZone: 'UTC' })
const fmtMonthShort = new Intl.DateTimeFormat('ru-RU', { month: 'short', timeZone: 'UTC' })

/** «сб, 18 октября», with the year when it is not this year's. */
export function formatDayLong(key: DayKey, today: DayKey): string {
  const year = key.slice(0, 4) === today.slice(0, 4) ? '' : ` ${Number(key.slice(0, 4))}`
  return `${WEEKDAYS_SHORT[weekdayIndex(key)]}, ${formatDayMonth(key)}${year}`
}

/** «суббота, 18 октября 2026» */
export function formatDayFull(key: DayKey): string {
  return `${WEEKDAYS_LONG[weekdayIndex(key)]}, ${formatDayMonth(key)} ${Number(key.slice(0, 4))}`
}

/** «18 октября» */
export function formatDayMonth(key: DayKey): string {
  return fmtDayMonth.format(utcDate(key))
}

/** «18 окт.» */
export function formatDayMonthShort(key: DayKey): string {
  return fmtDayMonthShort.format(utcDate(key))
}

/** «Октябрь 2026» (the standalone month name). */
export function formatMonthTitle(year: number, month: number): string {
  const name = fmtMonth.format(new Date(Date.UTC(year, month - 1, 1)))
  return `${capitalize(name)} ${year}`
}

/** «окт.»: the short month for a calendar tile. */
export function formatMonthShort(key: DayKey): string {
  return fmtMonthShort.format(utcDate(key)).replace('.', '')
}

/** «18–25 октября», «30 сентября – 2 октября». */
export function formatDayRange(start: DayKey, end: DayKey): string {
  if (start === end) return formatDayMonth(start)
  if (start.slice(0, 7) === end.slice(0, 7)) return `${Number(start.slice(8))}–${formatDayMonth(end)}`
  return `${formatDayMonth(start)} – ${formatDayMonth(end)}`
}

/** «19:00», «19:00–21:00»; "" for an all-day moment. */
export function formatTimeRange(time: string | null, endTime: string | null): string {
  if (!time) return ''
  return endTime ? `${time}–${endTime}` : time
}

/** This device's IANA zone, sent with a new moment so its time keeps meaning the same wall clock. */
export function deviceTimeZone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC'
  } catch {
    return 'UTC'
  }
}

/** «GMT+3»: how a zone other than the device's is pointed out next to a time. */
export function zoneOffsetLabel(zone: string, at: Date = new Date()): string {
  try {
    const parts = new Intl.DateTimeFormat('ru-RU', { timeZone: zone, timeZoneName: 'shortOffset' }).formatToParts(at)
    return parts.find((p) => p.type === 'timeZoneName')?.value ?? zone
  } catch {
    return zone
  }
}

/** The coming Saturday (today when it is Saturday). */
export function upcomingSaturday(today: DayKey): DayKey {
  return addDays(today, (5 - weekdayIndex(today) + 7) % 7)
}

/** «3 года» since the first occurrence; "" for the first time. */
export function yearsLabel(years: number): string {
  return years > 0 ? countOf(years, YEAR_FORMS) : ''
}

/** The server's order: by first day, all-day before timed, by time, then by id. */
export function sortMoments(list: readonly Moment[]): Moment[] {
  return [...list].sort(
    (a, b) =>
      (a.date < b.date ? -1 : a.date > b.date ? 1 : 0) ||
      ((a.time ?? '') < (b.time ?? '') ? -1 : (a.time ?? '') > (b.time ?? '') ? 1 : 0) ||
      a.id - b.id,
  )
}
