package domain

import (
	"cmp"
	"slices"
	"time"
	"unicode/utf8"
)

// MomentID identifies a moment of the shared calendar («Планы»).
type MomentID int64

const (
	// MaxMoments caps the calendar. A couple adds a few moments a week, so
	// this is decades of plans while bounding the feed and the reminders.
	MaxMoments = 2000
	// MaxMomentWhyLen caps «почему»: a sentence or two, not a diary.
	MaxMomentWhyLen = 500
	// maxMomentSpan is how many days an all-day moment may last after its
	// first day: 365 days in all at most, so yearly occurrences never overlap.
	maxMomentSpan = 364
	// allDayReminderHour is when an all-day moment is reminded of, local
	// time in its zone.
	allDayReminderHour = 9
	// feedHistory is how far back the subscription feed keeps one-off
	// moments; yearly ones are always in it.
	feedHistory = 365 * 24 * time.Hour
)

// Repeat says whether a moment comes back every year.
type Repeat string

const (
	RepeatNone   Repeat = "none"
	RepeatYearly Repeat = "yearly"
)

// ParseRepeat validates a repeat rule.
func ParseRepeat(raw string) (Repeat, error) {
	switch r := Repeat(raw); r {
	case RepeatNone, RepeatYearly:
		return r, nil
	default:
		return "", invalid("repeat", "повтор может быть только «none» или «yearly»")
	}
}

// Reminders, in minutes before a timed moment. For an all-day moment they
// count from 09:00 of its day: the same day, the day before, a week before.
const (
	RemindAtStart = 0
	RemindHour    = 60
	RemindDay     = 1440
	RemindWeek    = 10080
)

// Moment is a plan in the shared calendar: what happens, when and why. The
// time is civil: a date, an optional wall-clock time and the IANA zone of
// the person who planned it. Instants are derived from them, so a dinner
// at 19:00 stays at 19:00 across a DST change.
type Moment struct {
	ID    MomentID
	Title string
	Why   string
	Date  CivilDate
	// EndDate is the last day (inclusive) of an all-day moment that lasts
	// several days; nil for a single day and for timed moments.
	EndDate *CivilDate
	// Time is nil for an all-day moment. EndTime (same day, after Time) is
	// optional; without it a timed moment lasts an hour.
	Time    *ClockTime
	EndTime *ClockTime
	TZ      string
	Repeat  Repeat
	// Remind is nil without a reminder, otherwise one of the Remind*
	// constants.
	Remind *int
	// ForUser is whom the moment is for; nil means both of us.
	ForUser  *UserID
	WishID   *WishID
	AuthorID UserID
	// Sequence counts schedule changes, so calendar apps replace their copy
	// (RFC 5545 SEQUENCE).
	Sequence int
	// RemindedFor is the start of the occurrence whose reminder was sent.
	// A new start is a new occurrence and a new reminder advance clears it,
	// so either is reminded of again.
	RemindedFor *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// MomentDraft is the raw input for a new moment; NewMoment validates it.
// Dates are "YYYY-MM-DD" and times "HH:MM" as typed.
type MomentDraft struct {
	Title   string
	Why     string
	Date    string
	EndDate *string
	Time    *string
	EndTime *string
	TZ      string
	Repeat  string
	Remind  *int
	ForUser *UserID
	WishID  *WishID
}

// NewMoment validates the draft and builds a moment planned by author.
// Whether ForUser and WishID exist is for the caller to check.
func NewMoment(d MomentDraft, author UserID, now time.Time) (Moment, error) {
	m := Moment{AuthorID: author, Remind: clone(d.Remind), ForUser: clone(d.ForUser), WishID: clone(d.WishID)}
	var err error
	if m.Title, err = NormalizeTitle(d.Title); err != nil {
		return Moment{}, err
	}
	if m.Why, err = normalizeWhy(d.Why); err != nil {
		return Moment{}, err
	}
	if m.Date, err = parseCivilDate("date", d.Date); err != nil {
		return Moment{}, err
	}
	if m.EndDate, err = parseOptionalDate("end_date", d.EndDate); err != nil {
		return Moment{}, err
	}
	if m.Time, err = parseOptionalClock("time", d.Time); err != nil {
		return Moment{}, err
	}
	if m.EndTime, err = parseOptionalClock("end_time", d.EndTime); err != nil {
		return Moment{}, err
	}
	if m.TZ, err = parseZone(d.TZ); err != nil {
		return Moment{}, err
	}
	if m.Repeat, err = ParseRepeat(d.Repeat); err != nil {
		return Moment{}, err
	}
	if err := m.checkSchedule(); err != nil {
		return Moment{}, err
	}
	now = now.UTC()
	m.CreatedAt, m.UpdatedAt = now, now
	return m, nil
}

// MomentPatch is a partial update; only fields with Set=true change. A nil
// value clears a nullable field: no end date, all day (which also drops the
// end time unless the patch sets one), no reminder, both of us, no wish.
type MomentPatch struct {
	Title   Optional[string]
	Why     Optional[string]
	Date    Optional[string]
	EndDate Optional[*string]
	Time    Optional[*string]
	EndTime Optional[*string]
	TZ      Optional[string]
	Repeat  Optional[string]
	Remind  Optional[*int]
	ForUser Optional[*UserID]
	WishID  Optional[*WishID]
}

// Apply validates the moment as it would be after the patch, not each
// field alone (turning a timed moment into an all-day one while it is
// reminded of an hour before is an error), and only then mutates it. A
// schedule change bumps Sequence; a new reminder advance re-arms it.
func (m *Moment) Apply(p MomentPatch, now time.Time) error {
	next := *m
	var err error
	if p.Title.Set {
		if next.Title, err = NormalizeTitle(p.Title.Value); err != nil {
			return err
		}
	}
	if p.Why.Set {
		if next.Why, err = normalizeWhy(p.Why.Value); err != nil {
			return err
		}
	}
	if p.Date.Set {
		if next.Date, err = parseCivilDate("date", p.Date.Value); err != nil {
			return err
		}
	}
	if p.EndDate.Set {
		if next.EndDate, err = parseOptionalDate("end_date", p.EndDate.Value); err != nil {
			return err
		}
	}
	if p.Time.Set {
		if next.Time, err = parseOptionalClock("time", p.Time.Value); err != nil {
			return err
		}
		if next.Time == nil {
			next.EndTime = nil // all day now; an end time set below is an error
		}
	}
	if p.EndTime.Set {
		if next.EndTime, err = parseOptionalClock("end_time", p.EndTime.Value); err != nil {
			return err
		}
	}
	if p.TZ.Set {
		if next.TZ, err = parseZone(p.TZ.Value); err != nil {
			return err
		}
	}
	if p.Repeat.Set {
		if next.Repeat, err = ParseRepeat(p.Repeat.Value); err != nil {
			return err
		}
	}
	if p.Remind.Set {
		next.Remind = clone(p.Remind.Value)
	}
	if p.ForUser.Set {
		next.ForUser = clone(p.ForUser.Value)
	}
	if p.WishID.Set {
		next.WishID = clone(p.WishID.Value)
	}
	if err := next.checkSchedule(); err != nil {
		return err
	}
	if !next.sameSchedule(*m) {
		next.Sequence++
	}
	// A reminder is sent once per occurrence start: a moved start is a new
	// occurrence anyway, so only a new advance re-arms it. Clearing it on any
	// schedule change would send the same reminder again after, say, a new
	// end time.
	if !equalPtr(next.Remind, m.Remind) {
		next.RemindedFor = nil
	}
	next.UpdatedAt = now.UTC()
	*m = next
	return nil
}

// checkSchedule validates how the fields fit together and normalizes an end
// date equal to the date to a single day.
func (m *Moment) checkSchedule() error {
	if m.EndDate != nil && *m.EndDate == m.Date {
		m.EndDate = nil
	}
	if m.EndDate != nil {
		switch {
		case m.Time != nil:
			return invalid("end_date", "дата окончания бывает только у событий на весь день")
		case m.EndDate.Before(m.Date):
			return invalid("end_date", "окончание не может быть раньше начала")
		case m.Date.DaysUntil(*m.EndDate) > maxMomentSpan:
			return invalid("end_date", "событие не может длиться дольше года")
		}
	}
	if m.EndTime != nil {
		switch {
		case m.Time == nil:
			return invalid("end_time", "время окончания указывается вместе со временем начала")
		case *m.EndTime <= *m.Time:
			return invalid("end_time", "окончание должно быть позже начала")
		}
	}
	if m.Remind != nil {
		switch *m.Remind {
		case RemindAtStart, RemindDay, RemindWeek:
		case RemindHour:
			if m.Time == nil {
				return invalid("remind", "напоминание за час бывает только у событий со временем")
			}
		default:
			return invalid("remind", "такого напоминания нет")
		}
	}
	return nil
}

func normalizeWhy(raw string) (string, error) {
	s := cleanText(raw, true)
	if utf8.RuneCountInString(s) > MaxMomentWhyLen {
		return "", invalid("why", "«почему» слишком длинное (максимум 500 символов)")
	}
	return s, nil
}

// SameWhen reports whether o happens at the same time as m: date, end,
// time, end time and zone. A different date is worth telling the partner;
// a new reminder or repeat rule is not.
func (m Moment) SameWhen(o Moment) bool {
	return m.Date == o.Date && equalPtr(m.EndDate, o.EndDate) && equalPtr(m.Time, o.Time) &&
		equalPtr(m.EndTime, o.EndTime) && m.TZ == o.TZ
}

// sameSchedule extends SameWhen with what calendar apps and the reminders
// depend on as well.
func (m Moment) sameSchedule(o Moment) bool {
	return m.SameWhen(o) && m.Repeat == o.Repeat && equalPtr(m.Remind, o.Remind)
}

// AllDay reports a moment without a time.
func (m Moment) AllDay() bool { return m.Time == nil }

// Location returns the moment's zone. Validation guarantees it loads; UTC
// is only a guard against a tz database that lost a zone.
func (m Moment) Location() *time.Location {
	loc, err := LoadZone(m.TZ)
	if err != nil {
		return time.UTC
	}
	return loc
}

// Occurrence is one time a moment happens: the civil days it covers (Date
// to LastDate inclusive) and the instants it starts and ends (End is
// exclusive: the midnight after the last day of an all-day moment, the end
// time or an hour after the start of a timed one).
type Occurrence struct {
	Date     CivilDate
	LastDate CivilDate
	Start    time.Time
	End      time.Time
}

// occurrence returns the occurrence in year; a one-off moment has a single
// occurrence, whatever year is asked. A yearly moment of 29 February falls
// on the 28th in common years.
func (m Moment) occurrence(year int, loc *time.Location) Occurrence {
	first := m.Date
	if m.Repeat == RepeatYearly {
		first = CivilDate{Year: year, Month: m.Date.Month, Day: m.Date.Day}
		if first.Month == time.February && first.Day == 29 && !isLeap(year) {
			first.Day = 28
		}
	}
	o := Occurrence{Date: first, LastDate: first}
	if m.EndDate != nil {
		o.LastDate = first.AddDays(m.Date.DaysUntil(*m.EndDate))
	}
	if m.Time == nil {
		o.Start, o.End = first.In(loc), o.LastDate.AddDays(1).In(loc)
		return o
	}
	o.Start = first.At(*m.Time, loc)
	o.End = o.Start.Add(time.Hour)
	if m.EndTime != nil {
		if end := first.At(*m.EndTime, loc); end.After(o.Start) {
			o.End = end
		}
	}
	return o
}

// FirstOccurrence is the occurrence on the moment's own date.
func (m Moment) FirstOccurrence() Occurrence { return m.occurrence(m.Date.Year, m.Location()) }

// NextOccurrence returns the first occurrence that has not ended at t: the
// one in progress or the next one. A one-off moment that is over has none.
func (m Moment) NextOccurrence(t time.Time) (Occurrence, bool) {
	loc := m.Location()
	if m.Repeat != RepeatYearly {
		o := m.occurrence(m.Date.Year, loc)
		return o, o.End.After(t)
	}
	// An occurrence lasts at most a year, so last year's may still be in
	// progress and next year's has surely not ended.
	for y := max(t.In(loc).Year()-1, m.Date.Year); ; y++ {
		if o := m.occurrence(y, loc); o.End.After(t) {
			return o, true
		}
	}
}

// ReminderAt returns when the reminder of o fires: Remind minutes before a
// timed moment starts; for an all-day moment at 09:00 in its zone on its
// first day, the day before or a week before. ok is false without a
// reminder.
func (m Moment) ReminderAt(o Occurrence) (at time.Time, ok bool) {
	if m.Remind == nil {
		return time.Time{}, false
	}
	if m.Time != nil {
		return o.Start.Add(-time.Duration(*m.Remind) * time.Minute), true
	}
	day := o.Date.AddDays(-*m.Remind / RemindDay)
	return day.At(ClockTime(allDayReminderHour*60), m.Location()), true
}

// reminderGrace is how long after it fires a reminder may still go out (the
// bot may have been down): as long as the advance itself, at least 15
// minutes and at most 6 hours, so nobody hears of a dinner at 3 a.m.
func reminderGrace(remind int) time.Duration {
	return min(max(time.Duration(remind)*time.Minute, 15*time.Minute), 6*time.Hour)
}

// DueReminder returns the occurrence whose reminder is due at now: it fired
// no longer ago than its grace period and, for a reminder ahead of a timed
// moment, the moment has not started yet. Whether it was sent already is
// RemindedFor's business.
func (m Moment) DueReminder(now time.Time) (Occurrence, bool) {
	if m.Remind == nil {
		return Occurrence{}, false
	}
	loc := m.Location()
	first, last := m.Date.Year, m.Date.Year
	if m.Repeat == RepeatYearly {
		// A reminder fires at most a week ahead, so only the occurrences of
		// the neighbouring years can be due.
		y := now.In(loc).Year()
		first, last = max(y-1, m.Date.Year), y+1
	}
	for y := first; y <= last; y++ {
		o := m.occurrence(y, loc)
		fire, _ := m.ReminderAt(o)
		if now.Before(fire) || !now.Before(fire.Add(reminderGrace(*m.Remind))) {
			continue
		}
		if m.Time != nil && *m.Remind > 0 && !now.Before(o.Start) {
			continue
		}
		return o, true
	}
	return Occurrence{}, false
}

// InFeed reports whether the moment belongs in the subscription feed at
// now: every yearly moment and the one-off moments that ended less than a
// year ago or are still ahead. Older ones would only weigh on every refresh.
func (m Moment) InFeed(now time.Time) bool {
	return m.Repeat == RepeatYearly || m.FirstOccurrence().End.After(now.Add(-feedHistory))
}

// Happening is a moment with one of its occurrences: an upcoming plan or a
// reminder to send.
type Happening struct {
	Moment     Moment
	Occurrence Occurrence
}

// Upcoming lists the next occurrence of every moment that has not ended at
// now and starts before until, soonest first; all-day moments come before
// the timed ones of their day.
func Upcoming(moments []Moment, now, until time.Time) []Happening {
	var out []Happening
	for _, m := range moments {
		if o, ok := m.NextOccurrence(now); ok && o.Start.Before(until) {
			out = append(out, Happening{Moment: m, Occurrence: o})
		}
	}
	slices.SortFunc(out, func(a, b Happening) int {
		return cmp.Or(a.Occurrence.Start.Compare(b.Occurrence.Start), cmp.Compare(a.Moment.ID, b.Moment.ID))
	})
	return out
}

func clone[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func equalPtr[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
