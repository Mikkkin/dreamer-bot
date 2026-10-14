// Deep links: the bot opens the app with WEBAPP_URL?wish={id}, ?recipe={id},
// ?moment={id}, ?shopping=1 or ?plans=1. A t.me "startapp" parameter of the
// form w_{id} / r_{id} / m_{id} (or "plans") is accepted too. The hash is
// reserved for Telegram's launch parameters and is never read here.

export type DeepLink = { kind: 'wish' | 'recipe' | 'moment'; id: number } | { kind: 'shopping' } | { kind: 'plans' }

const ID_RE = /^[1-9]\d{0,14}$/
const START_PARAM_RE = /^([wrm])_([1-9]\d{0,14})$/
const START_KIND = { w: 'wish', r: 'recipe', m: 'moment' } as const

function parseId(raw: string | null | undefined): number | null {
  if (!raw || !ID_RE.test(raw)) return null
  const n = Number(raw)
  return Number.isSafeInteger(n) ? n : null
}

export function parseDeepLink(search: string, startParam?: string | null): DeepLink | null {
  const q = new URLSearchParams(search)
  const wish = parseId(q.get('wish'))
  if (wish !== null) return { kind: 'wish', id: wish }
  const recipe = parseId(q.get('recipe'))
  if (recipe !== null) return { kind: 'recipe', id: recipe }
  const moment = parseId(q.get('moment'))
  if (moment !== null) return { kind: 'moment', id: moment }
  if (q.get('shopping') === '1') return { kind: 'shopping' }
  if (q.get('plans') === '1') return { kind: 'plans' }

  if (startParam === 'plans') return { kind: 'plans' }
  const m = startParam ? START_PARAM_RE.exec(startParam) : null
  const id = parseId(m?.[2])
  if (m && id !== null) return { kind: START_KIND[m[1] as keyof typeof START_KIND], id }
  return null
}
