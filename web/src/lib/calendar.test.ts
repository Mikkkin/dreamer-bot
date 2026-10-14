import { describe, expect, test } from 'bun:test'
import type { Moment } from '../api/types'
import {
  addDays,
  anniversaryIn,
  daysBetween,
  formatDayFull,
  formatDayLong,
  formatDayRange,
  formatMonthTitle,
  formatTimeRange,
  monthWeeks,
  nextOccurrence,
  occurrencesBetween,
  parseDay,
  relativeDay,
  shiftMonth,
  sortMoments,
  todayKey,
  upcomingSaturday,
  weekdayIndex,
  weekOf,
  yearsLabel,
} from './calendar'

const plain = (s: string) => s.replace(/\s/gu, ' ')

function moment(id: number, patch: Partial<Moment> = {}): Moment {
  return {
    id,
    title: `m${id}`,
    why: '',
    date: '2026-10-18',
    end_date: null,
    time: null,
    end_time: null,
    tz: 'Europe/Amsterdam',
    repeat: 'none',
    remind: null,
    for_user: null,
    wish_id: null,
    author: { id: 1, name: 'Дима' },
    ics_url: '',
    created_at: '2026-10-01T10:00:00Z',
    updated_at: '2026-10-01T10:00:00Z',
    ...patch,
  }
}

describe('parseDay', () => {
  test.each([
    ['2026-10-18', { year: 2026, month: 10, day: 18 }],
    ['2024-02-29', { year: 2024, month: 2, day: 29 }],
    ['2000-02-29', { year: 2000, month: 2, day: 29 }],
  ])('%p', (key, want) => {
    expect(parseDay(key)).toEqual(want)
  })

  test.each(['2026-02-29', '1900-02-29', '2026-13-01', '2026-00-10', '2026-04-31', '26-10-18', '2026-1-18', '2026-10-18T00:00', ''])(
    'rejects %p',
    (key) => {
      expect(parseDay(key)).toBeNull()
    },
  )
})

describe('day arithmetic', () => {
  test('crosses months, years and DST weekends without drifting', () => {
    expect(addDays('2026-10-24', 2)).toBe('2026-10-26')
    expect(addDays('2026-03-28', 2)).toBe('2026-03-30')
    expect(addDays('2026-12-31', 1)).toBe('2027-01-01')
    expect(addDays('2024-02-28', 1)).toBe('2024-02-29')
    expect(addDays('2026-01-01', -1)).toBe('2025-12-31')
    expect(daysBetween('2026-10-14', '2026-10-18')).toBe(4)
    expect(daysBetween('2026-10-18', '2026-10-14')).toBe(-4)
  })

  test('weeks start on Monday', () => {
    expect(weekdayIndex('2026-10-12')).toBe(0)
    expect(weekdayIndex('2026-10-18')).toBe(6)
    expect(weekOf('2026-10-14')).toEqual([
      '2026-10-12',
      '2026-10-13',
      '2026-10-14',
      '2026-10-15',
      '2026-10-16',
      '2026-10-17',
      '2026-10-18',
    ])
  })

  test('a month grid covers the whole month in full weeks', () => {
    const weeks = monthWeeks(2026, 10)
    expect(weeks).toHaveLength(5)
    expect(weeks[0]?.[0]).toBe('2026-09-28')
    expect(weeks.at(-1)?.[6]).toBe('2026-11-01')
    // February 2027 starts on a Monday and fits in exactly four weeks.
    expect(monthWeeks(2027, 2)).toHaveLength(4)
    // March 2026 starts on a Sunday: six rows.
    expect(monthWeeks(2026, 3)).toHaveLength(6)
  })

  test('shiftMonth wraps years both ways', () => {
    expect(shiftMonth(2026, 12, 1)).toEqual({ year: 2027, month: 1 })
    expect(shiftMonth(2026, 1, -1)).toEqual({ year: 2025, month: 12 })
    expect(shiftMonth(2026, 10, -22)).toEqual({ year: 2024, month: 12 })
  })

  test('todayKey uses the device calendar day', () => {
    expect(todayKey(new Date(2026, 9, 14, 23, 59))).toBe('2026-10-14')
    expect(todayKey(new Date(2026, 0, 1, 0, 0))).toBe('2026-01-01')
  })

  test('upcomingSaturday', () => {
    expect(upcomingSaturday('2026-10-14')).toBe('2026-10-17')
    expect(upcomingSaturday('2026-10-17')).toBe('2026-10-17')
    expect(upcomingSaturday('2026-10-18')).toBe('2026-10-24')
  })
})

describe('yearly moments', () => {
  test('29 February falls on the 28th in common years', () => {
    const first = { year: 2024, month: 2, day: 29 }
    expect(anniversaryIn(first, 2025)).toBe('2025-02-28')
    expect(anniversaryIn(first, 2028)).toBe('2028-02-29')
  })

  test('occurrences are expanded per year with the years since the first one', () => {
    const m = moment(1, { date: '2023-10-20', repeat: 'yearly' })
    const got = occurrencesBetween([m], '2025-01-01', '2027-12-31')
    expect(got.map((o) => [o.start, o.years])).toEqual([
      ['2025-10-20', 2],
      ['2026-10-20', 3],
      ['2027-10-20', 4],
    ])
  })

  test('never before the first occurrence', () => {
    const m = moment(1, { date: '2026-10-20', repeat: 'yearly' })
    expect(occurrencesBetween([m], '2020-01-01', '2026-12-31').map((o) => o.start)).toEqual(['2026-10-20'])
  })

  test('a span across New Year is found from the next year', () => {
    const m = moment(1, { date: '2025-12-30', end_date: '2026-01-02', repeat: 'yearly' })
    expect(occurrencesBetween([m], '2027-01-01', '2027-01-05').map((o) => [o.start, o.end])).toEqual([['2026-12-30', '2027-01-02']])
  })

  test('nextOccurrence finds a series that starts more than a year ahead', () => {
    const m = moment(1, { date: '2028-05-01', repeat: 'yearly' })
    expect(nextOccurrence(m, '2026-10-14')?.start).toBe('2028-05-01')
  })

  test('nextOccurrence skips the ones that are over', () => {
    const m = moment(1, { date: '2024-02-29', repeat: 'yearly' })
    expect(nextOccurrence(m, '2026-03-01')?.start).toBe('2027-02-28')
    expect(nextOccurrence(m, '2026-02-28')?.start).toBe('2026-02-28')
  })
})

describe('one-off moments', () => {
  test('a multi-day span overlaps the range it touches', () => {
    const trip = moment(1, { date: '2026-10-10', end_date: '2026-10-16' })
    expect(occurrencesBetween([trip], '2026-10-14', '2026-10-14')).toHaveLength(1)
    expect(occurrencesBetween([trip], '2026-10-17', '2026-10-20')).toHaveLength(0)
  })

  test('nextOccurrence is null once it is over, the moment while it lasts', () => {
    const trip = moment(1, { date: '2026-10-10', end_date: '2026-10-16' })
    expect(nextOccurrence(trip, '2026-10-16')?.start).toBe('2026-10-10')
    expect(nextOccurrence(trip, '2026-10-17')).toBeNull()
  })

  test('order: day, all-day first, time, id', () => {
    const list = [
      moment(4, { time: '19:00' }),
      moment(3, { time: '09:30' }),
      moment(2),
      moment(1, { date: '2026-10-19' }),
      moment(5, { time: '09:30' }),
    ]
    expect(occurrencesBetween(list, '2026-10-01', '2026-10-31').map((o) => o.moment.id)).toEqual([2, 3, 5, 4, 1])
    expect(sortMoments(list).map((m) => m.id)).toEqual([2, 3, 5, 4, 1])
  })
})

describe('labels', () => {
  test.each([
    ['2026-10-14', 'сегодня'],
    ['2026-10-15', 'завтра'],
    ['2026-10-16', 'послезавтра'],
    ['2026-10-13', 'вчера'],
    ['2026-10-18', 'через 4 дня'],
    ['2026-10-19', 'через 5 дней'],
    ['2026-10-21', 'через неделю'],
    ['2026-11-14', 'через 31 день'],
    ['2026-10-11', '3 дня назад'],
    ['2027-01-01', ''],
  ])('relativeDay %p', (key, want) => {
    expect(relativeDay(key, '2026-10-14')).toBe(want)
  })

  test('formatDayLong adds the year only for another year', () => {
    expect(plain(formatDayLong('2026-10-17', '2026-10-14'))).toBe('сб, 17 октября')
    expect(plain(formatDayLong('2027-01-02', '2026-10-14'))).toBe('сб, 2 января 2027')
    expect(plain(formatDayFull('2026-10-18'))).toBe('воскресенье, 18 октября 2026')
  })

  test('formatDayRange', () => {
    expect(plain(formatDayRange('2026-10-18', '2026-10-25'))).toBe('18–25 октября')
    expect(plain(formatDayRange('2026-09-30', '2026-10-02'))).toBe('30 сентября – 2 октября')
    expect(plain(formatDayRange('2026-10-18', '2026-10-18'))).toBe('18 октября')
  })

  test('formatMonthTitle uses the standalone month name', () => {
    expect(formatMonthTitle(2026, 10)).toBe('Октябрь 2026')
    expect(formatMonthTitle(2027, 5)).toBe('Май 2027')
  })

  test('formatTimeRange and yearsLabel', () => {
    expect(formatTimeRange('19:00', '21:30')).toBe('19:00–21:30')
    expect(formatTimeRange('19:00', null)).toBe('19:00')
    expect(formatTimeRange(null, null)).toBe('')
    expect(yearsLabel(0)).toBe('')
    expect(yearsLabel(1)).toBe('1 год')
    expect(yearsLabel(3)).toBe('3 года')
    expect(yearsLabel(25)).toBe('25 лет')
  })
})
