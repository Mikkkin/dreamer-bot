package httpapi

import (
	"bytes"
	"context"
	"crypto/subtle"
	"errors"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/Mikkkin/dreamer-bot/internal/auth"
	"github.com/Mikkkin/dreamer-bot/internal/domain"
	"github.com/Mikkkin/dreamer-bot/internal/ical"
)

// The public addresses of the shared calendar. Calendar apps and Safari
// cannot send initData, so the address itself is the credential: a feed
// token (auth.CalendarSigner) or a signed, expiring moment link. The access
// log records only the route pattern, never the token.
const (
	feedPathPrefix    = "/cal/feed/"
	connectPathPrefix = "/cal/connect/"
	icsSuffix         = ".ics"
	// calNoCache keeps a feed out of every cache: it changes whenever a
	// partner plans something, and it is a secret.
	calNoCache = "no-cache, no-store, max-age=0, must-revalidate"
)

// calNotFound is the one answer to every failure on /cal/: a wrong, revoked
// or malformed token, a bad signature and a moment that is gone all look
// the same, so the responses tell an outsider nothing.
func calNotFound(w http.ResponseWriter) {
	calPlain(w, http.StatusNotFound, "Not found\n")
}

// calMiss answers a request that found nothing. Misses share one bucket:
// guessing addresses quickly gets 429, which says nothing about any token.
func (s *server) calMiss(w http.ResponseWriter) {
	if !s.calLimit.allow(0) {
		calTooMany(w)
		return
	}
	calNotFound(w)
}

func calTooMany(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "10")
	calPlain(w, http.StatusTooManyRequests, "Too many requests\n")
}

func calPlain(w http.ResponseWriter, status int, body string) {
	h := w.Header()
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

// resolveFeed returns the owner of an active feed whose token is token.
// Every active feed is compared, in constant time, so the time taken does
// not depend on which one (if any) matched.
func (s *server) resolveFeed(ctx context.Context, token string) (domain.UserID, bool, error) {
	if !auth.IsFeedToken(token) {
		return 0, false, nil
	}
	feeds, err := s.svc.Feeds.Active(ctx)
	if err != nil {
		return 0, false, err
	}
	var owner domain.UserID
	for _, f := range feeds {
		want := s.calendar.FeedToken(f)
		if subtle.ConstantTimeCompare([]byte(want), []byte(token)) == 1 {
			owner = f.UserID
		}
	}
	// Active already skips people removed from the couple; the HTTP
	// whitelist is checked again because it is what guards every route.
	if owner == 0 || !s.whitelist.Allows(owner) {
		return 0, false, nil
	}
	return owner, true, nil
}

// calendarFeed serves GET /cal/feed/{token}.ics: the whole shared calendar
// for a calendar app's subscription.
func (s *server) calendarFeed(w http.ResponseWriter, r *http.Request) {
	token, ok := strings.CutSuffix(r.PathValue("file"), icsSuffix)
	if !ok {
		s.calMiss(w)
		return
	}
	ctx := r.Context()
	owner, ok, err := s.resolveFeed(ctx, token)
	if err != nil {
		s.calFailed(w, "resolve calendar feed", err)
		return
	}
	if !ok {
		s.calMiss(w)
		return
	}
	if !s.feedLimit.allow(owner) {
		calTooMany(w)
		return
	}
	if err := s.svc.Feeds.Used(ctx, owner); err != nil {
		s.log.Warn("record calendar feed use", slog.Int64("user_id", int64(owner)), slog.Any("error", err))
	}
	moments, err := s.svc.Moments.List(ctx)
	if err != nil {
		s.calFailed(w, "list moments for the feed", err)
		return
	}
	firstName, err := s.firstNames(ctx)
	if err != nil {
		s.calFailed(w, "list users for the feed", err)
		return
	}
	now := s.now()
	cal := ical.Calendar{Name: ical.CalendarName, Feed: true, Now: now}
	for _, m := range moments {
		if m.InFeed(now) {
			cal.Events = append(cal.Events, ical.MomentEvent(m, firstName, now))
		}
	}
	s.writeCalendar(w, cal, "plans.ics")
}

// momentICS serves GET /cal/moment/{id}.ics?exp=&sig=: one moment, for
// «В Календарь» in the Mini App (the link is in the moment's JSON).
func (s *server) momentICS(w http.ResponseWriter, r *http.Request) {
	raw, ok := strings.CutSuffix(r.PathValue("file"), icsSuffix)
	id, okID := parseID(raw)
	q := r.URL.Query()
	if !ok || !okID || !s.calendar.VerifyMoment(domain.MomentID(id), q.Get("exp"), q.Get("sig")) {
		s.calMiss(w)
		return
	}
	ctx := r.Context()
	m, err := s.svc.Moments.Get(ctx, domain.MomentID(id))
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			calNotFound(w)
			return
		}
		s.calFailed(w, "load moment for its .ics", err)
		return
	}
	firstName, err := s.firstNames(ctx)
	if err != nil {
		s.calFailed(w, "list users for a moment .ics", err)
		return
	}
	now := s.now()
	cal := ical.Calendar{Now: now, Events: []ical.Event{ical.MomentEvent(m, firstName, now)}}
	s.writeCalendar(w, cal, "moment-"+strconv.FormatInt(id, 10)+icsSuffix)
}

func (s *server) writeCalendar(w http.ResponseWriter, cal ical.Calendar, filename string) {
	var body bytes.Buffer
	if err := ical.Write(&body, cal); err != nil {
		s.calFailed(w, "write calendar", err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/calendar; charset=utf-8")
	h.Set("Content-Disposition", `inline; filename="`+filename+`"`)
	h.Set("Cache-Control", calNoCache)
	h.Set("Content-Length", strconv.Itoa(body.Len()))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body.Bytes())
}

// firstNames names people by first name only: the calendar leaves the app,
// so no Telegram IDs or usernames go into it.
func (s *server) firstNames(ctx context.Context) (func(domain.UserID) string, error) {
	users, err := s.svc.Users.List(ctx)
	if err != nil {
		return nil, err
	}
	names := make(map[domain.UserID]string, len(users))
	for _, u := range users {
		if name := strings.TrimSpace(u.FirstName); name != "" {
			names[u.ID] = name
		}
	}
	return func(id domain.UserID) string {
		if name, ok := names[id]; ok {
			return name
		}
		return "Кто-то"
	}, nil
}

func (s *server) calFailed(w http.ResponseWriter, what string, err error) {
	s.log.Error(what, slog.Any("error", err))
	calPlain(w, http.StatusInternalServerError, "Internal error\n")
}

// calendarConnect serves GET /cal/connect/{token}: the page the Mini App
// opens in Safari, because Telegram opens only http(s) links and a
// subscription needs a webcal:// one.
func (s *server) calendarConnect(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	owner, ok, err := s.resolveFeed(r.Context(), token)
	if err != nil {
		s.calFailed(w, "resolve calendar feed", err)
		return
	}
	if !ok || !validHost(r.Host) {
		s.calMiss(w)
		return
	}
	if !s.feedLimit.allow(owner) {
		calTooMany(w)
		return
	}
	feed := url.URL{Scheme: "https", Host: r.Host, Path: feedPathPrefix + token + icsSuffix}
	subscribe := feed
	subscribe.Scheme = "webcal"
	var page bytes.Buffer
	err = connectPage.Execute(&page, struct {
		// The webcal link is built from a validated host and token only, so
		// it is marked safe: html/template would otherwise blank out a
		// non-http scheme.
		Subscribe template.URL
		Feed      string
	}{template.URL(subscribe.String()), feed.String()})
	if err != nil {
		s.calFailed(w, "render the calendar connect page", err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", calNoCache)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(page.Bytes())
}

// validHost accepts a DNS name or address with an optional port: the Host
// header goes into the links of the connect page.
func validHost(host string) bool {
	if host == "" || len(host) > 255 {
		return false
	}
	for i := 0; i < len(host); i++ {
		c := host[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '-' || c == ':') {
			return false
		}
	}
	return true
}

var connectPage = template.Must(template.New("connect").Parse(`<!doctype html>
<html lang="ru">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">
<meta name="color-scheme" content="light dark">
<meta name="robots" content="noindex, nofollow">
<title>Наши планы в Календаре Apple</title>
<style>
:root {
  --page: #f2f2f7; --card: #fff; --text: #000; --hint: #6c6c70; --line: rgb(60 60 67 / 0.18);
  --accent: #2481cc; --rose: #ff5e8a; --gold: #ffc83d;
  color-scheme: light;
}
@media (prefers-color-scheme: dark) {
  :root { --page: #0f0f0f; --card: #212121; --text: #fff; --hint: #a0a0a5; --line: rgb(255 255 255 / 0.12); --accent: #2990ff; color-scheme: dark; }
}
* { box-sizing: border-box; }
body {
  margin: 0; min-height: 100vh; padding: max(24px, env(safe-area-inset-top)) 16px max(32px, env(safe-area-inset-bottom));
  background:
    radial-gradient(60% 40% at 0% 0%, color-mix(in srgb, var(--gold) 18%, transparent), transparent 70%),
    radial-gradient(60% 40% at 100% 0%, color-mix(in srgb, var(--accent) 16%, transparent), transparent 70%),
    var(--page);
  color: var(--text); font: 17px/1.45 system-ui, -apple-system, "Segoe UI", Roboto, sans-serif;
  -webkit-text-size-adjust: 100%;
}
main { max-width: 480px; margin: 0 auto; }
.art {
  display: grid; place-items: center; width: 84px; height: 84px; margin: 8px auto 0;
  border-radius: 24px; font-size: 46px; line-height: 1;
  background: radial-gradient(120% 90% at 50% 40%, #ffe3a8, #f2557a);
  box-shadow: 0 14px 30px -16px rgb(214 46 104 / 0.7);
}
h1 { margin: 18px 0 6px; font-size: 26px; line-height: 1.2; letter-spacing: -0.01em; text-align: center; }
.lead { margin: 0 auto; max-width: 360px; color: var(--hint); font-size: 16px; text-align: center; }
.cta {
  display: flex; align-items: center; justify-content: center; gap: 8px; min-height: 52px; margin: 24px 0 0;
  border-radius: 14px; background: linear-gradient(120deg, var(--accent), var(--rose));
  color: #fff; font-weight: 600; text-decoration: none; box-shadow: 0 12px 26px -14px var(--rose);
}
.cta:active { transform: scale(0.98); }
h2 { margin: 28px 16px 8px; color: var(--hint); font-size: 13px; font-weight: 500; letter-spacing: 0.03em; text-transform: uppercase; }
.card { padding: 14px 16px; border-radius: 16px; background: var(--card); }
.url {
  width: 100%; padding: 12px 14px; border: 0; border-radius: 12px; background: var(--card); color: var(--text);
  font: 15px/1.3 ui-monospace, SFMono-Regular, Menlo, monospace;
}
ol { margin: 0; padding: 0 0 0 20px; }
li + li { margin-top: 8px; }
li::marker { color: var(--accent); font-weight: 700; }
b { font-weight: 600; }
.note { margin: 10px 16px 0; color: var(--hint); font-size: 13px; line-height: 1.4; }
</style>
</head>
<body>
<main>
  <div class="art" aria-hidden="true">🗓️</div>
  <h1>Наши планы в Календаре Apple</h1>
  <p class="lead">Подпишитесь один раз — все моменты появятся на iPhone, Mac и Apple Watch и будут обновляться сами.</p>
  <a class="cta" href="{{.Subscribe}}">Подписаться в Календаре</a>

  <h2>Ссылка для подписки</h2>
  <input class="url" type="url" readonly value="{{.Feed}}" aria-label="Ссылка для подписки">
  <p class="note">Ссылка личная: по ней календарь можно только смотреть. Если она попала не туда, создайте новую в приложении — старая сразу перестанет работать.</p>

  <h2>Если кнопка не сработала</h2>
  <div class="card">
    <ol>
      <li>Скопируйте ссылку выше.</li>
      <li>На iPhone: Календарь → <b>Календари</b> → <b>Добавить календарь</b> → <b>Добавить календарь-подписку</b>. В старых iOS: Настройки → Календарь → Учётные записи → Добавить → Другое → <b>Подписной календарь</b>.</li>
      <li>Вставьте ссылку, нажмите <b>Найти</b> и выберите учётную запись <b>iCloud</b> — так календарь появится и на Mac.</li>
      <li>На Mac: Календарь → Файл → <b>Новая подписка на календарь</b> → расположение <b>iCloud</b>.</li>
    </ol>
  </div>
  <p class="note">Календарь обновляется сам, обычно в течение часа. Напоминания о планах присылает бот в Telegram — вам обоим.</p>
</main>
</body>
</html>
`))
