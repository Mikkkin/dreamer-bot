// Package ical writes iCalendar objects (RFC 5545) for the shared calendar:
// the subscription feed that calendar apps poll and the .ics of a single
// moment. It writes only what those two need, by hand, so that the server
// keeps no calendar dependency.
package ical

import (
	"bytes"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Mikkkin/dreamer-bot/internal/domain"
)

const (
	// CalendarName is the title calendar apps give the shared calendar.
	CalendarName = "Наши планы"
	prodID       = "-//Mikkkin//dreamer-bot//RU"
	// maxLine is the longest physical line in octets, CRLF excluded.
	maxLine = 75
	// zoneYears is how far past now a VTIMEZONE spells out the transitions
	// of its zone; a yearly moment rarely matters to anyone further ahead.
	zoneYears = 15
	// refresh asks subscribers to poll every hour. Apple honours it only
	// loosely, but without it some clients wait a day or a week.
	refresh = "PT1H"

	stampLayout = "20060102T150405Z"
	localLayout = "20060102T150405"
	dateLayout  = "20060102"
)

// Calendar is one VCALENDAR.
type Calendar struct {
	// Name is the calendar's title (NAME and X-WR-CALNAME); empty omits it.
	Name string
	// Feed marks a subscription, which tells clients how often to refresh.
	Feed bool
	// Now bounds the time zone definitions: they run until zoneYears after
	// it (or after the latest event). It is not written itself; the output
	// changes with it only once a year, when the zone window or the start of
	// a moved yearly series (MomentEvent) moves on.
	Now    time.Time
	Events []Event
}

// Event is one VEVENT. An all-day event is dated by StartDate and EndDate;
// a timed one by Start and End.
type Event struct {
	UID         string
	Summary     string
	Description string
	Sequence    int
	// Modified is written as both DTSTAMP and LAST-MODIFIED. RFC 5545 wants
	// DTSTAMP to be when the object was created, but the last change keeps
	// the output deterministic, which ETags and tests rely on.
	Modified time.Time
	AllDay   bool
	// StartDate and EndDate date an all-day event; EndDate is exclusive.
	StartDate, EndDate domain.CivilDate
	// Start and End time a timed event, End exclusive. With Zone they are
	// written as wall time in that zone (TZID), and the calendar gets a
	// VTIMEZONE for it; otherwise in UTC.
	Start, End time.Time
	Zone       *time.Location
	// RRule is the recurrence rule without the property name, such as
	// "FREQ=YEARLY"; empty for a one-off event.
	RRule string
}

// Write writes cal as an iCalendar object: CRLF line endings, lines folded
// at 75 octets without splitting a UTF-8 sequence.
func Write(w io.Writer, cal Calendar) error {
	var b builder
	b.line("BEGIN:VCALENDAR")
	b.line("VERSION:2.0")
	b.line("PRODID:" + prodID)
	b.line("CALSCALE:GREGORIAN")
	b.line("METHOD:PUBLISH")
	if cal.Name != "" {
		b.line("NAME:" + text(cal.Name))
		b.line("X-WR-CALNAME:" + text(cal.Name))
	}
	if cal.Feed {
		b.line("REFRESH-INTERVAL;VALUE=DURATION:" + refresh)
		b.line("X-PUBLISHED-TTL:" + refresh)
	}
	b.zones(cal)
	for _, e := range cal.Events {
		b.event(e)
	}
	b.line("END:VCALENDAR")
	_, err := w.Write(b.Bytes())
	return err
}

type builder struct{ bytes.Buffer }

// line writes one content line, folding it into physical lines of at most
// maxLine octets; a continuation line starts with a space, which counts.
func (b *builder) line(s string) {
	limit := maxLine
	for len(s) > limit {
		cut := limit
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		if cut == 0 { // not UTF-8 after all; text() makes this unreachable
			cut = limit
		}
		b.WriteString(s[:cut])
		b.WriteString("\r\n ")
		s = s[cut:]
		limit = maxLine - 1
	}
	b.WriteString(s)
	b.WriteString("\r\n")
}

func (b *builder) event(e Event) {
	stamp := e.Modified.UTC().Format(stampLayout)
	b.line("BEGIN:VEVENT")
	b.line("UID:" + text(e.UID))
	b.line("DTSTAMP:" + stamp)
	b.line("LAST-MODIFIED:" + stamp)
	b.line("SEQUENCE:" + strconv.Itoa(e.Sequence))
	switch {
	case e.AllDay:
		b.line("DTSTART;VALUE=DATE:" + date(e.StartDate))
		b.line("DTEND;VALUE=DATE:" + date(e.EndDate))
	case e.Zone != nil:
		b.line("DTSTART;TZID=" + e.Zone.String() + ":" + e.Start.In(e.Zone).Format(localLayout))
		b.line("DTEND;TZID=" + e.Zone.String() + ":" + e.End.In(e.Zone).Format(localLayout))
	default:
		b.line("DTSTART:" + e.Start.UTC().Format(stampLayout))
		b.line("DTEND:" + e.End.UTC().Format(stampLayout))
	}
	if e.RRule != "" {
		b.line("RRULE:" + e.RRule)
	}
	b.line("SUMMARY:" + text(e.Summary))
	if e.Description != "" {
		b.line("DESCRIPTION:" + text(e.Description))
	}
	if e.AllDay {
		// A birthday or a holiday should not mark anyone as busy.
		b.line("TRANSP:TRANSPARENT")
	}
	b.line("END:VEVENT")
}

// zones writes a VTIMEZONE for every zone a timed event names, covering
// the year before its earliest event up to zoneYears after cal.Now.
func (b *builder) zones(cal Calendar) {
	from := map[string]time.Time{}
	locs := map[string]*time.Location{}
	// The definitions run zoneYears past now or past the latest event, so a
	// series that starts far ahead still gets its summer and winter rules.
	last := cal.Now
	for _, e := range cal.Events {
		if e.AllDay || e.Zone == nil {
			continue
		}
		name := e.Zone.String()
		start := time.Date(e.Start.In(e.Zone).Year()-1, time.January, 1, 0, 0, 0, 0, e.Zone)
		if f, ok := from[name]; !ok || start.Before(f) {
			from[name] = start
		}
		locs[name] = e.Zone
		if e.Start.After(last) {
			last = e.Start
		}
	}
	until := last.AddDate(zoneYears, 0, 0)
	for _, name := range slices.Sorted(maps.Keys(from)) {
		b.zone(locs[name], from[name], until)
	}
}

// zone writes one VTIMEZONE from the Go tz database: every transition
// between from and until as its own STANDARD or DAYLIGHT block, which
// sidesteps encoding the zone's rules (and their history) as RRULEs.
func (b *builder) zone(loc *time.Location, from, until time.Time) {
	b.line("BEGIN:VTIMEZONE")
	b.line("TZID:" + loc.String())
	n := 0
	for t := from; ; {
		_, end := t.ZoneBounds()
		if end.IsZero() || end.After(until) {
			break
		}
		if !end.After(t) {
			// Past the end of its table the tz database gives a rule that Go
			// applies year by year, reporting the turn of a year as a bound,
			// sometimes at t itself; step over it.
			t = t.Add(time.Minute)
			continue
		}
		beforeName, before := t.Zone()
		name, after := end.Zone()
		if before != after || beforeName != name || t.IsDST() != end.IsDST() {
			kind := "STANDARD"
			if end.IsDST() {
				kind = "DAYLIGHT"
			}
			// DTSTART of an observance is the wall time it begins at, read on
			// the clock of the offset it replaces.
			onset := end.In(time.FixedZone("", before)).Format(localLayout)
			b.observance(kind, onset, before, after, name)
			n++
		}
		t = end
	}
	if n == 0 {
		// A zone without transitions in the window (Europe/Moscow) is a
		// single fixed offset.
		name, offset := from.Zone()
		b.observance("STANDARD", "19700101T000000", offset, offset, name)
	}
	b.line("END:VTIMEZONE")
}

func (b *builder) observance(kind, onset string, from, to int, name string) {
	b.line("BEGIN:" + kind)
	b.line("DTSTART:" + onset)
	b.line("TZOFFSETFROM:" + utcOffset(from))
	b.line("TZOFFSETTO:" + utcOffset(to))
	b.line("TZNAME:" + text(name))
	b.line("END:" + kind)
}

// utcOffset formats seconds east of UTC as ±hhmm, or ±hhmmss for the odd
// historical offset.
func utcOffset(sec int) string {
	sign := '+'
	if sec < 0 {
		sign, sec = '-', -sec
	}
	s := fmt.Sprintf("%c%02d%02d", sign, sec/3600, sec/60%60)
	if sec%60 != 0 {
		s += fmt.Sprintf("%02d", sec%60)
	}
	return s
}

func date(d domain.CivilDate) string {
	return fmt.Sprintf("%04d%02d%02d", d.Year, d.Month, d.Day)
}

// textEscaper escapes a TEXT value (RFC 5545 §3.3.11): backslash,
// semicolon, comma, and newline as \n. A lone CR is dropped. A Replacer
// works in a single pass, so the escapes cannot compound.
var textEscaper = strings.NewReplacer(`\`, `\\`, `;`, `\;`, `,`, `\,`, "\n", `\n`, "\r", "")

func text(s string) string { return textEscaper.Replace(strings.ToValidUTF8(s, "�")) }
