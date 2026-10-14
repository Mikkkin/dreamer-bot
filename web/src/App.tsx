import { useCallback, useLayoutEffect, useState, type ReactNode } from 'react'
import { parseDeepLink, type DeepLink } from './lib/deeplink'
import { readPref } from './lib/prefs'
import { Categories } from './screens/categories/Categories'
import { TelegramFatal, FatalScreen } from './screens/Fatal'
import { Home, HomeSkeleton, SECTION_PREF } from './screens/Home'
import { MomentDetail } from './screens/plans/MomentDetail'
import { MomentForm } from './screens/plans/MomentForm'
import { RecipeDetail } from './screens/recipes/RecipeDetail'
import { RecipeForm } from './screens/recipes/RecipeForm'
import { RecipeTags } from './screens/recipes/RecipeTags'
import { ShoppingList } from './screens/shopping/ShoppingList'
import { Stats } from './screens/Stats'
import { Viewer } from './screens/Viewer'
import { WishDetail } from './screens/wishes/WishDetail'
import { WishForm } from './screens/wishes/WishForm'
import { DataProvider, useData, type Fatal } from './state/data'
import { Navigator, type Route, type Section } from './state/nav'
import { ToastProvider } from './state/toast'
import type { TelegramBridge } from './telegram/bridge'
import { TelegramContext, useBackVisible, useTelegram } from './telegram/hooks'
import { RetryBanner } from './ui/layout'

export function App({ tg }: { tg: TelegramBridge | null }) {
  if (!tg) return <FatalScreen kind="outside" />
  return (
    <TelegramContext value={tg}>
      <Root tg={tg} />
    </TelegramContext>
  )
}

function Root({ tg }: { tg: TelegramBridge }) {
  const [fatal, setFatal] = useState<Fatal | null>(null)
  const watchActivation = useCallback((handler: () => void) => tg.onActivated(handler), [tg])

  // Runs once the first frame (the skeleton) is in the DOM.
  useLayoutEffect(() => tg.ready(), [tg])

  if (!tg.initData) return <TelegramFatal kind="outside" />
  if (fatal) return <TelegramFatal kind={fatal} />
  return (
    <ToastProvider>
      <DataProvider initData={tg.initData} onFatal={setFatal} watchActivation={watchActivation}>
        <Shell />
      </DataProvider>
    </ToastProvider>
  )
}

function Shell() {
  const data = useData()
  const tg = useTelegram()
  const [initial] = useState(() => bootRoutes(tg.startParam))

  if (data.phase !== 'ready') {
    return (
      <>
        {data.phase === 'failed' && data.error && (
          <div className="boot-banner">
            <RetryBanner error={data.error} onRetry={() => void data.reload()} />
          </div>
        )}
        <HomeSkeleton />
      </>
    )
  }
  return (
    <Navigator initial={initial} renderRoute={renderRoute}>
      <BrowserBack />
    </Navigator>
  )
}

/** The home of the right section, plus the deep-linked screen on top so Back returns home. */
function bootRoutes(startParam: string | undefined): Route[] {
  const link = parseDeepLink(window.location.search, startParam)
  const section: Section = link ? LINK_SECTION[link.kind] : savedSection()
  const home: Route = { name: 'home', section }
  if (!link) return [home]
  switch (link.kind) {
    case 'wish':
      return [home, { name: 'wish', id: link.id }]
    case 'recipe':
      return [home, { name: 'recipe', id: link.id }]
    case 'moment':
      return [home, { name: 'moment', id: link.id }]
    case 'shopping':
      return [home, { name: 'shopping' }]
    case 'plans':
      return [home]
  }
}

const LINK_SECTION: Record<DeepLink['kind'], Section> = {
  wish: 'wishes',
  recipe: 'recipes',
  shopping: 'recipes',
  moment: 'plans',
  plans: 'plans',
}

function savedSection(): Section {
  const saved = readPref(SECTION_PREF)
  return saved === 'recipes' || saved === 'plans' ? saved : 'wishes'
}

function renderRoute(route: Route): ReactNode {
  switch (route.name) {
    case 'home':
      return <Home section={route.section} />
    case 'wish':
      return <WishDetail id={route.id} />
    case 'wish-form':
      return <WishForm id={route.id} categoryId={route.categoryId} />
    case 'recipe':
      return <RecipeDetail id={route.id} random={route.random} />
    case 'recipe-form':
      return <RecipeForm id={route.id} imported={route.imported} />
    case 'viewer':
      return <Viewer images={route.images} start={route.start} title={route.title} />
    case 'stats':
      return <Stats />
    case 'categories':
      return <Categories />
    case 'recipe-tags':
      return <RecipeTags />
    case 'shopping':
      return <ShoppingList />
    case 'moment':
      return <MomentDetail id={route.id} />
    case 'moment-form':
      return <MomentForm id={route.id} preset={route.preset} />
  }
}

/** In a plain browser (local development) there is no native BackButton; mirror it in the page. */
function BrowserBack() {
  const tg = useTelegram()
  const visible = useBackVisible()
  if (tg.native || !visible) return null
  return (
    <button type="button" className="browser-back" onClick={() => tg.back.trigger()}>
      ‹ Назад
    </button>
  )
}
