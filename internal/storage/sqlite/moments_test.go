package sqlite

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/Mikkkin/dreamer-bot/internal/domain"
)

func mustMoment(t *testing.T, db *DB, d domain.MomentDraft) domain.Moment {
	t.Helper()
	if d.TZ == "" {
		d.TZ = "Europe/Amsterdam"
	}
	if d.Repeat == "" {
		d.Repeat = "none"
	}
	m, err := domain.NewMoment(d, 111, testNow)
	if err != nil {
		t.Fatalf("NewMoment: %v", err)
	}
	m, err = db.InsertMoment(context.Background(), m, domain.MaxMoments)
	if err != nil {
		t.Fatalf("InsertMoment: %v", err)
	}
	return m
}

func TestMomentsRoundTripAndAgendaOrder(t *testing.T) {
	db, _ := openTestDB(t)
	ctx := context.Background()
	wish := mustWish(t, db, domain.WishDraft{Title: "Поездка в Токио"}, testNow)

	timedLate := mustMoment(t, db, domain.MomentDraft{Title: "Кино", Date: "2026-10-18", Time: ptr("21:00")})
	full := mustMoment(t, db, domain.MomentDraft{Title: "Ужин у родителей", Why: "Юбилей мамы\nв 19:00 не опаздывать",
		Date: "2026-10-18", Time: ptr("19:00"), EndTime: ptr("22:30"), Repeat: "yearly", Remind: ptr(domain.RemindHour),
		ForUser: ptr(domain.UserID(222)), WishID: &wish.ID})
	allDay := mustMoment(t, db, domain.MomentDraft{Title: "Отпуск", Date: "2026-10-18", EndDate: ptr("2026-10-25"), TZ: "Asia/Tokyo"})
	earlier := mustMoment(t, db, domain.MomentDraft{Title: "Врач", Date: "2026-10-01"})

	got, err := db.GetMoment(ctx, full.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, full) {
		t.Fatalf("round trip:\n got %+v\nwant %+v", got, full)
	}
	list, err := db.ListMoments(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var order []domain.MomentID
	for _, m := range list {
		order = append(order, m.ID)
	}
	if want := []domain.MomentID{earlier.ID, allDay.ID, full.ID, timedLate.ID}; !reflect.DeepEqual(order, want) {
		t.Errorf("agenda order %v, want %v", order, want)
	}
	if list[1].EndDate == nil || list[1].EndDate.String() != "2026-10-25" || list[1].TZ != "Asia/Tokyo" {
		t.Errorf("all-day moment %+v", list[1])
	}

	if _, err := db.GetMoment(ctx, 999); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("missing moment: %v", err)
	}
	empty, _ := openTestDB(t)
	if l, err := empty.ListMoments(ctx); err != nil || l == nil || len(l) != 0 {
		t.Errorf("an empty calendar is an empty list: %v %v", l, err)
	}
}

func TestInsertMomentLimitAndVanishedWish(t *testing.T) {
	db, _ := openTestDB(t)
	ctx := context.Background()
	m, _ := domain.NewMoment(domain.MomentDraft{Title: "А", Date: "2026-10-18", TZ: "UTC", Repeat: "none"}, 111, testNow)
	for range 2 {
		if _, err := db.InsertMoment(ctx, m, 2); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.InsertMoment(ctx, m, 2); !errors.Is(err, domain.ErrLimitExceeded) {
		t.Fatalf("third moment over a limit of 2: %v", err)
	}
	gone := domain.WishID(404)
	m.WishID = &gone
	if _, err := db.InsertMoment(ctx, m, 10); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("a moment for a deleted wish: %v", err)
	}
	if l, _ := db.ListMoments(ctx); len(l) != 2 {
		t.Fatalf("failed inserts must not leave rows: %d", len(l))
	}
}

func TestModifyAndDeleteMoment(t *testing.T) {
	db, _ := openTestDB(t)
	ctx := context.Background()
	m := mustMoment(t, db, domain.MomentDraft{Title: "Кино", Date: "2026-10-18", Time: ptr("19:00"), Remind: ptr(domain.RemindHour)})

	boom := errors.New("boom")
	if _, err := db.ModifyMoment(ctx, m.ID, func(m *domain.Moment) error {
		m.Title = "Испорчено"
		return boom
	}); !errors.Is(err, boom) {
		t.Fatalf("fn error must come back unchanged: %v", err)
	}
	if got, _ := db.GetMoment(ctx, m.ID); got.Title != "Кино" {
		t.Fatal("a failed modification was saved")
	}
	later := testNow.Add(time.Hour)
	updated, err := db.ModifyMoment(ctx, m.ID, func(m *domain.Moment) error {
		return m.Apply(domain.MomentPatch{Date: domain.Some("2026-10-19"), Title: domain.Some("Театр")}, later)
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := db.GetMoment(ctx, m.ID); !reflect.DeepEqual(got, updated) || got.Sequence != 1 || got.Date.Day != 19 {
		t.Fatalf("stored %+v, returned %+v", got, updated)
	}
	if _, err := db.ModifyMoment(ctx, 999, func(*domain.Moment) error { return nil }); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("modify missing: %v", err)
	}

	deleted, err := db.DeleteMoment(ctx, m.ID)
	if err != nil || deleted.Title != "Театр" || deleted.ID != m.ID {
		t.Fatalf("DeleteMoment = %+v, %v", deleted, err)
	}
	if _, err := db.DeleteMoment(ctx, m.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("deleting twice: %v", err)
	}
}

func TestMomentIDsAreNeverReused(t *testing.T) {
	db, _ := openTestDB(t)
	first := mustMoment(t, db, domain.MomentDraft{Title: "А", Date: "2026-10-18"})
	if _, err := db.DeleteMoment(context.Background(), first.ID); err != nil {
		t.Fatal(err)
	}
	if second := mustMoment(t, db, domain.MomentDraft{Title: "Б", Date: "2026-10-18"}); second.ID == first.ID {
		t.Fatalf("id %d reused after deleting the newest moment", first.ID)
	}
}

func TestDeletingAWishUnlinksItsMoments(t *testing.T) {
	db, _ := openTestDB(t)
	ctx := context.Background()
	wish := mustWish(t, db, domain.WishDraft{Title: "Поездка"}, testNow)
	m := mustMoment(t, db, domain.MomentDraft{Title: "Вылет", Date: "2026-11-02", WishID: &wish.ID})
	if _, err := db.DeleteWish(ctx, wish.ID); err != nil {
		t.Fatal(err)
	}
	got, err := db.GetMoment(ctx, m.ID)
	if err != nil || got.WishID != nil {
		t.Fatalf("moment after its wish was deleted: %+v, %v", got, err)
	}
}

func TestClaimMomentReminderOnlyOnce(t *testing.T) {
	db, _ := openTestDB(t)
	ctx := context.Background()
	m := mustMoment(t, db, domain.MomentDraft{Title: "Кино", Date: "2026-10-18", Time: ptr("19:00"), Remind: ptr(domain.RemindHour)})
	occ := m.FirstOccurrence().Start

	if ok, err := db.ClaimMomentReminder(ctx, m.ID, m.Sequence, occ); err != nil || !ok {
		t.Fatalf("first claim = %v, %v", ok, err)
	}
	if ok, _ := db.ClaimMomentReminder(ctx, m.ID, m.Sequence, occ); ok {
		t.Fatal("the same occurrence was claimed twice")
	}
	// After a restart, the database still knows.
	got, _ := db.GetMoment(ctx, m.ID)
	if got.RemindedFor == nil || !got.RemindedFor.Equal(occ) {
		t.Fatalf("reminded_for = %v", got.RemindedFor)
	}
	// A claim read before a schedule change loses.
	moved, err := db.ModifyMoment(ctx, m.ID, func(m *domain.Moment) error {
		return m.Apply(domain.MomentPatch{Time: domain.Some(ptr("20:00"))}, testNow)
	})
	newOcc := moved.FirstOccurrence().Start
	// A new time is a new occurrence: the claim for the old one does not cover it.
	if err != nil || moved.RemindedFor == nil || moved.RemindedFor.Equal(newOcc) {
		t.Fatalf("a new time must leave the new occurrence unclaimed: %+v, %v", moved, err)
	}
	if ok, _ := db.ClaimMomentReminder(ctx, m.ID, m.Sequence, newOcc); ok {
		t.Fatal("a claim with a stale sequence must fail")
	}
	if ok, _ := db.ClaimMomentReminder(ctx, m.ID, moved.Sequence, newOcc); !ok {
		t.Fatal("the new occurrence must be claimable")
	}
	if ok, _ := db.ClaimMomentReminder(ctx, 999, 0, newOcc); ok {
		t.Fatal("a missing moment cannot be claimed")
	}
}

func TestCalendarFeeds(t *testing.T) {
	db, _ := openTestDB(t)
	ctx := context.Background()
	if _, err := db.GetCalendarFeed(ctx, 111); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("no feed yet: %v", err)
	}
	if err := db.DeactivateCalendarFeed(ctx, 111); err != nil {
		t.Fatalf("switching off a missing feed: %v", err)
	}
	enable := func(user domain.UserID, at time.Time) domain.CalendarFeed {
		t.Helper()
		f, err := db.ModifyCalendarFeed(ctx, user, func(f *domain.CalendarFeed) error {
			f.Enable(at)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	f := enable(111, testNow)
	if f.UserID != 111 || f.Generation != 1 || !f.Active || !f.CreatedAt.Equal(testNow) || f.LastUsedAt != nil {
		t.Fatalf("enabled feed %+v", f)
	}
	enable(222, testNow)
	if got, _ := db.GetCalendarFeed(ctx, 111); !reflect.DeepEqual(got, f) {
		t.Fatalf("stored %+v, want %+v", got, f)
	}

	// Touches are throttled by the caller's staleness bound.
	used := testNow.Add(time.Minute)
	if err := db.TouchCalendarFeed(ctx, 111, used, used.Add(-5*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := db.TouchCalendarFeed(ctx, 111, used.Add(time.Minute), used.Add(-4*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.GetCalendarFeed(ctx, 111); got.LastUsedAt == nil || !got.LastUsedAt.Equal(used) {
		t.Fatalf("last used %v, want %v", got.LastUsedAt, used)
	}

	if err := db.DeactivateCalendarFeed(ctx, 111); err != nil {
		t.Fatal(err)
	}
	active, err := db.ListActiveCalendarFeeds(ctx)
	if err != nil || len(active) != 1 || active[0].UserID != 222 {
		t.Fatalf("active feeds %+v, %v", active, err)
	}
	if err := db.TouchCalendarFeed(ctx, 111, used.Add(time.Hour), used.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.GetCalendarFeed(ctx, 111); got.Active || got.Generation != 1 || !got.LastUsedAt.Equal(used) {
		t.Fatalf("an inactive feed is neither touched nor forgotten: %+v", got)
	}
	if again := enable(111, testNow.Add(time.Hour)); again.Generation != 2 || again.LastUsedAt != nil {
		t.Fatalf("re-enabled feed %+v", again)
	}
}

// A version-2 database (the previous release) upgrades to the calendar,
// and moments can point at the wishes it already had.
func TestUpgradeFromV2AddsTheCalendar(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "prod.db")
	old := openAtVersion(t, path, 2)
	seedV1(t, old)
	before := snapshotV1(t, old)
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := Open(ctx, path, nil)
	if err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	defer db.Close()
	assertLatestSchema(t, db)
	if after := snapshotV1(t, db); !reflect.DeepEqual(after, before) {
		t.Fatal("the upgrade to version 3 changed old rows")
	}
	m := mustMoment(t, db, domain.MomentDraft{Title: "Вылет в Токио", Date: "2027-04-01", WishID: ptr(domain.WishID(1))})
	if got, err := db.GetMoment(ctx, m.ID); err != nil || *got.WishID != 1 {
		t.Fatalf("moment of an old wish: %+v, %v", got, err)
	}
}
