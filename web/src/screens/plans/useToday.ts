import { useEffect, useState } from 'react'
import { todayKey, type DayKey } from '../../lib/calendar'
import { useTelegram } from '../../telegram/hooks'

/**
 * Today on this device, kept current past midnight and when the app comes
 * back from the background (a Mini App can stay open for days).
 */
export function useToday(): DayKey {
  const tg = useTelegram()
  const [today, setToday] = useState(() => todayKey())

  useEffect(() => tg.onActivated(() => setToday(todayKey())), [tg])

  useEffect(() => {
    const now = new Date()
    const midnight = new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1, 0, 0, 5)
    const timer = window.setTimeout(() => setToday(todayKey()), midnight.getTime() - now.getTime())
    return () => window.clearTimeout(timer)
  }, [today])

  return today
}
