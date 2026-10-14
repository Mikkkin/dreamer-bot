package service

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/Mikkkin/dreamer-bot/internal/domain"
)

// feedTouchEvery is how often a feed's last use is written: calendar apps
// poll every few minutes, and the app only shows "updated N minutes ago".
const feedTouchEvery = 5 * time.Minute

type momentService struct{ *core }

func (s momentService) List(ctx context.Context) ([]domain.Moment, error) {
	return s.repos.ListMoments(ctx)
}

func (s momentService) Get(ctx context.Context, id domain.MomentID) (domain.Moment, error) {
	return s.repos.GetMoment(ctx, id)
}

func (s momentService) Create(ctx context.Context, actor domain.UserID, d domain.MomentDraft) (domain.Moment, error) {
	m, err := domain.NewMoment(d, actor, s.now())
	if err != nil {
		return domain.Moment{}, err
	}
	if err := s.checkLinks(ctx, m.ForUser, m.WishID); err != nil {
		return domain.Moment{}, err
	}
	m, err = s.repos.InsertMoment(ctx, m, domain.MaxMoments)
	if err != nil {
		return domain.Moment{}, err
	}
	s.log.Info("moment created", slog.Int64("moment_id", int64(m.ID)), slog.Int64("user_id", int64(actor)))
	s.notify(ctx, "moment_created", actor, func(ctx context.Context, r Recipients) {
		s.notifier.MomentCreated(ctx, r, m)
	})
	return m, nil
}

func (s momentService) Update(ctx context.Context, actor domain.UserID, id domain.MomentID, p domain.MomentPatch) (domain.Moment, error) {
	var forUser *domain.UserID
	var wish *domain.WishID
	if p.ForUser.Set {
		forUser = p.ForUser.Value
	}
	if p.WishID.Set {
		wish = p.WishID.Value
	}
	if err := s.checkLinks(ctx, forUser, wish); err != nil {
		return domain.Moment{}, err
	}
	now := s.now()
	var before domain.Moment
	m, err := s.repos.ModifyMoment(ctx, id, func(m *domain.Moment) error {
		before = *m
		return m.Apply(p, now)
	})
	if err != nil {
		return domain.Moment{}, err
	}
	s.log.Info("moment updated", slog.Int64("moment_id", int64(id)), slog.Int64("user_id", int64(actor)))
	if !m.SameWhen(before) {
		s.notify(ctx, "moment_rescheduled", actor, func(ctx context.Context, r Recipients) {
			s.notifier.MomentRescheduled(ctx, r, m)
		})
	}
	return m, nil
}

func (s momentService) Delete(ctx context.Context, actor domain.UserID, id domain.MomentID) error {
	m, err := s.repos.DeleteMoment(ctx, id)
	if err != nil {
		return err
	}
	s.log.Info("moment deleted", slog.Int64("moment_id", int64(id)), slog.Int64("user_id", int64(actor)))
	s.notify(ctx, "moment_deleted", actor, func(ctx context.Context, r Recipients) {
		s.notifier.MomentDeleted(ctx, r, m)
	})
	return nil
}

// checkLinks validates what a moment points at: a whitelisted person and an
// existing wish. A wish deleted right after this check is caught by the
// storage as a conflict.
func (s momentService) checkLinks(ctx context.Context, forUser *domain.UserID, wish *domain.WishID) error {
	if forUser != nil && !s.whitelisted(*forUser) {
		return &domain.ValidationError{Field: "for_user", Message: "такого человека нет в списке"}
	}
	if wish != nil {
		if _, err := s.repos.GetWish(ctx, *wish); err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				return &domain.ValidationError{Field: "wish_id", Message: "мечта не найдена"}
			}
			return err
		}
	}
	return nil
}

func (s momentService) Upcoming(ctx context.Context, until time.Time) ([]domain.Happening, error) {
	moments, err := s.repos.ListMoments(ctx)
	if err != nil {
		return nil, err
	}
	return domain.Upcoming(moments, s.now(), until), nil
}

func (s momentService) DueReminders(ctx context.Context) ([]domain.Happening, error) {
	moments, err := s.repos.ListMoments(ctx)
	if err != nil {
		return nil, err
	}
	now := s.now()
	var due []domain.Happening
	for _, m := range moments {
		o, ok := m.DueReminder(now)
		if !ok || (m.RemindedFor != nil && m.RemindedFor.Equal(o.Start)) {
			continue
		}
		due = append(due, domain.Happening{Moment: m, Occurrence: o})
	}
	return due, nil
}

func (s momentService) ClaimReminder(ctx context.Context, h domain.Happening) (bool, error) {
	return s.repos.ClaimMomentReminder(ctx, h.Moment.ID, h.Moment.Sequence, h.Occurrence.Start)
}

type feedService struct{ *core }

func (s feedService) Get(ctx context.Context, user domain.UserID) (domain.CalendarFeed, bool, error) {
	f, err := s.repos.GetCalendarFeed(ctx, user)
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return domain.CalendarFeed{}, false, nil
	case err != nil:
		return domain.CalendarFeed{}, false, err
	}
	return f, f.Active, nil
}

func (s feedService) Enable(ctx context.Context, user domain.UserID) (domain.CalendarFeed, error) {
	now := s.now()
	var issued bool
	f, err := s.repos.ModifyCalendarFeed(ctx, user, func(f *domain.CalendarFeed) error {
		issued = f.Enable(now)
		return nil
	})
	if err != nil {
		return domain.CalendarFeed{}, err
	}
	if issued {
		s.log.Info("calendar feed enabled", slog.Int64("user_id", int64(user)), slog.Int64("generation", f.Generation))
	}
	return f, nil
}

func (s feedService) Reset(ctx context.Context, user domain.UserID) (domain.CalendarFeed, error) {
	now := s.now()
	f, err := s.repos.ModifyCalendarFeed(ctx, user, func(f *domain.CalendarFeed) error {
		f.Reset(now)
		return nil
	})
	if err != nil {
		return domain.CalendarFeed{}, err
	}
	s.log.Info("calendar feed reset", slog.Int64("user_id", int64(user)), slog.Int64("generation", f.Generation))
	return f, nil
}

func (s feedService) Disable(ctx context.Context, user domain.UserID) error {
	if err := s.repos.DeactivateCalendarFeed(ctx, user); err != nil {
		return err
	}
	s.log.Info("calendar feed disabled", slog.Int64("user_id", int64(user)))
	return nil
}

// Active skips the feeds of people no longer on the whitelist: removing
// someone from the couple stops their calendar too.
func (s feedService) Active(ctx context.Context) ([]domain.CalendarFeed, error) {
	feeds, err := s.repos.ListActiveCalendarFeeds(ctx)
	if err != nil {
		return nil, err
	}
	out := feeds[:0]
	for _, f := range feeds {
		if s.whitelisted(f.UserID) {
			out = append(out, f)
		}
	}
	return out, nil
}

func (s feedService) Used(ctx context.Context, user domain.UserID) error {
	now := s.now()
	return s.repos.TouchCalendarFeed(ctx, user, now, now.Add(-feedTouchEvery))
}
