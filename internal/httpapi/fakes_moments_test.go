package httpapi

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/Mikkkin/dreamer-bot/internal/domain"
)

// fakeMoments runs the real domain rules over an in-memory calendar.
type fakeMoments struct{ db *fakeDB }

func (f fakeMoments) List(context.Context) ([]domain.Moment, error) {
	f.db.mu.Lock()
	defer f.db.mu.Unlock()
	out := make([]domain.Moment, 0, len(f.db.moments))
	for _, m := range f.db.moments {
		out = append(out, m)
	}
	slices.SortFunc(out, func(a, b domain.Moment) int {
		return cmp.Or(a.Date.Compare(b.Date), cmp.Compare(clockOf(a), clockOf(b)), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}

func clockOf(m domain.Moment) int {
	if m.Time == nil {
		return -1
	}
	return int(*m.Time)
}

func (f fakeMoments) Get(_ context.Context, id domain.MomentID) (domain.Moment, error) {
	f.db.mu.Lock()
	defer f.db.mu.Unlock()
	m, ok := f.db.moments[id]
	if !ok {
		return domain.Moment{}, domain.ErrNotFound
	}
	return m, nil
}

func (f fakeMoments) Create(_ context.Context, actor domain.UserID, d domain.MomentDraft) (domain.Moment, error) {
	m, err := domain.NewMoment(d, actor, f.db.now)
	if err != nil {
		return domain.Moment{}, err
	}
	if m.ForUser != nil && !slices.Contains(f.db.whitelist, *m.ForUser) {
		return domain.Moment{}, &domain.ValidationError{Field: "for_user", Message: "такого человека нет в списке"}
	}
	f.db.mu.Lock()
	defer f.db.mu.Unlock()
	if m.WishID != nil {
		if _, ok := f.db.wishes[*m.WishID]; !ok {
			return domain.Moment{}, &domain.ValidationError{Field: "wish_id", Message: "мечта не найдена"}
		}
	}
	if len(f.db.moments) >= domain.MaxMoments {
		return domain.Moment{}, domain.ErrLimitExceeded
	}
	m.ID = domain.MomentID(f.db.id())
	f.db.moments[m.ID] = m
	return m, nil
}

func (f fakeMoments) Update(_ context.Context, _ domain.UserID, id domain.MomentID, p domain.MomentPatch) (domain.Moment, error) {
	f.db.mu.Lock()
	defer f.db.mu.Unlock()
	m, ok := f.db.moments[id]
	if !ok {
		return domain.Moment{}, domain.ErrNotFound
	}
	if err := m.Apply(p, f.db.now); err != nil {
		return domain.Moment{}, err
	}
	f.db.moments[id] = m
	return m, nil
}

func (f fakeMoments) Delete(_ context.Context, _ domain.UserID, id domain.MomentID) error {
	f.db.mu.Lock()
	defer f.db.mu.Unlock()
	if _, ok := f.db.moments[id]; !ok {
		return domain.ErrNotFound
	}
	delete(f.db.moments, id)
	return nil
}

func (f fakeMoments) Upcoming(ctx context.Context, until time.Time) ([]domain.Happening, error) {
	all, _ := f.List(ctx)
	return domain.Upcoming(all, f.db.now, until), nil
}

func (fakeMoments) DueReminders(context.Context) ([]domain.Happening, error) { return nil, nil }

func (fakeMoments) ClaimReminder(context.Context, domain.Happening) (bool, error) { return false, nil }

type fakeFeeds struct{ db *fakeDB }

func (f fakeFeeds) Get(_ context.Context, user domain.UserID) (domain.CalendarFeed, bool, error) {
	f.db.mu.Lock()
	defer f.db.mu.Unlock()
	feed, ok := f.db.feeds[user]
	return feed, ok && feed.Active, nil
}

func (f fakeFeeds) Enable(_ context.Context, user domain.UserID) (domain.CalendarFeed, error) {
	f.db.mu.Lock()
	defer f.db.mu.Unlock()
	feed := f.db.feeds[user]
	feed.UserID = user
	feed.Enable(f.db.now)
	f.db.feeds[user] = feed
	return feed, nil
}

func (f fakeFeeds) Reset(_ context.Context, user domain.UserID) (domain.CalendarFeed, error) {
	f.db.mu.Lock()
	defer f.db.mu.Unlock()
	feed := f.db.feeds[user]
	feed.UserID = user
	feed.Reset(f.db.now)
	f.db.feeds[user] = feed
	return feed, nil
}

func (f fakeFeeds) Disable(_ context.Context, user domain.UserID) error {
	f.db.mu.Lock()
	defer f.db.mu.Unlock()
	if feed, ok := f.db.feeds[user]; ok {
		feed.Active = false
		f.db.feeds[user] = feed
	}
	return nil
}

// Active returns every active feed, like the service but without its
// whitelist filter, so the adapter's own whitelist check is exercised.
func (f fakeFeeds) Active(context.Context) ([]domain.CalendarFeed, error) {
	f.db.mu.Lock()
	defer f.db.mu.Unlock()
	var out []domain.CalendarFeed
	for _, feed := range f.db.feeds {
		if feed.Active {
			out = append(out, feed)
		}
	}
	return out, nil
}

func (f fakeFeeds) Used(_ context.Context, user domain.UserID) error {
	f.db.mu.Lock()
	defer f.db.mu.Unlock()
	if feed, ok := f.db.feeds[user]; ok {
		now := f.db.now
		feed.LastUsedAt = &now
		f.db.feeds[user] = feed
	}
	return nil
}
