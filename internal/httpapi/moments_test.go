package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/time/rate"

	"github.com/Mikkkin/dreamer-bot/internal/auth"
	"github.com/Mikkkin/dreamer-bot/internal/domain"
)

type momentResponse struct {
	ID      int64   `json:"id"`
	Title   string  `json:"title"`
	Why     string  `json:"why"`
	Date    string  `json:"date"`
	EndDate *string `json:"end_date"`
	Time    *string `json:"time"`
	EndTime *string `json:"end_time"`
	TZ      string  `json:"tz"`
	Repeat  string  `json:"repeat"`
	Remind  *int    `json:"remind"`
	ForUser *int64  `json:"for_user"`
	WishID  *int64  `json:"wish_id"`
	Author  struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	} `json:"author"`
	ICSURL string `json:"ics_url"`
}

type feedResponse struct {
	Feed *struct {
		FeedPath    string  `json:"feed_path"`
		ConnectPath string  `json:"connect_path"`
		CreatedAt   string  `json:"created_at"`
		LastUsedAt  *string `json:"last_used_at"`
	} `json:"feed"`
}

func (h *harness) createMoment(user domain.UserID, body string) momentResponse {
	h.t.Helper()
	rec := h.call(http.MethodPost, "/api/moments", user, body)
	expectStatus(h.t, rec, http.StatusCreated)
	return decode[momentResponse](h.t, rec)
}

func TestMomentCRUD(t *testing.T) {
	h := newHarness(t)
	dinner := h.createMoment(alice, `{"title":"Ужин у родителей","why":"Юбилей мамы","date":"2026-10-18","time":"19:00","end_time":"22:00","tz":"Europe/Amsterdam","remind":1440}`)
	if dinner.Title != "Ужин у родителей" || dinner.Why != "Юбилей мамы" || dinner.Date != "2026-10-18" || *dinner.Time != "19:00" ||
		*dinner.EndTime != "22:00" || dinner.Repeat != "none" || *dinner.Remind != 1440 || dinner.ForUser != nil ||
		dinner.Author.ID != int64(alice) || dinner.Author.Name != "Алиса" {
		t.Fatalf("created %+v", dinner)
	}
	if !strings.HasPrefix(dinner.ICSURL, "/cal/moment/") || !strings.Contains(dinner.ICSURL, "&sig=") {
		t.Fatalf("ics_url = %q", dinner.ICSURL)
	}
	trip := h.createMoment(bob, `{"title":"Поездка","date":"2026-10-12","end_date":"2026-10-16","tz":"Europe/Amsterdam","repeat":"none","for_user":111}`)

	// Every key is present, nulls included.
	raw := h.call(http.MethodGet, "/api/moments/"+strconv.FormatInt(trip.ID, 10), alice, nil)
	expectStatus(t, raw, http.StatusOK)
	for _, key := range []string{`"time":null`, `"end_time":null`, `"remind":null`, `"wish_id":null`, `"for_user":111`, `"end_date":"2026-10-16"`} {
		if !strings.Contains(raw.Body.String(), key) {
			t.Errorf("moment JSON lacks %s: %s", key, raw.Body.String())
		}
	}

	list := decode[struct {
		Moments []momentResponse `json:"moments"`
	}](t, h.call(http.MethodGet, "/api/moments", bob, nil))
	if len(list.Moments) != 2 || list.Moments[0].ID != trip.ID || list.Moments[1].ID != dinner.ID {
		t.Fatalf("list order = %+v", list.Moments)
	}

	// time: null makes it all-day and drops the end time; remind: null switches the reminder off.
	rec := h.call(http.MethodPatch, "/api/moments/"+strconv.FormatInt(dinner.ID, 10), bob, `{"time":null,"remind":null,"why":""}`)
	expectStatus(t, rec, http.StatusOK)
	got := decode[momentResponse](t, rec)
	if got.Time != nil || got.EndTime != nil || got.Remind != nil || got.Why != "" || got.Title != dinner.Title {
		t.Fatalf("patched %+v", got)
	}

	expectStatus(t, h.call(http.MethodDelete, "/api/moments/"+strconv.FormatInt(dinner.ID, 10), bob, nil), http.StatusNoContent)
	expectError(t, h.call(http.MethodGet, "/api/moments/"+strconv.FormatInt(dinner.ID, 10), alice, nil), http.StatusNotFound, "not_found", "")
	expectError(t, h.call(http.MethodDelete, "/api/moments/"+strconv.FormatInt(dinner.ID, 10), alice, nil), http.StatusNotFound, "not_found", "")
}

func TestMomentValidation(t *testing.T) {
	h := newHarness(t)
	const base = `"title":"Ужин","tz":"Europe/Amsterdam"`
	cases := []struct {
		name, body, field string
	}{
		{"no title", `{"title":"  ","date":"2026-10-18","tz":"UTC"}`, "title"},
		{"bad date", `{` + base + `,"date":"18.10.2026"}`, "date"},
		{"no such day", `{` + base + `,"date":"2026-02-29"}`, "date"},
		{"bad time", `{` + base + `,"date":"2026-10-18","time":"25:00"}`, "time"},
		{"end time alone", `{` + base + `,"date":"2026-10-18","end_time":"20:00"}`, "end_time"},
		{"end before start", `{` + base + `,"date":"2026-10-18","time":"20:00","end_time":"19:00"}`, "end_time"},
		{"end date before", `{` + base + `,"date":"2026-10-18","end_date":"2026-10-10"}`, "end_date"},
		{"hour before all day", `{` + base + `,"date":"2026-10-18","remind":60}`, "remind"},
		{"odd reminder", `{` + base + `,"date":"2026-10-18","remind":5}`, "remind"},
		{"no zone", `{"title":"Ужин","date":"2026-10-18"}`, "tz"},
		{"server zone", `{"title":"Ужин","date":"2026-10-18","tz":"Local"}`, "tz"},
		{"path in zone", `{"title":"Ужин","date":"2026-10-18","tz":"../etc/passwd"}`, "tz"},
		{"bad repeat", `{` + base + `,"date":"2026-10-18","repeat":"weekly"}`, "repeat"},
		{"stranger", `{` + base + `,"date":"2026-10-18","for_user":999}`, "for_user"},
		{"no wish", `{` + base + `,"date":"2026-10-18","wish_id":42}`, "wish_id"},
		{"unknown key", `{` + base + `,"date":"2026-10-18","place":"дома"}`, "place"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := h.call(http.MethodPost, "/api/moments", alice, c.body)
			expectError(t, rec, http.StatusBadRequest, "validation", c.field)
		})
	}

	m := h.createMoment(alice, `{`+base+`,"date":"2026-10-18","time":"19:00","remind":60}`)
	for _, c := range []struct{ body, field string }{
		{`{"title":null}`, "title"},
		{`{"date":null}`, "date"},
		{`{"tz":null}`, "tz"},
		{`{"repeat":null}`, "repeat"},
		{`{"time":null}`, "remind"}, // still reminded an hour before
		{`{"colour":"red"}`, "colour"},
	} {
		rec := h.call(http.MethodPatch, "/api/moments/"+strconv.FormatInt(m.ID, 10), alice, c.body)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("PATCH %s: status %d, body %s", c.body, rec.Code, rec.Body.String())
		}
		if e := decode[errorResponse](t, rec); e.Error.Field == nil || *e.Error.Field != c.field {
			t.Fatalf("PATCH %s: field %v, want %s", c.body, e.Error.Field, c.field)
		}
	}
}

func TestCalendarFeedLifecycle(t *testing.T) {
	h := newHarness(t)
	expectStatus(t, h.call(http.MethodGet, "/api/calendar/feed", alice, nil), http.StatusOK)
	if got := decode[feedResponse](t, h.call(http.MethodGet, "/api/calendar/feed", alice, nil)); got.Feed != nil {
		t.Fatalf("feed before enabling: %+v", got.Feed)
	}

	first := decode[feedResponse](t, h.call(http.MethodPost, "/api/calendar/feed", alice, nil)).Feed
	if first == nil || !strings.HasPrefix(first.FeedPath, "/cal/feed/") || !strings.HasSuffix(first.FeedPath, ".ics") ||
		!strings.HasPrefix(first.ConnectPath, "/cal/connect/") || first.LastUsedAt != nil {
		t.Fatalf("enabled feed = %+v", first)
	}
	if again := decode[feedResponse](t, h.call(http.MethodPost, "/api/calendar/feed", alice, nil)).Feed; again.FeedPath != first.FeedPath {
		t.Fatal("enabling an active feed must keep its address")
	}
	if bobs := decode[feedResponse](t, h.call(http.MethodPost, "/api/calendar/feed", bob, nil)).Feed; bobs.FeedPath == first.FeedPath {
		t.Fatal("each person has their own address")
	}

	reset := decode[feedResponse](t, h.call(http.MethodPost, "/api/calendar/feed/reset", alice, nil)).Feed
	if reset.FeedPath == first.FeedPath {
		t.Fatal("reset must issue a new address")
	}
	expectStatus(t, h.call(http.MethodGet, first.FeedPath, 0, nil), http.StatusNotFound)
	expectStatus(t, h.call(http.MethodGet, reset.FeedPath, 0, nil), http.StatusOK)

	expectStatus(t, h.call(http.MethodDelete, "/api/calendar/feed", alice, nil), http.StatusNoContent)
	expectStatus(t, h.call(http.MethodGet, reset.FeedPath, 0, nil), http.StatusNotFound)
	if got := decode[feedResponse](t, h.call(http.MethodGet, "/api/calendar/feed", alice, nil)); got.Feed != nil {
		t.Fatal("a disabled feed is reported as off")
	}
	again := decode[feedResponse](t, h.call(http.MethodPost, "/api/calendar/feed", alice, nil)).Feed
	if again.FeedPath == first.FeedPath || again.FeedPath == reset.FeedPath {
		t.Fatal("re-enabling must never bring an old address back")
	}
}

func TestCalendarFeedServesTheCalendar(t *testing.T) {
	h := newHarness(t)
	h.createMoment(alice, `{"title":"Ужин; с родителями, дома","why":"Юбилей\nмамы","date":"2026-10-18","time":"19:00","tz":"Europe/Amsterdam","for_user":222}`)
	h.createMoment(bob, `{"title":"Годовщина","date":"2023-10-20","tz":"Europe/Amsterdam","repeat":"yearly"}`)
	h.createMoment(bob, `{"title":"Давно прошло","date":"2024-01-10","tz":"Europe/Amsterdam"}`)
	feed := decode[feedResponse](t, h.call(http.MethodPost, "/api/calendar/feed", alice, nil)).Feed

	rec := h.call(http.MethodGet, feed.FeedPath, 0, nil)
	expectStatus(t, rec, http.StatusOK)
	hdr := rec.Header()
	if ct := hdr.Get("Content-Type"); ct != "text/calendar; charset=utf-8" {
		t.Errorf("Content-Type = %q", ct)
	}
	if cc := hdr.Get("Cache-Control"); cc != calNoCache {
		t.Errorf("Cache-Control = %q", cc)
	}
	if hdr.Get("X-Robots-Tag") == "" || hdr.Get("Referrer-Policy") != "no-referrer" || hdr.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("security headers missing: %v", hdr)
	}
	// Long lines are folded (RFC 5545 §3.1); search the unfolded text.
	body := strings.ReplaceAll(rec.Body.String(), "\r\n ", "")
	for _, want := range []string{"BEGIN:VCALENDAR\r\n", "X-WR-CALNAME:Наши планы", "REFRESH-INTERVAL;VALUE=DURATION:PT1H",
		`SUMMARY:Ужин\; с родителями\, дома`, `Юбилей\nмамы`, "Для кого: Боб", "Автор: Алиса", "RRULE:FREQ=YEARLY", "END:VCALENDAR\r\n"} {
		if !strings.Contains(body, want) {
			t.Errorf("feed lacks %q:\n%s", want, body)
		}
	}
	// A one-off moment that ended over a year ago is dropped from the feed.
	if strings.Contains(body, "Давно прошло") {
		t.Error("the feed keeps one-off moments for a year only")
	}
	// Nothing but first names leaves the app.
	for _, leak := range []string{"ATTENDEE", "ORGANIZER", "VALARM", "u111", "u222", "111", "222"} {
		if strings.Contains(body, leak) {
			t.Errorf("feed contains %q", leak)
		}
	}
	// The access log names the route, never the token.
	token := strings.TrimSuffix(strings.TrimPrefix(feed.FeedPath, "/cal/feed/"), ".ics")
	if strings.Contains(h.logs.String(), token) || !strings.Contains(h.logs.String(), "/cal/feed/{file}") {
		t.Errorf("access log: %s", h.logs.String())
	}
	// The fetch is recorded for "обновлялся N минут назад".
	if got := decode[feedResponse](t, h.call(http.MethodGet, "/api/calendar/feed", alice, nil)).Feed; got.LastUsedAt == nil {
		t.Error("last_used_at not recorded")
	}
}

func TestCalendarPublicFailuresLookTheSame(t *testing.T) {
	h := newHarness(t)
	feed := decode[feedResponse](t, h.call(http.MethodPost, "/api/calendar/feed", alice, nil)).Feed
	token := strings.TrimSuffix(strings.TrimPrefix(feed.FeedPath, "/cal/feed/"), ".ics")
	// Mallory's feed exists in storage but she is not on the whitelist.
	malloryFeed := domain.CalendarFeed{UserID: mallory, Generation: 1, Active: true, CreatedAt: testNow}
	h.db.feeds[mallory] = malloryFeed
	stranger := auth.NewCalendarSigner(testToken, nil).FeedToken(malloryFeed)

	wrong := []byte(token)
	wrong[0] ^= 1
	for _, path := range []string{
		"/cal/feed/" + string(wrong) + ".ics",
		"/cal/feed/" + token,               // no .ics
		"/cal/feed/" + token[:20] + ".ics", // malformed
		"/cal/feed/" + stranger + ".ics",   // not whitelisted
		"/cal/connect/" + string(wrong),
		"/cal/connect/" + stranger,
		"/cal/moment/1.ics", // unsigned
		"/cal/moment/1.ics?exp=1&sig=00",
		"/cal/nothing",
		"/cal/",
	} {
		rec := h.call(http.MethodGet, path, 0, nil)
		if rec.Code != http.StatusNotFound || rec.Header().Get("Cache-Control") != "no-store" || rec.Body.String() != "Not found\n" {
			t.Errorf("GET %s: %d %q %q", path, rec.Code, rec.Header().Get("Cache-Control"), rec.Body.String())
		}
	}
	// Writes are not a thing on /cal/.
	if rec := h.call(http.MethodPost, feed.FeedPath, 0, nil); rec.Code != http.StatusNotFound {
		t.Errorf("POST feed: %d", rec.Code)
	}
}

func TestConnectPage(t *testing.T) {
	h := newHarness(t)
	feed := decode[feedResponse](t, h.call(http.MethodPost, "/api/calendar/feed", alice, nil)).Feed
	token := strings.TrimPrefix(feed.ConnectPath, "/cal/connect/")
	rec := h.do(http.MethodGet, "https://plans.example.com"+feed.ConnectPath, nil, nil)
	expectStatus(t, rec, http.StatusOK)
	body := rec.Body.String()
	if ct := rec.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
		t.Errorf("Content-Type = %q", ct)
	}
	for _, want := range []string{
		`href="webcal://plans.example.com/cal/feed/` + token + `.ics"`,
		`value="https://plans.example.com/cal/feed/` + token + `.ics"`,
		"iCloud",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("connect page lacks %s", want)
		}
	}
	if strings.Contains(strings.ToLower(body), "<script") {
		t.Error("the CSP forbids inline scripts; the page must not have any")
	}
	// A Host header that is not a host name is not echoed into the links.
	req := httptest.NewRequest(http.MethodGet, feed.ConnectPath, nil)
	req.Host = `evil.example"><img src=x>`
	bad := httptest.NewRecorder()
	h.handler.ServeHTTP(bad, req)
	if bad.Code != http.StatusNotFound {
		t.Errorf("bad Host: %d", bad.Code)
	}
}

func TestMomentICS(t *testing.T) {
	h := newHarness(t)
	m := h.createMoment(alice, `{"title":"Годовщина","date":"2024-02-29","tz":"Europe/Amsterdam","repeat":"yearly"}`)

	rec := h.call(http.MethodGet, m.ICSURL, 0, nil)
	expectStatus(t, rec, http.StatusOK)
	body := rec.Body.String()
	for _, want := range []string{"UID:moment-" + strconv.FormatInt(m.ID, 10) + "@dreamer-bot", "DTSTART;VALUE=DATE:20240229", "RRULE:FREQ=YEARLY;BYMONTH=2;BYMONTHDAY=-1"} {
		if !strings.Contains(body, want) {
			t.Errorf(".ics lacks %q:\n%s", want, body)
		}
	}
	if cd := rec.Header().Get("Content-Disposition"); cd != `inline; filename="moment-`+strconv.FormatInt(m.ID, 10)+`.ics"` {
		t.Errorf("Content-Disposition = %q", cd)
	}

	tampered := strings.Replace(m.ICSURL, "/moment/"+strconv.FormatInt(m.ID, 10)+".ics", "/moment/"+strconv.FormatInt(m.ID+1, 10)+".ics", 1)
	expectStatus(t, h.call(http.MethodGet, tampered, 0, nil), http.StatusNotFound)

	h.clock.t = testNow.Add(14 * time.Hour)
	expectStatus(t, h.call(http.MethodGet, m.ICSURL, 0, nil), http.StatusNotFound)

	h.clock.t = testNow
	expectStatus(t, h.call(http.MethodDelete, "/api/moments/"+strconv.FormatInt(m.ID, 10), alice, nil), http.StatusNoContent)
	expectStatus(t, h.call(http.MethodGet, m.ICSURL, 0, nil), http.StatusNotFound)
}

func TestCalendarRateLimits(t *testing.T) {
	h := newHarness(t, func(_ *Options, tu *tuning) {
		tu.calRate = rateLimit{every: rate.Every(time.Hour), burst: 3}
	})
	for range 3 {
		expectStatus(t, h.call(http.MethodGet, "/cal/feed/x.ics", 0, nil), http.StatusNotFound)
	}
	rec := h.call(http.MethodGet, "/cal/feed/x.ics", 0, nil)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("4th request: %d", rec.Code)
	}
	// Guessing exhausts only the misses: the couple's own feed still works.
	feed := decode[feedResponse](t, h.call(http.MethodPost, "/api/calendar/feed", alice, nil)).Feed
	expectStatus(t, h.call(http.MethodGet, feed.FeedPath, 0, nil), http.StatusOK)

	per := newHarness(t, func(_ *Options, tu *tuning) {
		tu.feedRate = rateLimit{every: rate.Every(time.Hour), burst: 2}
	})
	feed = decode[feedResponse](t, per.call(http.MethodPost, "/api/calendar/feed", alice, nil)).Feed
	expectStatus(t, per.call(http.MethodGet, feed.FeedPath, 0, nil), http.StatusOK)
	expectStatus(t, per.call(http.MethodGet, feed.FeedPath, 0, nil), http.StatusOK)
	expectStatus(t, per.call(http.MethodGet, feed.FeedPath, 0, nil), http.StatusTooManyRequests)
}
