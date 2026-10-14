import { useMemo } from 'react'
import { categoryBackdrop, categoryEmoji } from '../../lib/categoryStyle'
import { useData } from '../../state/data'
import { useTelegram } from '../../telegram/hooks'
import { Backdrop } from '../../ui/art'
import { IconCheck } from '../../ui/icons'
import { Cell, EmptyState, Section } from '../../ui/layout'
import { Sheet } from '../../ui/Sheet'
import { categoryMap, categoryOf } from '../wishes/model'

interface WishPickSheetProps {
  open: boolean
  value: number | null
  onClose: () => void
  onPick: (wishId: number | null) => void
}

/** Picks the wish a moment is planned for: the ones still dreamed of first, then those that came true. */
export function WishPickSheet({ open, value, onClose, onPick }: WishPickSheetProps) {
  const data = useData()
  const tg = useTelegram()
  const byId = useMemo(() => categoryMap(data.categories), [data.categories])
  const dreaming = data.wishes.filter((w) => w.status !== 'done')
  const done = data.wishes.filter((w) => w.status === 'done')

  const pick = (id: number | null) => {
    tg.haptic.selection()
    onPick(id)
  }

  const row = (w: (typeof data.wishes)[number]) => {
    const category = categoryOf(w, byId)
    return (
      <Cell
        key={w.id}
        before={
          <span className="emoji-tile">
            <Backdrop emoji={categoryEmoji(category)} {...categoryBackdrop(category)} size="tile" />
          </span>
        }
        title={w.title}
        subtitle={category ? category.name : undefined}
        after={value === w.id ? <IconCheck size={20} strokeWidth={2.6} className="pick-check" /> : undefined}
        onClick={() => pick(w.id)}
      />
    )
  }

  return (
    <Sheet open={open} onClose={onClose} title="Мечта">
      <div className="wish-pick">
        {data.wishes.length === 0 ? (
          <EmptyState emoji="🌱" title="Мечтаний пока нет" text="Добавьте мечту в разделе «Мечты» — и её можно будет запланировать." />
        ) : (
          <>
            <Section>
              <Cell title="Без мечты" after={value === null ? <IconCheck size={20} strokeWidth={2.6} className="pick-check" /> : undefined} onClick={() => pick(null)} />
            </Section>
            {dreaming.length > 0 && <Section header="Мечтаем">{dreaming.map(row)}</Section>}
            {done.length > 0 && <Section header="Сбылось">{done.map(row)}</Section>}
          </>
        )}
      </div>
    </Sheet>
  )
}
