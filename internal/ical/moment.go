package ical

import (
	"strconv"
	"strings"
	"time"

	"github.com/Mikkkin/dreamer-bot/internal/domain"
)

// MomentEvent describes a moment of the shared calendar. firstName names a
// person by first name only: the .ics leaves the app, so no Telegram IDs
// or usernames go into it. now places a yearly timed moment (see below).
func MomentEvent(m domain.Moment, firstName func(domain.UserID) string, now time.Time) Event {
	e := Event{
		UID:         MomentUID(m.ID),
		Summary:     m.Title,
		Description: description(m, firstName),
		Sequence:    m.Sequence,
		Modified:    m.UpdatedAt,
	}
	if m.Repeat == domain.RepeatYearly {
		e.RRule = "FREQ=YEARLY"
		if m.Date.Month == time.February && m.Date.Day == 29 {
			// Plain FREQ=YEARLY skips the years without a 29 February; the
			// last day of February is what the app reminds of, too.
			e.RRule = "FREQ=YEARLY;BYMONTH=2;BYMONTHDAY=-1"
		}
	}
	o := m.FirstOccurrence()
	switch {
	case m.AllDay():
		e.AllDay = true
		e.StartDate, e.EndDate = o.Date, o.LastDate.AddDays(1)
	case m.Repeat == domain.RepeatYearly:
		// A timed yearly moment needs a VTIMEZONE reaching back to its
		// first occurrence. Starting the series last year instead keeps
		// that small for a birthday set decades ago and changes nothing a
		// calendar shows from now on.
		loc := m.Location()
		if y := max(m.Date.Year, now.In(loc).Year()-1); y != m.Date.Year {
			moved := m
			moved.Date.Year = y // a 29 February falls on the 28th in a common year
			o = moved.FirstOccurrence()
		}
		e.Start, e.End, e.Zone = o.Start, o.End, loc
	default:
		e.Start, e.End = o.Start, o.End
	}
	return e
}

// MomentUID is the stable UID of a moment's event: calendar apps match
// updates by it, so it never depends on anything that can change.
func MomentUID(id domain.MomentID) string {
	return "moment-" + strconv.FormatInt(int64(id), 10) + "@dreamer-bot"
}

// description is «почему», then for whom and who planned it.
func description(m domain.Moment, firstName func(domain.UserID) string) string {
	var b strings.Builder
	if m.Why != "" {
		b.WriteString(m.Why)
		b.WriteString("\n\n")
	}
	if m.ForUser != nil {
		b.WriteString("Для кого: " + firstName(*m.ForUser))
	} else {
		b.WriteString("Для нас обоих")
	}
	b.WriteString("\nАвтор: " + firstName(m.AuthorID))
	return b.String()
}
