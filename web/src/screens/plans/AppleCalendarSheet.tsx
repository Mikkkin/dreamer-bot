import { useEffect, useRef, useState } from 'react'
import { ApiError } from '../../api/errors'
import type { CalendarFeed } from '../../api/types'
import { PLANS_BACKDROP } from '../../lib/categoryStyle'
import { useData } from '../../state/data'
import { useToast } from '../../state/toast'
import { useMainButton, useTelegram } from '../../telegram/hooks'
import { Backdrop } from '../../ui/art'
import { IconAlert, IconBell, IconCalendarPlus, IconCopy, IconExternal, IconRepeat, IconRotate } from '../../ui/icons'
import { Cell, IconTile, RetryBanner, Section, Skeleton } from '../../ui/layout'
import { Sheet } from '../../ui/Sheet'
import { lastFetchText } from './model'

/** «Календарь Apple»: the caller's own subscription to the shared calendar. */
export function AppleCalendarSheet({ open, onClose }: { open: boolean; onClose: () => void }) {
  const [session, setSession] = useState(0)
  const [wasOpen, setWasOpen] = useState(open)
  if (open !== wasOpen) {
    setWasOpen(open)
    if (open) setSession((s) => s + 1)
  }
  return (
    <Sheet open={open} onClose={onClose} title="Календарь Apple">
      <FeedPanel key={session} active={open} />
    </Sheet>
  )
}

/** Absolute https URL of a path on this app's own origin. */
function onThisOrigin(path: string): string {
  return new URL(path, window.location.origin).toString()
}

function FeedPanel({ active }: { active: boolean }) {
  const data = useData()
  const tg = useTelegram()
  const toast = useToast()
  const [feed, setFeed] = useState<CalendarFeed | null | undefined>(undefined)
  const [error, setError] = useState<ApiError | null>(null)
  const [busy, setBusy] = useState(false)
  const [attempt, setAttempt] = useState(0)
  const urlField = useRef<HTMLInputElement>(null)

  useEffect(() => {
    if (!active) return
    let live = true
    data.api.calendarFeed().then(
      (f) => {
        if (live) setFeed(f)
      },
      (err: unknown) => {
        if (live && err instanceof ApiError && !err.isAuth) setError(err)
      },
    )
    return () => {
      live = false
    }
  }, [active, data.api, attempt])

  const run = async (action: () => Promise<CalendarFeed | null>, done: string) => {
    if (busy) return
    setBusy(true)
    try {
      setFeed(await action())
      tg.haptic.notify('success')
      toast(done, { tone: 'success' })
    } catch (err) {
      tg.haptic.notify('error')
      if (err instanceof ApiError && !err.isAuth) toast(err.message, { tone: 'error' })
    } finally {
      setBusy(false)
    }
  }

  const enable = () => run(() => data.api.enableCalendarFeed(), 'Подписка готова')
  const openCalendar = (f: CalendarFeed) => {
    tg.haptic.impact('light')
    tg.openLink(onThisOrigin(f.connect_path))
  }
  const copy = async (f: CalendarFeed) => {
    const url = onThisOrigin(f.feed_path)
    try {
      await navigator.clipboard.writeText(url)
      tg.haptic.notify('success')
      toast('Ссылка скопирована', { tone: 'success' })
    } catch {
      // Some WebViews refuse the clipboard; leave the address selected instead.
      urlField.current?.focus()
      urlField.current?.select()
      toast('Ссылка выделена — скопируйте её', { tone: 'info' })
    }
  }
  const reset = async () => {
    tg.haptic.notify('warning')
    if (!(await tg.confirm('Создать новую ссылку? Подписки по старой перестанут обновляться.', 'Создать'))) return
    await run(() => data.api.resetCalendarFeed(), 'Новая ссылка готова')
  }
  const disable = async () => {
    tg.haptic.notify('warning')
    if (!(await tg.confirm('Отключить подписку? Календарь на устройствах перестанет обновляться.', 'Отключить'))) return
    await run(async () => {
      await data.api.disableCalendarFeed()
      return null
    }, 'Подписка отключена')
  }

  useMainButton(
    active && feed !== undefined
      ? feed
        ? { text: 'Открыть в Календаре', onClick: () => openCalendar(feed) }
        : { text: 'Подключить', progress: busy, shine: true, onClick: () => void enable() }
      : null,
  )

  const temporaryHost = window.location.hostname.endsWith('.trycloudflare.com')

  return (
    <div className="feed">
      <div className="feed__hero" aria-hidden="true">
        <span className="emoji-tile emoji-tile--lg">
          <Backdrop emoji="🗓️" {...PLANS_BACKDROP} size="tile" stickerSize={44} />
        </span>
      </div>
      <p className="feed__lead">
        Все наши планы — в Календаре на iPhone, Mac и Apple Watch. Подписка обновляется сама, у каждого своя ссылка.
      </p>

      {error && feed === undefined ? (
        <RetryBanner
          error={error}
          onRetry={() => {
            setError(null)
            setAttempt((n) => n + 1)
          }}
        />
      ) : feed === undefined ? (
        <div className="feed__loading">
          <Skeleton height="50px" radius="16px" />
          <Skeleton height="50px" radius="16px" delay={80} />
        </div>
      ) : feed === null ? (
        <Section footer="Ссылка личная: по ней календарь можно только смотреть, не менять.">
          <Cell
            before={
              <IconTile tone="accent">
                <IconRepeat size={18} strokeWidth={2.1} />
              </IconTile>
            }
            title="Обновляется само"
            subtitle="Правки появятся на всех устройствах"
          />
          <Cell
            before={
              <IconTile tone="amber">
                <IconBell size={18} strokeWidth={2.1} />
              </IconTile>
            }
            title="Напоминания — от бота"
            subtitle="Он напишет вам обоим в Telegram"
          />
        </Section>
      ) : (
        <>
          <Section footer={lastFetchText(feed.last_used_at)}>
            <Cell
              before={
                <IconTile tone="accent">
                  <IconCalendarPlus size={18} strokeWidth={2.1} />
                </IconTile>
              }
              title="Открыть в Календаре"
              chevron={<IconExternal size={16} strokeWidth={2.2} />}
              onClick={() => openCalendar(feed)}
            />
            <Cell
              before={
                <IconTile tone="violet">
                  <IconCopy size={18} strokeWidth={2.1} />
                </IconTile>
              }
              title="Скопировать ссылку"
              onClick={() => void copy(feed)}
            />
          </Section>

          {temporaryHost && (
            <p className="feed__warn" role="note">
              <IconAlert size={16} />
              Сервер запущен на временном адресе — после перезапуска ссылка изменится.
            </p>
          )}

          <div className="group">
            <h2 className="section__header">Ссылка</h2>
            <input
              ref={urlField}
              className="feed__url num"
              readOnly
              value={onThisOrigin(feed.feed_path)}
              aria-label="Ссылка на подписку"
              onFocus={(e) => e.currentTarget.select()}
            />
          </div>

          <Section header="Если не открылось">
            <ol className="feed__steps">
              <li>Скопируйте ссылку.</li>
              <li>
                Календарь → <b>Календари</b> → <b>Добавить календарь</b> → <b>Добавить календарь-подписку</b>.
              </li>
              <li>
                Вставьте ссылку, нажмите <b>Найти</b>, выберите учётную запись <b>iCloud</b> — так подписка появится и на Mac.
              </li>
            </ol>
          </Section>

          <Section className="section--actions" footer="Новая ссылка пригодится, если старая попала не туда.">
            <Cell
              before={
                <IconTile tone="green">
                  <IconRotate size={18} strokeWidth={2.1} />
                </IconTile>
              }
              title="Новая ссылка"
              onClick={() => void reset()}
              disabled={busy}
            />
            <Cell tone="destructive" title="Отключить подписку" onClick={() => void disable()} disabled={busy} />
          </Section>
        </>
      )}
    </div>
  )
}
