import { useMemo, useState } from 'react'
import { ApiError } from '../../api/errors'
import type { Me, Moment, MomentInput } from '../../api/types'
import { categoryBackdrop, categoryEmoji } from '../../lib/categoryStyle'
import {
  addDays,
  daysBetween,
  deviceTimeZone,
  formatDayLong,
  isDayKey,
  upcomingSaturday,
  type DayKey,
} from '../../lib/calendar'
import { everyone, personSlot, useData, useMe } from '../../state/data'
import { useNav } from '../../state/nav'
import { useStillOnTop } from '../../state/screen'
import { useToast } from '../../state/toast'
import { useMainButton, useTelegram } from '../../telegram/hooks'
import { Backdrop } from '../../ui/art'
import { DatePill, TimePill } from '../../ui/datetime'
import { Chip, ChipGroup, SwitchRow } from '../../ui/controls'
import { TextArea, TextField, charCount } from '../../ui/fields'
import { IconCalendar, IconCalendarRange, IconClear, IconClock, IconRepeat, IconSparkles } from '../../ui/icons'
import { Cell, IconTile, Section } from '../../ui/layout'
import { Avatar, PairAvatars } from '../../ui/media'
import { dismissKeyboard, fieldOf, useLeaveGuard, type FieldErrors } from '../shared/forms'
import { LoadState } from '../shared/LoadState'
import { useEntity } from '../shared/useEntity'
import { categoryMap, categoryOf } from '../wishes/model'
import { remindOptions, type MomentPreset } from './model'
import { useToday } from './useToday'
import { WishPickSheet } from './WishPickSheet'

interface Fields {
  title: string
  date: DayKey
  timed: boolean
  time: string
  /** "" = no end time. */
  endTime: string
  multiDay: boolean
  endDate: DayKey
  yearly: boolean
  remind: number | null
  forUser: number | null
  wishId: number | null
  why: string
}

const FIELD_KEYS = ['title', 'why', 'date', 'end_date', 'time', 'end_time', 'tz', 'repeat', 'remind', 'for_user', 'wish_id'] as const
type FieldKey = (typeof FIELD_KEYS)[number]

/** Which error an edit of a field clears. */
const ERROR_OF: Readonly<Record<keyof Fields, FieldKey>> = {
  title: 'title',
  date: 'date',
  timed: 'time',
  time: 'time',
  endTime: 'end_time',
  multiDay: 'end_date',
  endDate: 'end_date',
  yearly: 'repeat',
  remind: 'remind',
  forUser: 'for_user',
  wishId: 'wish_id',
  why: 'why',
}

/** Days after the first one an all-day moment may last: 365 days in all, as on the server. */
const MAX_SPAN_DAYS = 364
const DEFAULT_TIME = '19:00'
const DEFAULT_REMIND = 1440

function initialFields(moment: Moment | null, preset: MomentPreset | undefined, today: DayKey): Fields {
  if (moment) {
    return {
      title: moment.title,
      date: moment.date,
      timed: moment.time !== null,
      time: moment.time ?? DEFAULT_TIME,
      endTime: moment.end_time ?? '',
      multiDay: moment.end_date !== null,
      endDate: moment.end_date ?? addDays(moment.date, 1),
      yearly: moment.repeat === 'yearly',
      remind: moment.remind,
      forUser: moment.for_user,
      wishId: moment.wish_id,
      why: moment.why,
    }
  }
  const date = preset?.date && isDayKey(preset.date) ? preset.date : today
  return {
    title: preset?.title ?? '',
    date,
    timed: preset?.time !== undefined,
    time: preset?.time ?? DEFAULT_TIME,
    endTime: '',
    multiDay: preset?.multiDay ?? false,
    endDate: addDays(date, 2),
    yearly: preset?.yearly ?? false,
    remind: DEFAULT_REMIND,
    forUser: null,
    wishId: preset?.wishId ?? null,
    why: '',
  }
}

export function MomentForm({ id, preset }: { id?: number; preset?: MomentPreset }) {
  const data = useData()
  const lookup = useEntity(data.moments, id ?? null, (momentId) => data.api.moment(momentId))
  if (id === undefined) return <MomentFormBody moment={null} preset={preset} />
  if (!lookup.entity) return <LoadState lookup={lookup} missingTitle="Момент не найден" missingText="Возможно, его уже удалили." />
  return <MomentFormBody moment={lookup.entity} preset={undefined} />
}

function MomentFormBody({ moment, preset }: { moment: Moment | null; preset: MomentPreset | undefined }) {
  const data = useData()
  const me = useMe()
  const nav = useNav()
  const tg = useTelegram()
  const toast = useToast()
  const today = useToday()
  const stillOnTop = useStillOnTop()
  const { limits } = me
  const isEdit = moment !== null

  const [initial] = useState(() => initialFields(moment, preset, today))
  const [fields, setFields] = useState(initial)
  const [errors, setErrors] = useState<FieldErrors<FieldKey>>({})
  const [shake, setShake] = useState(0)
  const [saving, setSaving] = useState(false)
  const [savedId, setSavedId] = useState<number | null>(moment?.id ?? null)
  const [pickOpen, setPickOpen] = useState(false)

  const set = <K extends keyof Fields>(key: K, value: Fields[K]) => {
    setFields((f) => ({ ...f, [key]: value }))
    const errorKey = ERROR_OF[key]
    setErrors((e) => (e[errorKey] ? { ...e, [errorKey]: undefined } : e))
  }

  const dirty = useMemo(() => JSON.stringify(fields) !== JSON.stringify(initial), [fields, initial])
  useLeaveGuard(dirty, saving)

  const fail = (next: FieldErrors<FieldKey>) => {
    setErrors(next)
    setShake((n) => n + 1)
    tg.haptic.notify('error')
  }

  const validate = (): { input: MomentInput } | { errors: FieldErrors<FieldKey> } => {
    const errs: FieldErrors<FieldKey> = {}
    const title = fields.title.trim()
    if (title === '') errs.title = 'Название обязательно'
    else if (charCount(title) > limits.moment_title_max) errs.title = `Не длиннее ${limits.moment_title_max} символов`
    if (!isDayKey(fields.date)) errs.date = 'Выберите день'
    const multiDay = !fields.timed && fields.multiDay
    if (multiDay && isDayKey(fields.date)) {
      const span = isDayKey(fields.endDate) ? daysBetween(fields.date, fields.endDate) : -1
      if (span <= 0) errs.end_date = 'Последний день должен быть позже первого'
      else if (span > MAX_SPAN_DAYS) errs.end_date = 'Не дольше года'
    }
    if (fields.timed && fields.endTime !== '' && fields.endTime <= fields.time) errs.end_time = 'Конец должен быть позже начала'
    const why = fields.why.trim()
    if (charCount(why) > limits.moment_why_max) errs.why = `Не длиннее ${limits.moment_why_max} символов`
    if (Object.keys(errs).length > 0) return { errors: errs }
    return {
      input: {
        title,
        why,
        date: fields.date,
        end_date: multiDay ? fields.endDate : null,
        time: fields.timed ? fields.time : null,
        end_time: fields.timed && fields.endTime !== '' ? fields.endTime : null,
        // An edit keeps the zone the moment was written in; its time still means the same wall clock.
        tz: moment?.tz ?? deviceTimeZone(),
        repeat: fields.yearly ? 'yearly' : 'none',
        remind: fields.remind,
        for_user: fields.forUser,
        wish_id: fields.wishId,
      },
    }
  }

  const save = async () => {
    if (saving) return
    tg.hideKeyboard()
    const result = validate()
    if ('errors' in result) return fail(result.errors)
    setErrors({})
    setSaving(true)
    try {
      const saved =
        savedId === null
          ? await data.api.createMoment(result.input)
          : await data.api.updateMoment(savedId, changedFields(result.input, moment))
      setSavedId(saved.id)
      data.putMoment(saved)
      tg.haptic.notify('success')
      if (stillOnTop()) nav.pop()
      toast(isEdit ? 'Сохранено' : 'Момент добавлен', { tone: 'success' })
    } catch (err) {
      if (!(err instanceof ApiError) || err.isAuth) return
      fail({ [fieldOf(err.field, FIELD_KEYS)]: err.message })
    } finally {
      setSaving(false)
    }
  }

  useMainButton(pickOpen ? null : { text: 'Сохранить', active: fields.title.trim() !== '', progress: saving, onClick: () => void save() })

  const tomorrow = addDays(today, 1)
  const saturday = upcomingSaturday(today)
  const allDay = !fields.timed
  const options = remindOptions(allDay)
  const whenError = errors.date ?? errors.end_date ?? errors.time ?? errors.end_time ?? errors.tz ?? errors.repeat

  const setTimed = (on: boolean) => {
    setFields((f) => ({
      ...f,
      timed: on,
      // «За час» exists only for a moment with a time.
      remind: !on && f.remind === 60 ? DEFAULT_REMIND : f.remind,
    }))
    setErrors((e) => ({ ...e, time: undefined, end_time: undefined, remind: undefined }))
  }
  const setDate = (date: DayKey) => {
    setFields((f) => {
      // Moving a trip keeps its length.
      const length = isDayKey(f.date) && isDayKey(f.endDate) ? Math.max(1, daysBetween(f.date, f.endDate)) : 2
      return { ...f, date, endDate: addDays(date, length) }
    })
    setErrors((e) => ({ ...e, date: undefined, end_date: undefined }))
  }

  return (
    <form className="form moment-form" noValidate onSubmit={dismissKeyboard(tg)}>
      <h1 className="form__title">{isEdit ? 'Изменить момент' : 'Новый момент'}</h1>

      <TextField
        label="Что"
        placeholder="Например, ужин у родителей"
        value={fields.title}
        onChange={(e) => set('title', e.target.value)}
        error={errors.title}
        shakeKey={shake}
        max={limits.moment_title_max}
        counterFrom={limits.moment_title_max - 20}
        autoComplete="off"
        enterKeyHint="done"
      />

      <Section header="Когда" footer={whenError ? <span className="form-footer-error">{whenError}</span> : undefined}>
        <div className="section__pad when">
          <ChipGroup label="День" wrap>
            <Chip selected={fields.date === today} onSelect={() => setDate(today)}>
              Сегодня
            </Chip>
            <Chip selected={fields.date === tomorrow} onSelect={() => setDate(tomorrow)}>
              Завтра
            </Chip>
            {saturday > tomorrow && (
              <Chip selected={fields.date === saturday} onSelect={() => setDate(saturday)}>
                В субботу
              </Chip>
            )}
          </ChipGroup>
          <div className="when__row">
            <DatePill
              label={fields.multiDay && allDay ? 'Первый день' : 'День'}
              value={fields.date}
              display={isDayKey(fields.date) ? formatDayLong(fields.date, today) : 'Выбрать'}
              icon={<IconCalendar size={18} strokeWidth={2.1} />}
              onChange={setDate}
              invalid={errors.date !== undefined}
            />
            {allDay && fields.multiDay && (
              <>
                <span className="when__dash" aria-hidden="true">
                  —
                </span>
                <DatePill
                  label="Последний день"
                  value={fields.endDate}
                  min={isDayKey(fields.date) ? addDays(fields.date, 1) : undefined}
                  display={isDayKey(fields.endDate) ? formatDayLong(fields.endDate, today) : 'Выбрать'}
                  icon={<IconCalendarRange size={18} strokeWidth={2.1} />}
                  onChange={(d) => set('endDate', d)}
                  invalid={errors.end_date !== undefined}
                />
              </>
            )}
          </div>
        </div>
        <SwitchRow
          label="Указать время"
          before={
            <IconTile tone="violet">
              <IconClock size={18} strokeWidth={2.1} />
            </IconTile>
          }
          checked={fields.timed}
          onChange={setTimed}
        >
          <div className="when__times">
            <TimePill
              label="Начало"
              value={fields.time}
              display={fields.time}
              icon={<IconClock size={18} strokeWidth={2.1} />}
              onChange={(t) => set('time', t)}
              invalid={errors.time !== undefined}
            />
            <span className="when__dash" aria-hidden="true">
              —
            </span>
            <TimePill
              label="Конец (необязательно)"
              value={fields.endTime}
              display={fields.endTime || 'конец'}
              empty={fields.endTime === ''}
              icon={<IconClock size={18} strokeWidth={2.1} />}
              onChange={(t) => set('endTime', t)}
              invalid={errors.end_time !== undefined}
            />
            {fields.endTime !== '' && (
              <button type="button" className="when__clear" aria-label="Без времени конца" onClick={() => set('endTime', '')}>
                <IconClear size={18} />
              </button>
            )}
          </div>
        </SwitchRow>
        {allDay && (
          <SwitchRow
            label="Несколько дней"
            before={
              <IconTile tone="accent">
                <IconCalendarRange size={18} strokeWidth={2.1} />
              </IconTile>
            }
            checked={fields.multiDay}
            onChange={(on) => set('multiDay', on)}
          />
        )}
        <SwitchRow
          label="Каждый год"
          before={
            <IconTile tone="rose">
              <IconRepeat size={18} strokeWidth={2.1} />
            </IconTile>
          }
          checked={fields.yearly}
          onChange={(on) => set('yearly', on)}
          haptic="rigid"
        />
      </Section>

      <Section
        header="Напомнить"
        footer={
          errors.remind ? (
            <span className="form-footer-error">{errors.remind}</span>
          ) : fields.remind !== null ? (
            `Бот напишет вам обоим в Telegram${allDay ? ' в 9:00' : ''}`
          ) : undefined
        }
      >
        <div className="section__pad">
          <ChipGroup label="Напомнить" wrap>
            {options.map((o) => (
              <Chip key={String(o.minutes)} selected={fields.remind === o.minutes} onSelect={() => set('remind', o.minutes)}>
                {o.label}
              </Chip>
            ))}
          </ChipGroup>
        </div>
      </Section>

      <Section header="Для кого" footer={errors.for_user ? <span className="form-footer-error">{errors.for_user}</span> : undefined}>
        <div className="section__pad">
          <ForWhom me={me} value={fields.forUser} onChange={(v) => set('forUser', v)} />
        </div>
      </Section>

      <div className="group">
        <h2 className="section__header">Почему</h2>
        <TextArea
          label="Почему"
          hideLabel
          placeholder="Зачем это и почему важно — чтобы второй тоже знал"
          value={fields.why}
          onChange={(e) => set('why', e.target.value)}
          error={errors.why}
          shakeKey={shake}
          max={limits.moment_why_max}
          counterFrom={limits.moment_why_max - 60}
          minRows={2}
        />
      </div>

      <Section header="Мечта" footer={errors.wish_id ? <span className="form-footer-error">{errors.wish_id}</span> : undefined}>
        <LinkedWish wishId={fields.wishId} onPick={() => setPickOpen(true)} onClear={() => set('wishId', null)} />
      </Section>

      {errors.form && (
        <p className="form__error" role="alert">
          {errors.form}
        </p>
      )}

      <WishPickSheet
        open={pickOpen}
        value={fields.wishId}
        onClose={() => setPickOpen(false)}
        onPick={(wishId) => {
          set('wishId', wishId)
          setPickOpen(false)
        }}
      />
    </form>
  )
}

/**
 * An edit sends only what changed: the server then checks only the links
 * that change (a wish the partner deleted meanwhile is no reason to refuse
 * a new time), and the partner hears of a move only when there was one.
 */
function changedFields(input: MomentInput, before: Moment | null): Partial<MomentInput> {
  if (!before) return input
  const was: MomentInput = {
    title: before.title,
    why: before.why,
    date: before.date,
    end_date: before.end_date,
    time: before.time,
    end_time: before.end_time,
    tz: before.tz,
    repeat: before.repeat,
    remind: before.remind,
    for_user: before.for_user,
    wish_id: before.wish_id,
  }
  const out: Partial<MomentInput> = {}
  for (const key of Object.keys(input) as (keyof MomentInput)[]) {
    if (input[key] !== was[key]) Object.assign(out, { [key]: input[key] })
  }
  return out
}

function ForWhom({ me, value, onChange }: { me: Me; value: number | null; onChange: (value: number | null) => void }) {
  const people = everyone(me)
  return (
    <ChipGroup label="Для кого" wrap>
      <Chip selected={value === null} onSelect={() => onChange(null)}>
        <span className="who-chip">
          <span aria-hidden="true">
            <PairAvatars people={people.map((p) => ({ name: p.name, slot: personSlot(me, p.id) }))} size={20} />
          </span>
          Мы оба
        </span>
      </Chip>
      {people.map((p) => (
        <Chip key={p.id} selected={value === p.id} onSelect={() => onChange(p.id)}>
          <span className="who-chip">
            <span aria-hidden="true">
              <Avatar name={p.name} slot={personSlot(me, p.id)} size={20} />
            </span>
            {p.name}
          </span>
        </Chip>
      ))}
    </ChipGroup>
  )
}

function LinkedWish({ wishId, onPick, onClear }: { wishId: number | null; onPick: () => void; onClear: () => void }) {
  const data = useData()
  const wish = wishId !== null ? data.wishes.find((w) => w.id === wishId) : undefined
  if (wishId !== null && !wish) {
    // The partner deleted the wish since this list was loaded.
    return (
      <div className="linked-wish">
        <Cell title="Мечта удалена" subtitle="Выбрать другую" onClick={onPick} />
        <button type="button" className="linked-wish__clear" aria-label="Отвязать мечту" onClick={onClear}>
          <IconClear size={20} />
        </button>
      </div>
    )
  }
  if (!wish) {
    return (
      <Cell
        before={
          <IconTile tone="rose">
            <IconSparkles size={18} strokeWidth={2.1} />
          </IconTile>
        }
        title="Связать с мечтой"
        subtitle="Например, поездка, на которую копите"
        tone="accent"
        chevron
        onClick={onPick}
      />
    )
  }
  const category = categoryOf(wish, categoryMap(data.categories))
  return (
    <div className="linked-wish">
      <Cell
        before={
          <span className="emoji-tile">
            <Backdrop emoji={categoryEmoji(category)} {...categoryBackdrop(category)} size="tile" />
          </span>
        }
        title={wish.title}
        subtitle="Сменить мечту"
        onClick={onPick}
      />
      <button type="button" className="linked-wish__clear" aria-label="Отвязать мечту" onClick={onClear}>
        <IconClear size={20} />
      </button>
    </div>
  )
}
