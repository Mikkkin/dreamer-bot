import { describe, expect, test } from 'bun:test'
import type { Me, Moment } from '../../api/types'
import {
  dotsByDay,
  forWhomName,
  lastFetchText,
  momentEmoji,
  occurrencesOn,
  pastOccurrences,
  reminderText,
  remindOptions,
  tintOf,
  upcomingGroups,
} from './model'

const me: Me = {
  user: { id: 222, name: 'Аня' },
  partners: [{ id: 111, name: 'Дима' }],
  currencies: [],
  default_currency: 'EUR',
  limits: {} as Me['limits'],
  units: [],
}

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
    author: { id: 111, name: 'Дима' },
    ics_url: '',
    created_at: '2026-10-01T10:00:00Z',
    updated_at: '2026-10-01T10:00:00Z',
    ...patch,
  }
}

describe('who it is for', () => {
  test('the lower id is A on both phones, nobody means both', () => {
    expect(tintOf(me, moment(1, { for_user: 111 }))).toBe('a')
    expect(tintOf(me, moment(1, { for_user: 222 }))).toBe('b')
    expect(tintOf(me, moment(1))).toBe('duo')
  })

  test('names', () => {
    expect(forWhomName(me, moment(1))).toBe('Мы оба')
    expect(forWhomName(me, moment(1, { for_user: 111 }))).toBe('Дима')
    expect(forWhomName(me, moment(1, { for_user: 5 }))).toBe('Кто-то')
  })
})

describe('reminders', () => {
  test('«за час» is offered only with a time', () => {
    expect(remindOptions(true).map((o) => o.minutes)).toEqual([null, 0, 1440, 10080])
    expect(remindOptions(false).map((o) => o.minutes)).toEqual([null, 0, 60, 1440, 10080])
  })

  test.each([
    [null, true, 'Без напоминания'],
    [0, true, 'В тот же день, в 9:00'],
    [0, false, 'В момент начала'],
    [60, false, 'За час'],
    [1440, true, 'За день, в 9:00'],
    [1440, false, 'За день'],
    [10080, true, 'За неделю, в 9:00'],
  ] as const)('%p all-day=%p → %p', (remind, allDay, want) => {
    expect(reminderText(remind, allDay)).toBe(want)
  })
})

describe('agenda', () => {
  const today = '2026-10-14'
  const list = [
    moment(1, { date: '2026-10-10', end_date: '2026-10-16', title: 'Отпуск' }),
    moment(2, { date: '2026-10-14', time: '19:00' }),
    moment(3, { date: '2026-10-18' }),
    moment(4, { date: '2026-10-01' }),
    moment(5, { date: '2020-10-15', repeat: 'yearly' }),
    moment(6, { date: '2027-12-01' }),
  ]

  test('groups upcoming days; a trip in progress sits under today', () => {
    const groups = upcomingGroups(list, today)
    expect(groups.map((g) => [g.day, g.items.map((o) => o.moment.id)])).toEqual([
      ['2026-10-14', [1, 2]],
      ['2026-10-15', [5]],
      ['2026-10-18', [3]],
      // A one-off plan more than a year ahead is listed too; the yearly one only once.
      ['2027-12-01', [6]],
    ])
  })

  test('a yearly moment on today is listed once', () => {
    const groups = upcomingGroups([moment(9, { date: '2020-10-14', repeat: 'yearly' })], today)
    expect(groups.map((g) => g.day)).toEqual(['2026-10-14'])
  })

  test('the past is the last year, newest first, without what still lasts', () => {
    expect(pastOccurrences(list, today).map((o) => [o.moment.id, o.start])).toEqual([
      [4, '2026-10-01'],
      [5, '2025-10-15'],
    ])
  })

  test('a selected day lists spans that cover it', () => {
    expect(occurrencesOn(list, '2026-10-12').map((o) => o.moment.id)).toEqual([1])
  })

  test('dots: one per occurrence and day, at most three, in the person colours', () => {
    const crowded = [
      moment(1, { for_user: 111 }),
      moment(2, { for_user: 222 }),
      moment(3),
      moment(4),
      moment(5, { date: '2026-10-19', end_date: '2026-10-20' }),
    ]
    const dots = dotsByDay(crowded, me, '2026-10-12', '2026-10-25')
    expect(dots.get('2026-10-18')).toEqual(['a', 'b', 'duo'])
    expect(dots.get('2026-10-19')).toEqual(['duo'])
    expect(dots.get('2026-10-20')).toEqual(['duo'])
    expect(dots.has('2026-10-21')).toBe(false)
  })
})

test.each([
  ['Наша годовщина', '💍'],
  ['ДР Ани', '🎂'],
  ['Ужин у родителей', '🍝'],
  ['Поездка в Рим', '✈️'],
  ['Стоматолог', '🩺'],
  ['Утренняя пробежка', '🏃'],
  ['Побег из Шоушенка в кино', '🎬'],
  ['Что-то важное', '🗓️'],
])('momentEmoji %p', (title, want) => {
  expect(momentEmoji(title)).toBe(want)
})

test('lastFetchText', () => {
  const now = new Date('2026-10-14T12:00:00Z')
  expect(lastFetchText(null, now)).toStartWith('Ещё не добавлена')
  expect(lastFetchText('2026-10-14T11:59:30Z', now)).toBe('Календарь обновлялся только что')
  expect(lastFetchText('2026-10-14T11:48:00Z', now)).toBe('Календарь обновлялся 12 мин назад')
  expect(lastFetchText('2026-10-14T09:00:00Z', now)).toBe('Календарь обновлялся 3 ч назад')
  expect(lastFetchText('2026-10-01T09:00:00Z', now)).toBe('Календарь обновлялся 1 октября')
  expect(lastFetchText('garbage', now)).toBe('')
})
