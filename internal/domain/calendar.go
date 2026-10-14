package domain

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The years a moment may be in: from the birthdays of parents to the far
// future. Anything outside is a typo (a two-digit year, an extra digit),
// and keeping dates in four digits keeps them sortable as text in storage.
const (
	minMomentYear = 1900
	maxMomentYear = 2100
	maxZoneLen    = 64
)

// CivilDate is a day of the calendar as people name it: no time, no zone.
// A moment on «18 октября» stays on the 18th wherever its reader is.
type CivilDate struct {
	Year  int
	Month time.Month
	Day   int
}

// ParseCivilDate reads a strict "YYYY-MM-DD" date between the years 1900 and
// 2100. Validation errors name the field "date".
func ParseCivilDate(raw string) (CivilDate, error) { return parseCivilDate("date", raw) }

func parseCivilDate(field, raw string) (CivilDate, error) {
	if raw == "" {
		return CivilDate{}, invalid(field, "укажите дату")
	}
	if len(raw) != 10 || raw[4] != '-' || raw[7] != '-' || !digits(raw[:4]) || !digits(raw[5:7]) || !digits(raw[8:]) {
		return CivilDate{}, invalid(field, "дата должна быть в формате ГГГГ-ММ-ДД")
	}
	y, _ := strconv.Atoi(raw[:4])
	m, _ := strconv.Atoi(raw[5:7])
	d, _ := strconv.Atoi(raw[8:])
	if y < minMomentYear || y > maxMomentYear {
		return CivilDate{}, invalid(field, "год должен быть от 1900 до 2100")
	}
	if m < 1 || m > 12 || d < 1 || d > daysIn(time.Month(m), y) {
		return CivilDate{}, invalid(field, "такой даты нет в календаре")
	}
	return CivilDate{Year: y, Month: time.Month(m), Day: d}, nil
}

func parseOptionalDate(field string, raw *string) (*CivilDate, error) {
	if raw == nil {
		return nil, nil
	}
	d, err := parseCivilDate(field, *raw)
	if err != nil {
		return nil, err
	}
	return &d, nil
}

// DateOf returns the day t falls on in its own location.
func DateOf(t time.Time) CivilDate {
	y, m, d := t.Date()
	return CivilDate{Year: y, Month: m, Day: d}
}

func (d CivilDate) String() string { return fmt.Sprintf("%04d-%02d-%02d", d.Year, d.Month, d.Day) }

// IsZero reports the zero value, which is not a valid date.
func (d CivilDate) IsZero() bool { return d == CivilDate{} }

// In returns the midnight that starts the day in loc.
func (d CivilDate) In(loc *time.Location) time.Time {
	return time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, loc)
}

// At returns the instant of the wall-clock time c on this day in loc.
func (d CivilDate) At(c ClockTime, loc *time.Location) time.Time {
	return time.Date(d.Year, d.Month, d.Day, c.Hour(), c.Minute(), 0, 0, loc)
}

// AddDays moves the date by n days (negative goes back).
func (d CivilDate) AddDays(n int) CivilDate {
	return DateOf(time.Date(d.Year, d.Month, d.Day+n, 12, 0, 0, 0, time.UTC))
}

// DaysUntil counts the days from d to o (negative when o is earlier). UTC
// days all last 24 hours, so the division is exact.
func (d CivilDate) DaysUntil(o CivilDate) int {
	return int(o.In(time.UTC).Sub(d.In(time.UTC)) / (24 * time.Hour))
}

// Compare returns -1, 0 or +1 as d is before, equal to or after o.
func (d CivilDate) Compare(o CivilDate) int {
	switch {
	case d == o:
		return 0
	case d.Year < o.Year || d.Year == o.Year && (d.Month < o.Month || d.Month == o.Month && d.Day < o.Day):
		return -1
	default:
		return 1
	}
}

// Before reports whether d is earlier than o.
func (d CivilDate) Before(o CivilDate) bool { return d.Compare(o) < 0 }

// Weekday returns the day of the week.
func (d CivilDate) Weekday() time.Weekday { return d.In(time.UTC).Weekday() }

func daysIn(m time.Month, year int) int { return time.Date(year, m+1, 0, 0, 0, 0, 0, time.UTC).Day() }

func isLeap(year int) bool { return daysIn(time.February, year) == 29 }

// ClockTime is a wall-clock time of day, in minutes after midnight.
type ClockTime int

// ParseClockTime reads a strict "HH:MM" from 00:00 to 23:59. Validation
// errors name the field "time".
func ParseClockTime(raw string) (ClockTime, error) { return parseClockTime("time", raw) }

func parseClockTime(field, raw string) (ClockTime, error) {
	if len(raw) != 5 || raw[2] != ':' || !digits(raw[:2]) || !digits(raw[3:]) {
		return 0, invalid(field, "время должно быть в формате ЧЧ:ММ")
	}
	h, _ := strconv.Atoi(raw[:2])
	m, _ := strconv.Atoi(raw[3:])
	if h > 23 || m > 59 {
		return 0, invalid(field, "такого времени нет: от 00:00 до 23:59")
	}
	return ClockTime(h*60 + m), nil
}

func parseOptionalClock(field string, raw *string) (*ClockTime, error) {
	if raw == nil {
		return nil, nil
	}
	c, err := parseClockTime(field, *raw)
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// Hour returns the hour, 0..23.
func (c ClockTime) Hour() int { return int(c) / 60 }

// Minute returns the minute, 0..59.
func (c ClockTime) Minute() int { return int(c) % 60 }

func (c ClockTime) String() string { return fmt.Sprintf("%02d:%02d", c.Hour(), c.Minute()) }

// digits reports a non-empty string of ASCII digits only: strconv.Atoi alone
// would also take a sign.
func digits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s != ""
}

// zones caches loaded time zones: every moment is evaluated in its own zone
// once a minute by the reminders, and loading a zone parses its tzdata.
// Only names that loaded are kept, so the cache is bounded by the tz
// database itself.
var zones sync.Map // string → *time.Location

var errNotIANA = errors.New("domain: not an IANA time zone name")

// LoadZone returns the IANA time zone name. "" and "Local" are refused: the
// first means UTC to the standard library and the second the server's zone,
// and neither is what a person in the calendar meant.
func LoadZone(name string) (*time.Location, error) {
	if loc, ok := zones.Load(name); ok {
		return loc.(*time.Location), nil
	}
	if !zoneName(name) {
		return nil, errNotIANA
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, err
	}
	zones.Store(name, loc)
	return loc, nil
}

func parseZone(raw string) (string, error) {
	if raw == "" {
		return "", invalid("tz", "укажите часовой пояс")
	}
	if _, err := LoadZone(raw); err != nil {
		return "", invalid("tz", "неизвестный часовой пояс")
	}
	return raw, nil
}

// zoneName accepts the spelling of IANA names («Europe/Amsterdam»,
// «America/Argentina/Buenos_Aires», «Etc/GMT+3», «UTC») and nothing that
// could walk the file system. Every segment starts with a capital letter and
// none is empty, so «europe/amsterdam» and «Europe//Amsterdam», which a
// zoneinfo directory would also resolve, never become a stored zone, a
// cached one or a TZID. (A case-insensitive file system could still resolve
// «EUROPE/AMSTERDAM»; the Linux image and the embedded tzdata do not.)
func zoneName(s string) bool {
	if s == "" || len(s) > maxZoneLen || s == "Local" {
		return false
	}
	for _, seg := range strings.Split(s, "/") {
		if seg == "" || seg[0] < 'A' || seg[0] > 'Z' {
			return false
		}
		for i := 1; i < len(seg); i++ {
			c := seg[i]
			if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '+' || c == '-') {
				return false
			}
		}
	}
	return true
}

// CalendarFeed is a person's subscription to the shared calendar (Apple
// Calendar and the like). The secret address is derived from the user and
// the generation, so it is never stored: a new generation is a new address
// and the old one stops working at once.
type CalendarFeed struct {
	UserID     UserID
	Generation int64
	Active     bool
	CreatedAt  time.Time
	LastUsedAt *time.Time
}

// Enable switches the feed on. An active feed keeps its address; a feed
// that was switched off gets a new one, so an address that was given up
// never works again. It reports whether a new address was issued.
func (f *CalendarFeed) Enable(now time.Time) bool {
	if f.Active {
		return false
	}
	f.Reset(now)
	return true
}

// Reset issues a new address and switches the feed on.
func (f *CalendarFeed) Reset(now time.Time) {
	f.Generation++
	f.Active = true
	f.CreatedAt = now.UTC()
	f.LastUsedAt = nil
}
