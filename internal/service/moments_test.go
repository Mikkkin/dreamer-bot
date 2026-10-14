package service_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Mikkkin/dreamer-bot/internal/domain"
)

func some[T any](v T) *T { return &v }

func dinner() domain.MomentDraft {
	return domain.MomentDraft{
		Title:  "Ужин у родителей",
		Why:    "Юбилей мамы",
		Date:   "2026-10-18",
		Time:   some("19:00"),
		TZ:     "Europe/Amsterdam",
		Repeat: "none",
		Remind: some(domain.RemindDay),
	}
}

func TestMomentNotifications(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.touch(t, dima, "Дима", true)
	e.touch(t, anya, "Аня", true)

	m, err := e.svc.Moments.Create(ctx, dima, dinner())
	if err != nil {
		t.Fatal(err)
	}
	// A new title or reminder is not news for the partner; a new time is.
	if _, err := e.svc.Moments.Update(ctx, anya, m.ID, domain.MomentPatch{Title: domain.Some("Ужин у мамы"), Remind: domain.Some[*int](nil)}); err != nil {
		t.Fatal(err)
	}
	moved, err := e.svc.Moments.Update(ctx, anya, m.ID, domain.MomentPatch{Date: domain.Some("2026-10-19")})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Moments.Delete(ctx, dima, m.ID); err != nil {
		t.Fatal(err)
	}
	if got, want := e.notifier.kinds(), []string{"moment_created", "moment_rescheduled", "moment_deleted"}; !slices.Equal(got, want) {
		t.Fatalf("kinds = %v, want %v", got, want)
	}
	events := e.notifier.all()
	if to := ids(events[0].r.To); !slices.Equal(to, []domain.UserID{anya}) {
		t.Errorf("created told %v", to)
	}
	if to := ids(events[1].r.To); !slices.Equal(to, []domain.UserID{dima}) || events[1].moment.Date != moved.Date {
		t.Errorf("rescheduled told %v about %v", to, events[1].moment.Date)
	}
	if events[2].moment.Title != "Ужин у мамы" {
		t.Errorf("deleted notice carries %q", events[2].moment.Title)
	}
	if _, err := e.svc.Moments.Get(ctx, m.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Get after delete: %v", err)
	}
}

func TestMomentLinksAreChecked(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	d := dinner()
	d.ForUser = some(domain.UserID(999))
	if _, err := e.svc.Moments.Create(ctx, dima, d); !isField(err, "for_user") {
		t.Fatalf("stranger: %v", err)
	}
	d = dinner()
	d.WishID = some(domain.WishID(42))
	if _, err := e.svc.Moments.Create(ctx, dima, d); !isField(err, "wish_id") {
		t.Fatalf("missing wish: %v", err)
	}

	w := e.createWish(t, anya, domain.WishDraft{Title: "Поездка в Токио"})
	d.WishID, d.ForUser = &w.ID, some(anya)
	m, err := e.svc.Moments.Create(ctx, dima, d)
	if err != nil || *m.WishID != w.ID || *m.ForUser != anya {
		t.Fatalf("linked moment: %+v, %v", m, err)
	}
	if _, err := e.svc.Moments.Update(ctx, dima, m.ID, domain.MomentPatch{WishID: domain.Some(some(domain.WishID(77)))}); !isField(err, "wish_id") {
		t.Fatalf("patch to a missing wish: %v", err)
	}
	// Deleting the wish keeps the plan and forgets the link.
	if err := e.svc.Wishes.Delete(ctx, anya, w.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.svc.Moments.Get(ctx, m.ID); got.WishID != nil {
		t.Errorf("wish_id = %v after the wish was deleted", *got.WishID)
	}
}

func isField(err error, field string) bool {
	v, ok := domain.AsValidation(err)
	return ok && v.Field == field
}

func TestRemindersGoOutOnce(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	m, err := e.svc.Moments.Create(ctx, dima, dinner()) // 18.10 19:00 Amsterdam (17:00 UTC), a day before
	if err != nil {
		t.Fatal(err)
	}

	e.clock.Set(time.Date(2026, 10, 17, 16, 59, 0, 0, time.UTC))
	if due, _ := e.svc.Moments.DueReminders(ctx); len(due) != 0 {
		t.Fatalf("due a minute early: %v", due)
	}
	e.clock.Set(time.Date(2026, 10, 17, 17, 1, 0, 0, time.UTC))
	due, err := e.svc.Moments.DueReminders(ctx)
	if err != nil || len(due) != 1 || due[0].Moment.ID != m.ID {
		t.Fatalf("due = %v, %v", due, err)
	}
	if ok, err := e.svc.Moments.ClaimReminder(ctx, due[0]); !ok || err != nil {
		t.Fatalf("first claim: %v %v", ok, err)
	}
	if ok, _ := e.svc.Moments.ClaimReminder(ctx, due[0]); ok {
		t.Fatal("a reminder must be claimed only once")
	}
	if again, _ := e.svc.Moments.DueReminders(ctx); len(again) != 0 {
		t.Fatalf("still due after the claim: %v", again)
	}

	// Moving the dinner by an hour re-arms the reminder for the new time,
	// and a claim made with the old schedule no longer counts.
	if _, err := e.svc.Moments.Update(ctx, anya, m.ID, domain.MomentPatch{Time: domain.Some(some("20:00"))}); err != nil {
		t.Fatal(err)
	}
	if ok, _ := e.svc.Moments.ClaimReminder(ctx, due[0]); ok {
		t.Fatal("a claim with the old schedule must fail")
	}
	e.clock.Set(time.Date(2026, 10, 17, 18, 0, 30, 0, time.UTC))
	if moved, _ := e.svc.Moments.DueReminders(ctx); len(moved) != 1 {
		t.Fatalf("the moved dinner is not reminded of: %v", moved)
	}

	// Long after the grace period nothing is sent.
	e.clock.Set(time.Date(2026, 10, 18, 3, 0, 0, 0, time.UTC))
	if late, _ := e.svc.Moments.DueReminders(ctx); len(late) != 0 {
		t.Fatalf("stale reminder: %v", late)
	}
}

func TestUpcoming(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	for _, d := range []domain.MomentDraft{
		{Title: "Прошло", Date: "2026-09-01", TZ: "UTC", Repeat: "none"},
		{Title: "Годовщина", Date: "2020-10-01", TZ: "UTC", Repeat: "yearly"},
		{Title: "Далеко", Date: "2027-06-01", TZ: "UTC", Repeat: "none"},
	} {
		if _, err := e.svc.Moments.Create(ctx, dima, d); err != nil {
			t.Fatal(err)
		}
	}
	up, err := e.svc.Moments.Upcoming(ctx, start.Add(90*24*time.Hour))
	if err != nil || len(up) != 1 || up[0].Moment.Title != "Годовщина" || up[0].Occurrence.Date.Year != 2026 {
		t.Fatalf("upcoming = %+v, %v", up, err)
	}
}

func TestCalendarFeeds(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	if _, ok, err := e.svc.Feeds.Get(ctx, dima); ok || err != nil {
		t.Fatalf("feed before enabling: %v %v", ok, err)
	}
	first, err := e.svc.Feeds.Enable(ctx, dima)
	if err != nil || !first.Active || first.Generation != 1 {
		t.Fatalf("enable: %+v %v", first, err)
	}
	if again, _ := e.svc.Feeds.Enable(ctx, dima); again.Generation != 1 {
		t.Fatalf("enabling an active feed changed its address: %+v", again)
	}
	reset, _ := e.svc.Feeds.Reset(ctx, dima)
	if reset.Generation != 2 {
		t.Fatalf("reset: %+v", reset)
	}
	if err := e.svc.Feeds.Disable(ctx, dima); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := e.svc.Feeds.Get(ctx, dima); ok {
		t.Fatal("a disabled feed is reported as on")
	}
	back, _ := e.svc.Feeds.Enable(ctx, dima)
	if back.Generation != 3 {
		t.Fatalf("re-enabled feed reuses an old address: %+v", back)
	}

	if err := e.svc.Feeds.Used(ctx, dima); err != nil {
		t.Fatal(err)
	}
	if f, _, _ := e.svc.Feeds.Get(ctx, dima); f.LastUsedAt == nil || !f.LastUsedAt.Equal(start) {
		t.Fatalf("last use = %v", f.LastUsedAt)
	}
	// Uses within a few minutes are not written again.
	e.clock.Set(start.Add(time.Minute))
	_ = e.svc.Feeds.Used(ctx, dima)
	if f, _, _ := e.svc.Feeds.Get(ctx, dima); !f.LastUsedAt.Equal(start) {
		t.Fatalf("last use rewritten after a minute: %v", f.LastUsedAt)
	}

	// Someone who left the whitelist keeps the row but loses the feed.
	if _, err := e.svc.Feeds.Enable(ctx, 999); err != nil {
		t.Fatal(err)
	}
	active, _ := e.svc.Feeds.Active(ctx)
	if len(active) != 1 || active[0].UserID != dima {
		t.Fatalf("active = %+v", active)
	}
}
