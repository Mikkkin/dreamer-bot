package bot

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	tg "github.com/go-telegram/bot"

	"github.com/Mikkkin/dreamer-bot/internal/domain"
)

func sentTexts(e *notifyEnv) map[int64][]string {
	out := map[int64][]string{}
	for _, c := range e.api.of("SendMessage") {
		p := c.(*tg.SendMessageParams)
		id := p.ChatID.(int64)
		out[id] = append(out[id], p.Text)
	}
	return out
}

func TestMomentCreatedIsAnnouncedWithItsLatestState(t *testing.T) {
	e := newNotifyEnv(t, 0)
	m := plan(t, 1, "Ужин", "2026-10-18", "19:00", "")
	moved := m
	moved.Date = civil(t, "2026-10-19")
	e.svc.moments.put(moved) // edited before the notice went out

	e.n.MomentCreated(context.Background(), recipients(), m)
	e.n.MomentCreated(context.Background(), recipients(), plan(t, 404, "Ошибка", "2026-10-18", "", ""))
	e.n.drain()

	got := sentTexts(e)[int64(bob)]
	if len(got) != 1 || !strings.Contains(got[0], "новый план") || !strings.Contains(got[0], "19 октября") {
		t.Fatalf("notices to the partner: %q", got)
	}
}

func TestMomentDeletedBeforeItsNotice(t *testing.T) {
	e := newNotifyEnv(t, time.Hour)
	m := plan(t, 1, "Ужин", "2026-10-18", "19:00", "")
	e.svc.moments.put(m)

	// The author adds a moment and deletes it right away: nobody hears of it.
	e.n.MomentCreated(context.Background(), recipients(), m)
	e.n.MomentDeleted(context.Background(), recipients(), m)

	// The partner cancels the author's new moment before its notice: the
	// author, who knew of it, is told; the partner is not told of a moment
	// they never saw announced.
	other := plan(t, 2, "Кино", "2026-10-20", "", "")
	e.svc.moments.put(other)
	e.n.MomentCreated(context.Background(), recipients(), other)
	e.n.MomentDeleted(context.Background(), fromBob(), other)
	_ = e.svc.moments.Delete(context.Background(), bob, other.ID)
	e.n.drain()

	sent := sentTexts(e)
	if len(sent[int64(bob)]) != 0 {
		t.Errorf("the partner heard of cancelled moments: %q", sent[int64(bob)])
	}
	if got := sent[int64(alice)]; len(got) != 1 || !strings.Contains(got[0], "отменено «Кино»") {
		t.Errorf("the author got %q", got)
	}
}

func TestMomentMovesFoldOnlyForTheAuthor(t *testing.T) {
	e := newNotifyEnv(t, time.Hour)
	m := plan(t, 1, "Ужин", "2026-10-18", "19:00", "")
	moved := m
	moved.Date = civil(t, "2026-10-19")
	e.svc.moments.put(moved)

	e.n.MomentCreated(context.Background(), recipients(), m)
	// The author's own move folds into the pending creation notice…
	e.n.MomentRescheduled(context.Background(), recipients(), moved)
	// …a move by the partner is news for the author and goes out on its own.
	e.n.MomentRescheduled(context.Background(), fromBob(), moved)
	e.n.drain()

	sent := sentTexts(e)
	if got := sent[int64(bob)]; len(got) != 1 || !strings.Contains(got[0], "новый план") || !strings.Contains(got[0], "19 октября") {
		t.Errorf("the partner got %q, want one creation notice with the new date", got)
	}
	if got := sent[int64(alice)]; len(got) != 1 || !strings.Contains(got[0], "перенесено") {
		t.Errorf("the author got %q, want the partner's move", got)
	}
}

func TestRemindersGoToBothOnce(t *testing.T) {
	e := newNotifyEnv(t, 0)
	e.svc.users.items[alice] = domain.User{ID: alice, FirstName: "Дима", HasChat: true}
	e.svc.users.items[bob] = domain.User{ID: bob, FirstName: "Аня", HasChat: true}
	e.svc.users.items[333] = domain.User{ID: 333, FirstName: "Без чата"}
	// 15:00 in Amsterdam is 13:00 UTC; an hour ahead is the fake clock's 12:00.
	e.svc.moments.put(reminded(plan(t, 1, "Стоматолог", "2026-09-27", "15:00", ""), domain.RemindHour))
	e.svc.moments.put(reminded(plan(t, 2, "Позже", "2026-09-30", "15:00", ""), domain.RemindHour))

	e.n.sendReminders(context.Background())
	e.n.sendReminders(context.Background())
	e.n.drain()

	sent := sentTexts(e)
	var chats []int64
	for id, texts := range sent {
		chats = append(chats, id)
		if len(texts) != 1 || !strings.Contains(texts[0], "«Стоматолог»") || !strings.HasPrefix(texts[0], "⏰") {
			t.Errorf("chat %d got %q", id, texts)
		}
	}
	slices.Sort(chats)
	if !slices.Equal(chats, []int64{int64(alice), int64(bob)}) {
		t.Errorf("reminded chats %v, want both partners (author included) and nobody without a chat", chats)
	}
}
