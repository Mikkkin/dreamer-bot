package bot

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/Mikkkin/dreamer-bot/internal/domain"
)

// fakeMoments keeps the shared calendar in memory. DueReminders and
// ClaimReminder follow the service's contract on the fake clock, so a
// reminder is claimed at most once.
type fakeMoments struct {
	mu    sync.Mutex
	now   func() time.Time
	items map[domain.MomentID]domain.Moment
	err   error // returned by Upcoming and DueReminders when set
}

func (f *fakeMoments) put(m domain.Moment) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.items[m.ID] = m
}

func (f *fakeMoments) sorted() []domain.Moment {
	out := slices.Collect(maps.Values(f.items))
	slices.SortFunc(out, func(a, b domain.Moment) int { return cmp.Compare(a.ID, b.ID) })
	return out
}

func (f *fakeMoments) List(context.Context) ([]domain.Moment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sorted(), nil
}

func (f *fakeMoments) Get(_ context.Context, id domain.MomentID) (domain.Moment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, ok := f.items[id]
	if !ok {
		return domain.Moment{}, domain.ErrNotFound
	}
	return m, nil
}

func (f *fakeMoments) Create(context.Context, domain.UserID, domain.MomentDraft) (domain.Moment, error) {
	return domain.Moment{}, errNotImplemented
}

func (f *fakeMoments) Update(context.Context, domain.UserID, domain.MomentID, domain.MomentPatch) (domain.Moment, error) {
	return domain.Moment{}, errNotImplemented
}

func (f *fakeMoments) Delete(_ context.Context, _ domain.UserID, id domain.MomentID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.items[id]; !ok {
		return domain.ErrNotFound
	}
	delete(f.items, id)
	return nil
}

func (f *fakeMoments) Upcoming(_ context.Context, until time.Time) ([]domain.Happening, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	return domain.Upcoming(f.sorted(), f.now(), until), nil
}

func (f *fakeMoments) DueReminders(context.Context) ([]domain.Happening, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	var out []domain.Happening
	for _, m := range f.sorted() {
		if o, ok := m.DueReminder(f.now()); ok && (m.RemindedFor == nil || !m.RemindedFor.Equal(o.Start)) {
			out = append(out, domain.Happening{Moment: m, Occurrence: o})
		}
	}
	return out, nil
}

func (f *fakeMoments) ClaimReminder(_ context.Context, h domain.Happening) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, ok := f.items[h.Moment.ID]
	if !ok || !m.SameWhen(h.Moment) || m.RemindedFor != nil && m.RemindedFor.Equal(h.Occurrence.Start) {
		return false, nil
	}
	start := h.Occurrence.Start
	m.RemindedFor = &start
	f.items[m.ID] = m
	return true, nil
}

// fakeFeeds stands in for the calendar subscriptions, which the bot does
// not use.
type fakeFeeds struct{}

func (fakeFeeds) Get(context.Context, domain.UserID) (domain.CalendarFeed, bool, error) {
	return domain.CalendarFeed{}, false, errNotImplemented
}

func (fakeFeeds) Enable(context.Context, domain.UserID) (domain.CalendarFeed, error) {
	return domain.CalendarFeed{}, errNotImplemented
}

func (fakeFeeds) Reset(context.Context, domain.UserID) (domain.CalendarFeed, error) {
	return domain.CalendarFeed{}, errNotImplemented
}

func (fakeFeeds) Disable(context.Context, domain.UserID) error { return errNotImplemented }

func (fakeFeeds) Active(context.Context) ([]domain.CalendarFeed, error) {
	return nil, errNotImplemented
}

func (fakeFeeds) Used(context.Context, domain.UserID) error { return errNotImplemented }
