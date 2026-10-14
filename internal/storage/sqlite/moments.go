package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/Mikkkin/dreamer-bot/internal/domain"
)

const momentColumns = `id, title, why, start_date, end_date, start_min, end_min, tz, repeat, remind_min,
	for_user, wish_id, author_id, sequence, reminded_for, created_at, updated_at`

// momentOrder is the agenda order. NULL sorts first in SQLite, so all-day
// moments come before the timed ones of their day.
const momentOrder = ` ORDER BY start_date, start_min, id`

func scanMoment(s scanner) (domain.Moment, error) {
	var (
		m                domain.Moment
		start            string
		end              sql.Null[string]
		startMin, endMin sql.Null[int64]
		repeat           string
		remind           sql.Null[int64]
		forUser          sql.Null[domain.UserID]
		wish             sql.Null[domain.WishID]
		reminded         sql.Null[int64]
		created, updated int64
	)
	if err := s.Scan(&m.ID, &m.Title, &m.Why, &start, &end, &startMin, &endMin, &m.TZ, &repeat, &remind,
		&forUser, &wish, &m.AuthorID, &m.Sequence, &reminded, &created, &updated); err != nil {
		return domain.Moment{}, err
	}
	var err error
	if m.Date, err = domain.ParseCivilDate(start); err != nil {
		return domain.Moment{}, fmt.Errorf("moment %d: stored date: %w", m.ID, err)
	}
	if end.Valid {
		d, err := domain.ParseCivilDate(end.V)
		if err != nil {
			return domain.Moment{}, fmt.Errorf("moment %d: stored end date: %w", m.ID, err)
		}
		m.EndDate = &d
	}
	m.Time = clockPtr(startMin)
	m.EndTime = clockPtr(endMin)
	m.Repeat = domain.Repeat(repeat)
	if remind.Valid {
		v := int(remind.V)
		m.Remind = &v
	}
	if forUser.Valid {
		m.ForUser = &forUser.V
	}
	if wish.Valid {
		m.WishID = &wish.V
	}
	m.RemindedFor = timePtr(reminded)
	m.CreatedAt = fromMillis(created)
	m.UpdatedAt = fromMillis(updated)
	return m, nil
}

func clockPtr(v sql.Null[int64]) *domain.ClockTime {
	if !v.Valid {
		return nil
	}
	c := domain.ClockTime(v.V)
	return &c
}

// momentArgs are the stored columns of m after id, in momentColumns order.
func momentArgs(m domain.Moment) []any {
	var end, startMin, endMin, remind, forUser, wish any
	if m.EndDate != nil {
		end = m.EndDate.String()
	}
	if m.Time != nil {
		startMin = int64(*m.Time)
	}
	if m.EndTime != nil {
		endMin = int64(*m.EndTime)
	}
	if m.Remind != nil {
		remind = int64(*m.Remind)
	}
	if m.ForUser != nil {
		forUser = int64(*m.ForUser)
	}
	if m.WishID != nil {
		wish = int64(*m.WishID)
	}
	return []any{m.Title, m.Why, m.Date.String(), end, startMin, endMin, m.TZ, string(m.Repeat), remind,
		forUser, wish, int64(m.AuthorID), m.Sequence, nullableMillis(m.RemindedFor),
		toMillis(m.CreatedAt), toMillis(m.UpdatedAt)}
}

// momentWriteError maps a vanished wish (foreign key) to domain.ErrConflict.
func momentWriteError(err error, what string) error {
	if isForeignKeyViolation(err) {
		return fmt.Errorf("%s: the wish no longer exists: %w", what, domain.ErrConflict)
	}
	return fmt.Errorf("sqlite: %s: %w", what, err)
}

// InsertMoment counts the calendar and inserts in one transaction, so two
// concurrent inserts cannot both slip under the limit.
func (db *DB) InsertMoment(ctx context.Context, m domain.Moment, limit int) (domain.Moment, error) {
	err := db.withTx(ctx, func(tx *sql.Tx) error {
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM moments`).Scan(&count); err != nil {
			return fmt.Errorf("sqlite: count moments: %w", err)
		}
		if count >= limit {
			return fmt.Errorf("calendar has %d moments: %w", count, domain.ErrLimitExceeded)
		}
		if err := tx.QueryRowContext(ctx, `
			INSERT INTO moments (title, why, start_date, end_date, start_min, end_min, tz, repeat, remind_min,
				for_user, wish_id, author_id, sequence, reminded_for, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			RETURNING id`, momentArgs(m)...).Scan(&m.ID); err != nil {
			return momentWriteError(err, "insert moment")
		}
		return nil
	})
	if err != nil {
		return domain.Moment{}, err
	}
	return m, nil
}

// GetMoment returns one moment.
func (db *DB) GetMoment(ctx context.Context, id domain.MomentID) (domain.Moment, error) {
	m, err := scanMoment(db.sql.QueryRowContext(ctx, `SELECT `+momentColumns+` FROM moments WHERE id = ?`, id))
	if err != nil {
		return domain.Moment{}, notFound(err, "moment", int64(id))
	}
	return m, nil
}

// ListMoments returns the whole calendar in agenda order.
func (db *DB) ListMoments(ctx context.Context) ([]domain.Moment, error) {
	rows, err := db.sql.QueryContext(ctx, `SELECT `+momentColumns+` FROM moments`+momentOrder)
	if err != nil {
		return nil, fmt.Errorf("sqlite: list moments: %w", err)
	}
	defer rows.Close()
	out := []domain.Moment{}
	for rows.Next() {
		m, err := scanMoment(rows)
		if err != nil {
			return nil, fmt.Errorf("sqlite: scan moment: %w", err)
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sqlite: list moments: %w", err)
	}
	return out, nil
}

// ModifyMoment applies fn to the stored moment inside a write transaction.
func (db *DB) ModifyMoment(ctx context.Context, id domain.MomentID, fn func(*domain.Moment) error) (domain.Moment, error) {
	var m domain.Moment
	err := db.withTx(ctx, func(tx *sql.Tx) error {
		var err error
		m, err = scanMoment(tx.QueryRowContext(ctx, `SELECT `+momentColumns+` FROM moments WHERE id = ?`, id))
		if err != nil {
			return notFound(err, "moment", int64(id))
		}
		if err := fn(&m); err != nil {
			return err
		}
		m.ID = id
		res, err := tx.ExecContext(ctx, `
			UPDATE moments SET title = ?, why = ?, start_date = ?, end_date = ?, start_min = ?, end_min = ?, tz = ?,
				repeat = ?, remind_min = ?, for_user = ?, wish_id = ?, author_id = ?, sequence = ?, reminded_for = ?,
				created_at = ?, updated_at = ?
			WHERE id = ?`, append(momentArgs(m), int64(id))...)
		if err != nil {
			return momentWriteError(err, fmt.Sprintf("update moment %d", id))
		}
		return requireAffected(res, "moment", int64(id))
	})
	if err != nil {
		return domain.Moment{}, err
	}
	return m, nil
}

// DeleteMoment removes one moment and returns the removed row.
func (db *DB) DeleteMoment(ctx context.Context, id domain.MomentID) (domain.Moment, error) {
	m, err := scanMoment(db.sql.QueryRowContext(ctx, `DELETE FROM moments WHERE id = ? RETURNING `+momentColumns, id))
	if err != nil {
		return domain.Moment{}, notFound(err, "moment", int64(id))
	}
	return m, nil
}

// ClaimMomentReminder is a compare-and-set on reminded_for: of two sweeps
// racing for the same occurrence (or a sweep racing a restart), exactly one
// updates the row.
func (db *DB) ClaimMomentReminder(ctx context.Context, id domain.MomentID, sequence int, occurrence time.Time) (bool, error) {
	at := toMillis(occurrence)
	res, err := db.sql.ExecContext(ctx, `
		UPDATE moments SET reminded_for = ?1
		WHERE id = ?2 AND sequence = ?3 AND remind_min IS NOT NULL AND reminded_for IS NOT ?1`,
		at, id, sequence)
	if err != nil {
		return false, fmt.Errorf("sqlite: claim reminder of moment %d: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("sqlite: claim reminder of moment %d: %w", id, err)
	}
	return n == 1, nil
}

const calendarFeedColumns = `user_id, generation, active, created_at, last_used_at`

func scanCalendarFeed(s scanner) (domain.CalendarFeed, error) {
	var (
		f       domain.CalendarFeed
		created int64
		used    sql.Null[int64]
	)
	if err := s.Scan(&f.UserID, &f.Generation, &f.Active, &created, &used); err != nil {
		return domain.CalendarFeed{}, err
	}
	f.CreatedAt = fromMillis(created)
	f.LastUsedAt = timePtr(used)
	return f, nil
}

// GetCalendarFeed returns the user's feed.
func (db *DB) GetCalendarFeed(ctx context.Context, user domain.UserID) (domain.CalendarFeed, error) {
	f, err := scanCalendarFeed(db.sql.QueryRowContext(ctx,
		`SELECT `+calendarFeedColumns+` FROM calendar_feeds WHERE user_id = ?`, user))
	if err != nil {
		return domain.CalendarFeed{}, notFound(err, "calendar feed of user", int64(user))
	}
	return f, nil
}

// ModifyCalendarFeed upserts the user's feed after fn has changed it.
func (db *DB) ModifyCalendarFeed(ctx context.Context, user domain.UserID, fn func(*domain.CalendarFeed) error) (domain.CalendarFeed, error) {
	var f domain.CalendarFeed
	err := db.withTx(ctx, func(tx *sql.Tx) error {
		var err error
		f, err = scanCalendarFeed(tx.QueryRowContext(ctx,
			`SELECT `+calendarFeedColumns+` FROM calendar_feeds WHERE user_id = ?`, user))
		switch {
		case errors.Is(err, sql.ErrNoRows):
			f = domain.CalendarFeed{UserID: user}
		case err != nil:
			return fmt.Errorf("sqlite: calendar feed of user %d: %w", user, err)
		}
		if err := fn(&f); err != nil {
			return err
		}
		f.UserID = user
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO calendar_feeds (user_id, generation, active, created_at, last_used_at) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (user_id) DO UPDATE SET generation = excluded.generation, active = excluded.active,
				created_at = excluded.created_at, last_used_at = excluded.last_used_at`,
			int64(user), f.Generation, f.Active, toMillis(f.CreatedAt), nullableMillis(f.LastUsedAt)); err != nil {
			return fmt.Errorf("sqlite: save calendar feed of user %d: %w", user, err)
		}
		return nil
	})
	if err != nil {
		return domain.CalendarFeed{}, err
	}
	return f, nil
}

// DeactivateCalendarFeed switches the feed off and keeps its generation, so
// the next one is new.
func (db *DB) DeactivateCalendarFeed(ctx context.Context, user domain.UserID) error {
	if _, err := db.sql.ExecContext(ctx, `UPDATE calendar_feeds SET active = 0 WHERE user_id = ?`, user); err != nil {
		return fmt.Errorf("sqlite: deactivate calendar feed of user %d: %w", user, err)
	}
	return nil
}

// ListActiveCalendarFeeds returns the active feeds by user.
func (db *DB) ListActiveCalendarFeeds(ctx context.Context) ([]domain.CalendarFeed, error) {
	rows, err := db.sql.QueryContext(ctx, `SELECT `+calendarFeedColumns+` FROM calendar_feeds WHERE active = 1 ORDER BY user_id`)
	if err != nil {
		return nil, fmt.Errorf("sqlite: list calendar feeds: %w", err)
	}
	defer rows.Close()
	out := []domain.CalendarFeed{}
	for rows.Next() {
		f, err := scanCalendarFeed(rows)
		if err != nil {
			return nil, fmt.Errorf("sqlite: scan calendar feed: %w", err)
		}
		out = append(out, f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sqlite: list calendar feeds: %w", err)
	}
	return out, nil
}

// TouchCalendarFeed records a fetch of the feed, at most once per
// staleness period: calendar apps poll, and a write per poll is waste.
func (db *DB) TouchCalendarFeed(ctx context.Context, user domain.UserID, at, staleBefore time.Time) error {
	if _, err := db.sql.ExecContext(ctx, `
		UPDATE calendar_feeds SET last_used_at = ?
		WHERE user_id = ? AND active = 1 AND (last_used_at IS NULL OR last_used_at < ?)`,
		toMillis(at), user, toMillis(staleBefore)); err != nil {
		return fmt.Errorf("sqlite: touch calendar feed of user %d: %w", user, err)
	}
	return nil
}
