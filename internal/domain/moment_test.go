package domain

import (
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"
)

var momentNow = time.Date(2026, 10, 14, 10, 5, 0, 0, time.UTC)

func ptr[T any](v T) *T { return &v }

func mustZone(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := LoadZone(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

// draft is a valid all-day moment the cases below change one field of.
func draft() MomentDraft {
	return MomentDraft{Title: "Ужин у родителей", Date: "2026-10-18", TZ: "Europe/Amsterdam", Repeat: "none"}
}

func mustMoment(t *testing.T, d MomentDraft) Moment {
	t.Helper()
	m, err := NewMoment(d, 111, momentNow)
	if err != nil {
		t.Fatalf("NewMoment(%+v): %v", d, err)
	}
	m.ID = 12
	return m
}

func expectField(t *testing.T, err error, field string) {
	t.Helper()
	v, ok := AsValidation(err)
	if !ok {
		t.Fatalf("want a validation error on %q, got %v", field, err)
	}
	if v.Field != field {
		t.Fatalf("field = %q (%s), want %q", v.Field, v.Message, field)
	}
	if r, _ := utf8.DecodeRuneInString(v.Message); v.Message == "" || unicode.IsUpper(r) {
		t.Fatalf("message must be lower-case Russian: %q", v.Message)
	}
}

func TestParseCivilDate(t *testing.T) {
	good := map[string]CivilDate{
		"2026-10-18": {2026, time.October, 18},
		"2000-01-01": {2000, time.January, 1},
		"1900-01-01": {1900, time.January, 1},
		"2100-12-31": {2100, time.December, 31},
		"2028-02-29": {2028, time.February, 29},
	}
	for in, want := range good {
		got, err := ParseCivilDate(in)
		if err != nil || got != want || got.String() != in {
			t.Errorf("ParseCivilDate(%q) = %v %v, want %v", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "2026-1-18", "18.10.2026", "2026-10-18T00:00", "+026-10-18", "2026-13-01",
		"2026-00-10", "2026-02-29", "2026-04-31", "1899-12-31", "2101-01-01", "２０２６-10-18", " 2026-10-18"} {
		if _, err := ParseCivilDate(bad); err == nil {
			t.Errorf("ParseCivilDate(%q) must fail", bad)
		} else {
			expectField(t, err, "date")
		}
	}
}

func TestCivilDateArithmetic(t *testing.T) {
	d := CivilDate{2026, time.December, 30}
	if got := d.AddDays(3); got != (CivilDate{2027, time.January, 2}) {
		t.Errorf("AddDays = %v", got)
	}
	if got := d.DaysUntil(CivilDate{2027, time.January, 2}); got != 3 {
		t.Errorf("DaysUntil = %d", got)
	}
	if got := (CivilDate{2026, time.March, 28}).DaysUntil(CivilDate{2026, time.March, 30}); got != 2 {
		t.Errorf("DaysUntil across a DST change = %d", got)
	}
	ams := mustZone(t, "Europe/Amsterdam")
	if got := DateOf(time.Date(2026, 10, 17, 23, 30, 0, 0, time.UTC).In(ams)); got != (CivilDate{2026, time.October, 18}) {
		t.Errorf("DateOf in the zone = %v", got)
	}
}

func TestParseClockTime(t *testing.T) {
	for in, want := range map[string]ClockTime{"00:00": 0, "09:05": 545, "19:00": 1140, "23:59": 1439} {
		got, err := ParseClockTime(in)
		if err != nil || got != want || got.String() != in {
			t.Errorf("ParseClockTime(%q) = %v %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "9:00", "24:00", "12:60", "12-00", "12:00:00", "+1:00", " 9:00"} {
		_, err := ParseClockTime(bad)
		if err == nil {
			t.Errorf("ParseClockTime(%q) must fail", bad)
			continue
		}
		expectField(t, err, "time")
	}
}

func TestNewMomentValidation(t *testing.T) {
	cases := []struct {
		name  string
		edit  func(*MomentDraft)
		field string
	}{
		{"no title", func(d *MomentDraft) { d.Title = "  " }, "title"},
		{"long title", func(d *MomentDraft) { d.Title = strings.Repeat("я", 121) }, "title"},
		{"long why", func(d *MomentDraft) { d.Why = strings.Repeat("ы", 501) }, "why"},
		{"no date", func(d *MomentDraft) { d.Date = "" }, "date"},
		{"bad date", func(d *MomentDraft) { d.Date = "2026-02-30" }, "date"},
		{"bad end date", func(d *MomentDraft) { d.EndDate = ptr("20.10.2026") }, "end_date"},
		{"end before start", func(d *MomentDraft) { d.EndDate = ptr("2026-10-17") }, "end_date"},
		{"span over a year", func(d *MomentDraft) { d.EndDate = ptr("2027-10-19") }, "end_date"},
		{"end date of a timed moment", func(d *MomentDraft) { d.Time, d.EndDate = ptr("19:00"), ptr("2026-10-19") }, "end_date"},
		{"bad time", func(d *MomentDraft) { d.Time = ptr("7pm") }, "time"},
		{"end time without time", func(d *MomentDraft) { d.EndTime = ptr("21:00") }, "end_time"},
		{"end time before time", func(d *MomentDraft) { d.Time, d.EndTime = ptr("19:00"), ptr("18:30") }, "end_time"},
		{"end time equal to time", func(d *MomentDraft) { d.Time, d.EndTime = ptr("19:00"), ptr("19:00") }, "end_time"},
		{"no tz", func(d *MomentDraft) { d.TZ = "" }, "tz"},
		{"Local tz", func(d *MomentDraft) { d.TZ = "Local" }, "tz"},
		{"unknown tz", func(d *MomentDraft) { d.TZ = "Mars/Olympus" }, "tz"},
		{"path in tz", func(d *MomentDraft) { d.TZ = "../../etc/passwd" }, "tz"},
		{"lower-case tz", func(d *MomentDraft) { d.TZ = "europe/amsterdam" }, "tz"},
		{"empty tz segment", func(d *MomentDraft) { d.TZ = "Europe//Amsterdam" }, "tz"},
		{"trailing slash in tz", func(d *MomentDraft) { d.TZ = "Europe/Amsterdam/" }, "tz"},
		{"long tz", func(d *MomentDraft) { d.TZ = "Europe/" + strings.Repeat("A", 60) }, "tz"},
		{"no repeat", func(d *MomentDraft) { d.Repeat = "" }, "repeat"},
		{"weekly repeat", func(d *MomentDraft) { d.Repeat = "weekly" }, "repeat"},
		{"odd reminder", func(d *MomentDraft) { d.Remind = ptr(30) }, "remind"},
		{"negative reminder", func(d *MomentDraft) { d.Remind = ptr(-60) }, "remind"},
		{"hour before an all-day moment", func(d *MomentDraft) { d.Remind = ptr(RemindHour) }, "remind"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := draft()
			c.edit(&d)
			_, err := NewMoment(d, 111, momentNow)
			expectField(t, err, c.field)
		})
	}
}

func TestNewMomentNormalizes(t *testing.T) {
	d := draft()
	d.Title = "  Ужин\u200b у родителей "
	d.Why = " Юбилей мамы\r\nпервая строка\n\tвторая "
	d.EndDate = ptr("2026-10-18")
	d.Remind = ptr(RemindDay)
	m := mustMoment(t, d)
	if m.Title != "Ужин у родителей" || m.Why != "Юбилей мамы\nпервая строка\n вторая" {
		t.Errorf("text not cleaned: %q / %q", m.Title, m.Why)
	}
	if m.EndDate != nil {
		t.Error("an end date equal to the date must mean a single day")
	}
	if !m.AllDay() || m.Repeat != RepeatNone || *m.Remind != RemindDay || m.AuthorID != 111 {
		t.Errorf("unexpected moment %+v", m)
	}
	if !m.CreatedAt.Equal(momentNow) || m.Sequence != 0 || m.RemindedFor != nil {
		t.Errorf("bookkeeping %+v", m)
	}
	*d.Remind = 0
	if *m.Remind != RemindDay {
		t.Error("the moment must not alias the draft")
	}

	full := mustMoment(t, MomentDraft{Title: "Кино", Date: "2026-10-18", Time: ptr("19:00"), EndTime: ptr("21:30"),
		TZ: "Europe/Amsterdam", Repeat: "yearly", Remind: ptr(RemindHour)})
	if full.AllDay() || *full.Time != 1140 || *full.EndTime != 1290 || full.Repeat != RepeatYearly {
		t.Errorf("timed moment %+v", full)
	}
	multi := mustMoment(t, MomentDraft{Title: "Отпуск", Date: "2026-12-30", EndDate: ptr("2027-01-03"), TZ: "UTC", Repeat: "none"})
	if multi.EndDate == nil || *multi.EndDate != (CivilDate{2027, time.January, 3}) {
		t.Errorf("multi-day moment %+v", multi)
	}
	if _, err := NewMoment(MomentDraft{Title: "Год", Date: "2027-01-01", EndDate: ptr("2027-12-31"), TZ: "UTC", Repeat: "none"}, 1, momentNow); err != nil {
		t.Errorf("a moment a year long is fine: %v", err)
	}
	// 366 days would make next year's occurrence of a yearly moment start
	// on its last day.
	_, err := NewMoment(MomentDraft{Title: "Год", Date: "2028-01-01", EndDate: ptr("2028-12-31"), TZ: "UTC", Repeat: "yearly"}, 1, momentNow)
	expectField(t, err, "end_date")
}

func TestMomentApplyValidatesTheCombinedState(t *testing.T) {
	timed := mustMoment(t, MomentDraft{Title: "Кино", Date: "2026-10-18", Time: ptr("19:00"), EndTime: ptr("21:00"),
		TZ: "Europe/Amsterdam", Repeat: "none", Remind: ptr(RemindHour)})
	later := momentNow.Add(time.Hour)

	cases := []struct {
		name  string
		patch MomentPatch
		field string
	}{
		{"all day with an hour reminder", MomentPatch{Time: Some[*string](nil)}, "remind"},
		{"end time before the new time", MomentPatch{Time: Some(ptr("21:30"))}, "end_time"},
		{"end date while timed", MomentPatch{EndDate: Some(ptr("2026-10-20"))}, "end_date"},
		{"null title", MomentPatch{Title: Some("")}, "title"},
		{"null date", MomentPatch{Date: Some("")}, "date"},
		{"null tz", MomentPatch{TZ: Some("")}, "tz"},
		{"null repeat", MomentPatch{Repeat: Some("")}, "repeat"},
		{"end time while clearing time", MomentPatch{Time: Some[*string](nil), EndTime: Some(ptr("20:00")), Remind: Some[*int](nil)}, "end_time"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := timed
			err := m.Apply(c.patch, later)
			expectField(t, err, c.field)
			if m.Title != timed.Title || *m.Time != *timed.Time || *m.EndTime != *timed.EndTime || !m.UpdatedAt.Equal(timed.UpdatedAt) {
				t.Fatalf("a failed patch changed the moment: %+v", m)
			}
		})
	}

	m := timed
	if err := m.Apply(MomentPatch{Time: Some[*string](nil), Remind: Some(ptr(RemindDay))}, later); err != nil {
		t.Fatal(err)
	}
	if !m.AllDay() || m.EndTime != nil || *m.Remind != RemindDay {
		t.Errorf("clearing the time must make the moment all-day and drop the end time: %+v", m)
	}
	if err := m.Apply(MomentPatch{EndDate: Some(ptr("2026-10-20")), ForUser: Some(ptr(UserID(222))), Why: Some("")}, later); err != nil {
		t.Fatal(err)
	}
	if m.EndDate == nil || *m.ForUser != 222 || m.Why != "" {
		t.Errorf("patch %+v", m)
	}
}

func TestMomentSequenceAndReminderBookkeeping(t *testing.T) {
	base := mustMoment(t, MomentDraft{Title: "Кино", Date: "2026-10-18", Time: ptr("19:00"), TZ: "Europe/Amsterdam",
		Repeat: "none", Remind: ptr(RemindHour)})
	sent := time.Date(2026, 10, 18, 17, 0, 0, 0, time.UTC)
	base.RemindedFor = &sent
	base.Sequence = 3

	// Every schedule change bumps the sequence. Only a new advance re-arms
	// the reminder: a moved start is a new occurrence anyway, and a new end
	// time or repeat rule must not send the same reminder twice.
	schedule := map[string]struct {
		p     MomentPatch
		rearm bool
	}{
		"date":     {MomentPatch{Date: Some("2026-10-19")}, false},
		"end date": {MomentPatch{Time: Some[*string](nil), Remind: Some[*int](nil), EndDate: Some(ptr("2026-10-19"))}, true},
		"time":     {MomentPatch{Time: Some(ptr("20:00"))}, false},
		"end time": {MomentPatch{EndTime: Some(ptr("21:00"))}, false},
		"tz":       {MomentPatch{TZ: Some("Europe/Moscow")}, false},
		"repeat":   {MomentPatch{Repeat: Some("yearly")}, false},
		"remind":   {MomentPatch{Remind: Some(ptr(RemindDay))}, true},
	}
	for name, c := range schedule {
		m := base
		if err := m.Apply(c.p, momentNow); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if m.Sequence != 4 || (m.RemindedFor == nil) != c.rearm {
			t.Errorf("%s: sequence %d, reminded %v; want a bump, re-armed %v", name, m.Sequence, m.RemindedFor, c.rearm)
		}
	}
	other := map[string]MomentPatch{
		"title":     {Title: Some("Театр")},
		"why":       {Why: Some("потому что")},
		"for user":  {ForUser: Some(ptr(UserID(111)))},
		"wish":      {WishID: Some(ptr(WishID(5)))},
		"same date": {Date: Some("2026-10-18"), Time: Some(ptr("19:00"))},
	}
	for name, p := range other {
		m := base
		if err := m.Apply(p, momentNow); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if m.Sequence != 3 || m.RemindedFor == nil {
			t.Errorf("%s: sequence %d, reminded %v; want them kept", name, m.Sequence, m.RemindedFor)
		}
	}
	m := base
	_ = m.Apply(MomentPatch{Date: Some("2026-10-20")}, momentNow)
	if base.SameWhen(m) || !base.SameWhen(base) {
		t.Error("SameWhen must notice a new date")
	}
	m = base
	_ = m.Apply(MomentPatch{Remind: Some(ptr(RemindDay)), Repeat: Some("yearly")}, momentNow)
	if !base.SameWhen(m) {
		t.Error("repeat and reminder changes are not a new date")
	}
}

func TestNextOccurrence(t *testing.T) {
	ams := mustZone(t, "Europe/Amsterdam")
	at := func(y int, mo time.Month, d, h, mi int) time.Time { return time.Date(y, mo, d, h, mi, 0, 0, ams) }
	date := func(y int, mo time.Month, d int) CivilDate { return CivilDate{y, mo, d} }

	cases := []struct {
		name      string
		d         MomentDraft
		after     time.Time
		ok        bool
		day, last CivilDate
		start     time.Time
		end       time.Time
	}{
		{"one-off ahead", MomentDraft{Date: "2026-10-18", Time: ptr("19:00")},
			at(2026, 10, 14, 12, 0), true, date(2026, 10, 18), date(2026, 10, 18), at(2026, 10, 18, 19, 0), at(2026, 10, 18, 20, 0)},
		{"one-off in progress", MomentDraft{Date: "2026-10-18", Time: ptr("19:00"), EndTime: ptr("22:00")},
			at(2026, 10, 18, 21, 0), true, date(2026, 10, 18), date(2026, 10, 18), at(2026, 10, 18, 19, 0), at(2026, 10, 18, 22, 0)},
		{"one-off over", MomentDraft{Date: "2026-10-18", Time: ptr("19:00")},
			at(2026, 10, 18, 20, 0), false, CivilDate{}, CivilDate{}, time.Time{}, time.Time{}},
		{"all-day lasts until midnight", MomentDraft{Date: "2026-10-18"},
			at(2026, 10, 18, 23, 59), true, date(2026, 10, 18), date(2026, 10, 18), at(2026, 10, 18, 0, 0), at(2026, 10, 19, 0, 0)},
		{"yearly next year", MomentDraft{Date: "2019-06-01", Repeat: "yearly"},
			at(2026, 10, 14, 12, 0), true, date(2027, 6, 1), date(2027, 6, 1), at(2027, 6, 1, 0, 0), at(2027, 6, 2, 0, 0)},
		{"yearly this year", MomentDraft{Date: "2019-12-31", Time: ptr("23:00"), Repeat: "yearly"},
			at(2026, 10, 14, 12, 0), true, date(2026, 12, 31), date(2026, 12, 31), at(2026, 12, 31, 23, 0), at(2027, 1, 1, 0, 0)},
		{"yearly not before its first year", MomentDraft{Date: "2028-03-01", Repeat: "yearly"},
			at(2026, 10, 14, 12, 0), true, date(2028, 3, 1), date(2028, 3, 1), at(2028, 3, 1, 0, 0), at(2028, 3, 2, 0, 0)},
		{"yearly across the new year in progress", MomentDraft{Date: "2020-12-30", EndDate: ptr("2021-01-02"), Repeat: "yearly"},
			at(2027, 1, 1, 12, 0), true, date(2026, 12, 30), date(2027, 1, 2), at(2026, 12, 30, 0, 0), at(2027, 1, 3, 0, 0)},
		{"feb 29 in a common year", MomentDraft{Date: "2024-02-29", Repeat: "yearly"},
			at(2026, 10, 14, 12, 0), true, date(2027, 2, 28), date(2027, 2, 28), at(2027, 2, 28, 0, 0), at(2027, 3, 1, 0, 0)},
		{"feb 29 in a leap year", MomentDraft{Date: "2024-02-29", Repeat: "yearly"},
			at(2027, 10, 14, 12, 0), true, date(2028, 2, 29), date(2028, 2, 29), at(2028, 2, 29, 0, 0), at(2028, 3, 1, 0, 0)},
		{"spring forward day", MomentDraft{Date: "2026-03-29", Time: ptr("10:00")},
			at(2026, 3, 1, 0, 0), true, date(2026, 3, 29), date(2026, 3, 29), time.Date(2026, 3, 29, 8, 0, 0, 0, time.UTC), time.Date(2026, 3, 29, 9, 0, 0, 0, time.UTC)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := c.d
			d.Title, d.TZ = "Момент", "Europe/Amsterdam"
			if d.Repeat == "" {
				d.Repeat = "none"
			}
			m := mustMoment(t, d)
			o, ok := m.NextOccurrence(c.after)
			if ok != c.ok {
				t.Fatalf("ok = %v, want %v (%+v)", ok, c.ok, o)
			}
			if !ok {
				return
			}
			if o.Date != c.day || o.LastDate != c.last || !o.Start.Equal(c.start) || !o.End.Equal(c.end) {
				t.Errorf("occurrence %v..%v %v..%v, want %v..%v %v..%v", o.Date, o.LastDate, o.Start, o.End, c.day, c.last, c.start, c.end)
			}
		})
	}

	// The same wall-clock time is a different instant on both sides of a
	// DST change: the zone decides, not a fixed offset.
	m := mustMoment(t, MomentDraft{Title: "Бег", Date: "2026-03-28", Time: ptr("10:00"), TZ: "Europe/Amsterdam", Repeat: "none"})
	o, _ := m.NextOccurrence(momentNow.AddDate(-1, 0, 0))
	if !o.Start.Equal(time.Date(2026, 3, 28, 9, 0, 0, 0, time.UTC)) {
		t.Errorf("winter time start %v", o.Start)
	}
}

func TestReminderDueRule(t *testing.T) {
	ams := mustZone(t, "Europe/Amsterdam")
	at := func(y int, mo time.Month, d, h, mi int) time.Time { return time.Date(y, mo, d, h, mi, 0, 0, ams) }
	timed := func(remind int) MomentDraft {
		return MomentDraft{Date: "2026-10-18", Time: ptr("19:00"), Remind: ptr(remind)}
	}
	allDay := func(remind int) MomentDraft { return MomentDraft{Date: "2026-10-18", Remind: ptr(remind)} }

	cases := []struct {
		name string
		d    MomentDraft
		now  time.Time
		due  bool
	}{
		{"hour before: too early", timed(RemindHour), at(2026, 10, 18, 17, 59), false},
		{"hour before: fires", timed(RemindHour), at(2026, 10, 18, 18, 0), true},
		{"hour before: still due", timed(RemindHour), at(2026, 10, 18, 18, 59), true},
		{"hour before: started", timed(RemindHour), at(2026, 10, 18, 19, 0), false},
		{"at start: fires", timed(RemindAtStart), at(2026, 10, 18, 19, 0), true},
		{"at start: within 15 min", timed(RemindAtStart), at(2026, 10, 18, 19, 14), true},
		{"at start: late", timed(RemindAtStart), at(2026, 10, 18, 19, 15), false},
		{"day before timed: fires", timed(RemindDay), at(2026, 10, 17, 19, 0), true},
		{"day before timed: 6h window", timed(RemindDay), at(2026, 10, 18, 0, 59), true},
		{"day before timed: window over", timed(RemindDay), at(2026, 10, 18, 1, 0), false},
		{"all-day day of: 09:00 local", allDay(RemindAtStart), at(2026, 10, 18, 9, 0), true},
		{"all-day day of: before 09:00", allDay(RemindAtStart), at(2026, 10, 18, 8, 59), false},
		{"all-day day of: 15 min", allDay(RemindAtStart), at(2026, 10, 18, 9, 15), false},
		{"all-day day before", allDay(RemindDay), at(2026, 10, 17, 9, 0), true},
		{"all-day day before: utc clock", allDay(RemindDay), time.Date(2026, 10, 17, 7, 0, 0, 0, time.UTC), true},
		{"all-day day before: late", allDay(RemindDay), at(2026, 10, 17, 15, 0), false},
		{"all-day week before", allDay(RemindWeek), at(2026, 10, 11, 9, 30), true},
		{"all-day week before: a day later", allDay(RemindWeek), at(2026, 10, 12, 9, 30), false},
		{"no reminder", MomentDraft{Date: "2026-10-18"}, at(2026, 10, 18, 9, 0), false},
		{"yearly next year", MomentDraft{Date: "2020-01-02", Repeat: "yearly", Remind: ptr(RemindWeek)}, at(2026, 12, 26, 9, 0), true},
		{"yearly feb 29 in a common year", MomentDraft{Date: "2024-02-29", Repeat: "yearly", Remind: ptr(RemindAtStart)}, at(2027, 2, 28, 9, 5), true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := c.d
			d.Title, d.TZ = "Момент", "Europe/Amsterdam"
			if d.Repeat == "" {
				d.Repeat = "none"
			}
			m := mustMoment(t, d)
			o, due := m.DueReminder(c.now)
			if due != c.due {
				t.Fatalf("due = %v, want %v (occurrence %v)", due, c.due, o.Date)
			}
			if due && o.End.Before(c.now) {
				t.Fatalf("due for an occurrence that is over: %+v", o)
			}
		})
	}
}

func TestInFeedAndUpcoming(t *testing.T) {
	old := mustMoment(t, MomentDraft{Title: "Давно", Date: "2025-10-01", TZ: "UTC", Repeat: "none"})
	recent := mustMoment(t, MomentDraft{Title: "Недавно", Date: "2025-10-20", TZ: "UTC", Repeat: "none"})
	yearly := mustMoment(t, MomentDraft{Title: "Годовщина", Date: "2010-06-01", TZ: "UTC", Repeat: "yearly"})
	if old.InFeed(momentNow) || !recent.InFeed(momentNow) || !yearly.InFeed(momentNow) {
		t.Error("the feed keeps a year of history and every yearly moment")
	}

	a := mustMoment(t, MomentDraft{Title: "Кино", Date: "2026-10-14", Time: ptr("19:00"), TZ: "Europe/Amsterdam", Repeat: "none"})
	a.ID = 1
	b := mustMoment(t, MomentDraft{Title: "Выходной", Date: "2026-10-14", TZ: "Europe/Amsterdam", Repeat: "none"})
	b.ID = 2
	c := mustMoment(t, MomentDraft{Title: "Отпуск", Date: "2026-10-10", EndDate: ptr("2026-10-16"), TZ: "Europe/Amsterdam", Repeat: "none"})
	c.ID = 3
	far := mustMoment(t, MomentDraft{Title: "Далеко", Date: "2027-03-01", TZ: "Europe/Amsterdam", Repeat: "none"})
	far.ID = 4
	got := Upcoming([]Moment{far, a, old, b, c}, momentNow, momentNow.AddDate(0, 0, 90))
	var titles []string
	for _, h := range got {
		titles = append(titles, h.Moment.Title)
	}
	if strings.Join(titles, ",") != "Отпуск,Выходной,Кино" {
		t.Errorf("upcoming = %v", titles)
	}
}

func TestCalendarFeedLifecycle(t *testing.T) {
	var f CalendarFeed
	if !f.Enable(momentNow) || f.Generation != 1 || !f.Active {
		t.Fatalf("first enable %+v", f)
	}
	used := momentNow
	f.LastUsedAt = &used
	if f.Enable(momentNow.Add(time.Hour)) || f.Generation != 1 || f.LastUsedAt == nil {
		t.Fatalf("enabling an active feed must keep its address %+v", f)
	}
	f.Reset(momentNow.Add(2 * time.Hour))
	if f.Generation != 2 || !f.Active || f.LastUsedAt != nil || !f.CreatedAt.Equal(momentNow.Add(2*time.Hour)) {
		t.Fatalf("reset %+v", f)
	}
	f.Active = false
	if !f.Enable(momentNow) || f.Generation != 3 {
		t.Fatalf("re-enabling must never bring an old address back %+v", f)
	}
}

func TestCanonicalZonesLoad(t *testing.T) {
	for _, name := range []string{"UTC", "Europe/Amsterdam", "America/Argentina/Buenos_Aires", "Etc/GMT+3", "America/Port-au-Prince"} {
		if _, err := LoadZone(name); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}
