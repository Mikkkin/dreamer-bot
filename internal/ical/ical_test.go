package ical

import (
	"bytes"
	"flag"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Mikkkin/dreamer-bot/internal/domain"
)

// update rewrites the golden files: go test ./internal/ical -update
var update = flag.Bool("update", false, "rewrite testdata/*.ics")

var (
	testNow = time.Date(2026, 10, 14, 12, 0, 0, 0, time.UTC)
	names   = map[domain.UserID]string{111: "Алиса", 222: "Боб"}
)

func firstName(id domain.UserID) string { return names[id] }

func ptr[T any](v T) *T { return &v }

func day(t *testing.T, raw string) domain.CivilDate {
	t.Helper()
	d, err := domain.ParseCivilDate(raw)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func clock(t *testing.T, raw string) *domain.ClockTime {
	t.Helper()
	c, err := domain.ParseClockTime(raw)
	if err != nil {
		t.Fatal(err)
	}
	return &c
}

// longWhy is 300 runes of Cyrillic with every character TEXT escapes.
var longWhy = func() string {
	s := strings.Repeat("Потому что; мы, наконец\\ \nвместе — ", 10)
	return string([]rune(s)[:300])
}()

func moments(t *testing.T) []domain.Moment {
	t.Helper()
	modified := time.Date(2026, 10, 1, 8, 30, 15, 0, time.UTC)
	base := func(id domain.MomentID, title, raw string) domain.Moment {
		return domain.Moment{
			ID: id, Title: title, Date: day(t, raw), TZ: "Europe/Amsterdam", Repeat: domain.RepeatNone,
			AuthorID: 111, Sequence: int(id) - 1, CreatedAt: modified, UpdatedAt: modified,
		}
	}
	allDay := base(1, "Ужин у мамы", "2026-10-20")
	multiDay := base(2, "Отпуск в Португалии", "2026-11-01")
	multiDay.EndDate, multiDay.ForUser = ptr(day(t, "2026-11-07")), ptr(domain.UserID(222))
	timed := base(3, "Кино, «Дюна»", "2026-10-18")
	timed.Time, timed.EndTime = clock(t, "19:30"), clock(t, "22:00")
	anniversary := base(4, "Годовщина", "2019-06-15")
	anniversary.Repeat, anniversary.Why = domain.RepeatYearly, "Первое свидание"
	call := base(5, "Созвон с бабушкой", "2020-03-29")
	call.Repeat, call.Time, call.AuthorID = domain.RepeatYearly, clock(t, "18:00"), 222
	leap := base(6, "День рождения Боба", "2000-02-29")
	leap.Repeat, leap.ForUser = domain.RepeatYearly, ptr(domain.UserID(222))
	long := base(7, "Почему; мы, это\\делаем", "2026-12-31")
	long.Why = longWhy
	return []domain.Moment{allDay, multiDay, timed, anniversary, call, leap, long}
}

func render(t *testing.T, cal Calendar) string {
	t.Helper()
	var b bytes.Buffer
	if err := Write(&b, cal); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func feed(t *testing.T) string {
	t.Helper()
	cal := Calendar{Name: CalendarName, Feed: true, Now: testNow}
	for _, m := range moments(t) {
		cal.Events = append(cal.Events, MomentEvent(m, firstName, testNow))
	}
	return render(t, cal)
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update to create it)", err)
	}
	if got != string(want) {
		t.Errorf("%s differs from the golden file; got\n%s", name, got)
	}
}

func TestFeedGolden(t *testing.T) {
	golden(t, "feed.ics", feed(t))
}

func TestSingleMomentGolden(t *testing.T) {
	m := moments(t)[4] // yearly timed: a VEVENT with its VTIMEZONE
	got := render(t, Calendar{Name: CalendarName, Now: testNow, Events: []Event{MomentEvent(m, firstName, testNow)}})
	if strings.Contains(got, "REFRESH-INTERVAL") || strings.Contains(got, "X-PUBLISHED-TTL") {
		t.Error("a single moment is not a subscription")
	}
	golden(t, "moment.ics", got)
}

func TestFeedProperties(t *testing.T) {
	out := feed(t)
	for _, want := range []string{
		"VERSION:2.0\r\n", "PRODID:-//Mikkkin//dreamer-bot//RU\r\n", "CALSCALE:GREGORIAN\r\n",
		"METHOD:PUBLISH\r\n", "NAME:Наши планы\r\n", "X-WR-CALNAME:Наши планы\r\n",
		"REFRESH-INTERVAL;VALUE=DURATION:PT1H\r\n", "X-PUBLISHED-TTL:PT1H\r\n",
		// all-day, exclusive end, not busy
		"DTSTART;VALUE=DATE:20261020\r\nDTEND;VALUE=DATE:20261021\r\n",
		"DTSTART;VALUE=DATE:20261101\r\nDTEND;VALUE=DATE:20261108\r\n",
		"TRANSP:TRANSPARENT\r\n",
		// one-off timed in UTC: 19:30 CEST
		"DTSTART:20261018T173000Z\r\nDTEND:20261018T200000Z\r\n",
		// yearly timed moved to last year, in wall time of its zone
		"DTSTART;TZID=Europe/Amsterdam:20250329T180000\r\nDTEND;TZID=Europe/Amsterdam:20250329T190000\r\nRRULE:FREQ=YEARLY\r\n",
		"DTSTART;VALUE=DATE:20190615\r\nDTEND;VALUE=DATE:20190616\r\nRRULE:FREQ=YEARLY\r\n",
		"DTSTART;VALUE=DATE:20000229\r\nDTEND;VALUE=DATE:20000301\r\nRRULE:FREQ=YEARLY;BYMONTH=2;BYMONTHDAY=-1\r\n",
		// the VTIMEZONE has both transitions of 2025
		"BEGIN:DAYLIGHT\r\nDTSTART:20250330T020000\r\nTZOFFSETFROM:+0100\r\nTZOFFSETTO:+0200\r\nTZNAME:CEST\r\nEND:DAYLIGHT\r\n",
		"BEGIN:STANDARD\r\nDTSTART:20251026T030000\r\nTZOFFSETFROM:+0200\r\nTZOFFSETTO:+0100\r\nTZNAME:CET\r\nEND:STANDARD\r\n",
		"UID:moment-7@dreamer-bot\r\nDTSTAMP:20261001T083015Z\r\nLAST-MODIFIED:20261001T083015Z\r\nSEQUENCE:6\r\n",
		"SUMMARY:Кино\\, «Дюна»\r\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("feed lacks %q", want)
		}
	}
	for _, banned := range []string{"VALARM", "ATTENDEE", "ORGANIZER", "URL:", "X-WR-TIMEZONE"} {
		if strings.Contains(out, banned) {
			t.Errorf("feed contains %q", banned)
		}
	}
	if n := strings.Count(out, "BEGIN:VTIMEZONE"); n != 1 {
		t.Errorf("%d VTIMEZONEs, want 1", n)
	}
	// The VTIMEZONE spans January 2024 to October 2041: 18 springs forward.
	if n := strings.Count(out, "BEGIN:DAYLIGHT"); n != 18 {
		t.Errorf("%d DAYLIGHT blocks, want 18", n)
	}
	checkLines(t, out)
}

func TestDescription(t *testing.T) {
	ms := moments(t)
	for _, tc := range []struct {
		m    domain.Moment
		want string
	}{
		{ms[0], "Для нас обоих\nАвтор: Алиса"},
		{ms[1], "Для кого: Боб\nАвтор: Алиса"},
		{ms[3], "Первое свидание\n\nДля нас обоих\nАвтор: Алиса"},
		{ms[6], longWhy + "\n\nДля нас обоих\nАвтор: Алиса"},
	} {
		if got := MomentEvent(tc.m, firstName, testNow).Description; got != tc.want {
			t.Errorf("moment %d: description %q, want %q", tc.m.ID, got, tc.want)
		}
	}
}

func TestYearlyTimedKeepsRecentStart(t *testing.T) {
	m := moments(t)[4]
	m.Date = day(t, "2026-05-01") // first year is after now-1: not moved
	e := MomentEvent(m, firstName, testNow)
	if got := e.Start.In(e.Zone).Format(localLayout); got != "20260501T180000" {
		t.Errorf("start %s, want the moment's own date", got)
	}

	leap := moments(t)[4]
	leap.Date = day(t, "2004-02-29") // moved into 2025, a common year
	e = MomentEvent(leap, firstName, testNow)
	if got := e.Start.In(e.Zone).Format(localLayout); got != "20250228T180000" || e.RRule != "FREQ=YEARLY;BYMONTH=2;BYMONTHDAY=-1" {
		t.Errorf("start %s rule %s", got, e.RRule)
	}
}

func TestZoneWithoutTransitions(t *testing.T) {
	m := moments(t)[4]
	m.TZ = "Europe/Moscow"
	out := render(t, Calendar{Now: testNow, Events: []Event{MomentEvent(m, firstName, testNow)}})
	want := "BEGIN:VTIMEZONE\r\nTZID:Europe/Moscow\r\nBEGIN:STANDARD\r\nDTSTART:19700101T000000\r\n" +
		"TZOFFSETFROM:+0300\r\nTZOFFSETTO:+0300\r\nTZNAME:MSK\r\nEND:STANDARD\r\nEND:VTIMEZONE\r\n"
	if !strings.Contains(out, want) {
		t.Errorf("Moscow zone:\n%s", out)
	}
	if strings.Contains(out, "\r\nNAME:") {
		t.Error("a calendar without a name has no NAME")
	}
}

func TestUTCOffset(t *testing.T) {
	for sec, want := range map[int]string{0: "+0000", 3600: "+0100", -18000: "-0500", 19800: "+0530", 1172: "+001932", -3600 - 30: "-010030"} {
		if got := utcOffset(sec); got != want {
			t.Errorf("utcOffset(%d) = %s, want %s", sec, got, want)
		}
	}
}

// TestRoundTrip writes random text, then unfolds and unescapes it the way a
// calendar app does: the original must come back.
func TestRoundTrip(t *testing.T) {
	alphabet := []rune("абвгдеёжзийклмнопрстуфхцчшщъыьэюяАБВ abc XYZ 019;,\\:\"\n\t—«»😀👩‍❤️‍👨日本")
	rnd := rand.New(rand.NewPCG(1, 2))
	for i := range 500 {
		runes := make([]rune, rnd.IntN(400))
		for j := range runes {
			runes[j] = alphabet[rnd.IntN(len(alphabet))]
		}
		s := string(runes)
		out := render(t, Calendar{Name: s, Now: testNow, Events: []Event{{
			UID: "x", Summary: s, Description: s + "!", Modified: testNow, Start: testNow, End: testNow,
		}}})
		checkLines(t, out)
		props := unfold(out)
		for key, want := range map[string]string{"X-WR-CALNAME": s, "SUMMARY": s, "DESCRIPTION": s + "!"} {
			if got := unescape(props[key]); got != want {
				t.Fatalf("case %d: %s round-trips to %q, want %q", i, key, got, want)
			}
		}
	}
}

func TestStripsCarriageReturns(t *testing.T) {
	out := render(t, Calendar{Now: testNow, Events: []Event{{Summary: "a\r\nb\rc", Modified: testNow}}})
	if got := unescape(unfold(out)["SUMMARY"]); got != "a\nbc" {
		t.Errorf("summary %q", got)
	}
}

// checkLines asserts the physical line rules: every line ends with CRLF, no
// bare CR or LF, at most 75 octets, and folding never splits a rune.
func checkLines(t *testing.T, out string) {
	t.Helper()
	if !utf8.ValidString(out) {
		t.Fatal("output is not UTF-8")
	}
	if !strings.HasSuffix(out, "\r\n") {
		t.Fatal("output does not end with CRLF")
	}
	for i, l := range strings.Split(strings.TrimSuffix(out, "\r\n"), "\r\n") {
		switch {
		case strings.ContainsAny(l, "\r\n"):
			t.Fatalf("line %d has a bare CR or LF: %q", i, l)
		case len(l) > maxLine:
			t.Fatalf("line %d is %d octets: %q", i, len(l), l)
		case !utf8.ValidString(l):
			t.Fatalf("line %d splits a rune: %q", i, l)
		}
	}
}

// unfold joins folded lines and maps each property name (parameters
// dropped) to its value; later properties overwrite earlier ones.
func unfold(out string) map[string]string {
	props := map[string]string{}
	for _, l := range strings.Split(strings.ReplaceAll(out, "\r\n ", ""), "\r\n") {
		name, value, ok := strings.Cut(l, ":")
		if !ok {
			continue
		}
		name, _, _ = strings.Cut(name, ";")
		props[name] = value
	}
	return props
}

func unescape(s string) string {
	return strings.NewReplacer(`\\`, `\`, `\;`, `;`, `\,`, `,`, `\n`, "\n", `\N`, "\n").Replace(s)
}

func TestZoneReachesAFarSeries(t *testing.T) {
	m := moments(t)[4] // yearly, timed, Europe/Amsterdam
	m.Date = day(t, "2045-07-01")
	out := render(t, Calendar{Now: testNow, Events: []Event{MomentEvent(m, firstName, testNow)}})
	if !strings.Contains(out, "BEGIN:DAYLIGHT\r\nDTSTART:20450326T020000") || !strings.Contains(out, "BEGIN:STANDARD\r\nDTSTART:20451029T030000") {
		t.Errorf("a series starting in 2045 needs the 2045 rules:\n%s", out)
	}
}
