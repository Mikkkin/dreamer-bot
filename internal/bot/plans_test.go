package bot

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Mikkkin/dreamer-bot/internal/domain"
)

const amsterdam = "Europe/Amsterdam"

// testNow is the fake clock's start: Sunday 27 September 2026, 14:00 in
// Amsterdam.
var testNow = time.Date(2026, 9, 27, 12, 0, 0, 0, time.UTC)

func civil(t *testing.T, raw string) domain.CivilDate {
	t.Helper()
	d, err := domain.ParseCivilDate(raw)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func clockAt(t *testing.T, raw string) *domain.ClockTime {
	t.Helper()
	c, err := domain.ParseClockTime(raw)
	if err != nil {
		t.Fatal(err)
	}
	return &c
}

// plan is a one-off moment in Amsterdam; times are "" for an all-day one.
func plan(t *testing.T, id domain.MomentID, title, date, from, to string) domain.Moment {
	t.Helper()
	m := domain.Moment{ID: id, Title: title, Date: civil(t, date), TZ: amsterdam, Repeat: domain.RepeatNone, AuthorID: alice}
	if from != "" {
		m.Time = clockAt(t, from)
	}
	if to != "" {
		m.EndTime = clockAt(t, to)
	}
	return m
}

func lasting(t *testing.T, m domain.Moment, last string) domain.Moment {
	t.Helper()
	end := civil(t, last)
	m.EndDate = &end
	return m
}

func reminded(m domain.Moment, minutes int) domain.Moment {
	m.Remind = &minutes
	return m
}

func TestWhenText(t *testing.T) {
	birthday := plan(t, 1, "ДР", "1990-05-03", "", "")
	birthday.Repeat = domain.RepeatYearly
	cases := []struct {
		name string
		m    domain.Moment
		want string
	}{
		{"timed", plan(t, 1, "x", "2026-10-18", "19:00", ""), "вс, 18 октября · 19:00"},
		{"time range", plan(t, 1, "x", "2026-10-18", "19:00", "21:00"), "вс, 18 октября · 19:00–21:00"},
		{"all day", plan(t, 1, "x", "2026-10-18", "", ""), "вс, 18 октября · весь день"},
		{"several days", lasting(t, plan(t, 1, "x", "2026-10-18", "", ""), "2026-10-25"), "18–25 октября"},
		{"across months", lasting(t, plan(t, 1, "x", "2026-10-30", "", ""), "2026-11-02"), "30 октября – 2 ноября"},
		{"across years", lasting(t, plan(t, 1, "x", "2026-12-30", "", ""), "2027-01-02"), "30 декабря 2026 – 2 января 2027"},
		{"next year", plan(t, 1, "x", "2027-01-10", "09:30", ""), "вс, 10 января 2027 · 09:30"},
		{"next year range", lasting(t, plan(t, 1, "x", "2027-02-01", "", ""), "2027-02-03"), "1–3 февраля 2027"},
		{"yearly shows the next time", birthday, "пн, 3 мая 2027 · весь день"},
		{"over shows its date", plan(t, 1, "x", "2026-09-01", "10:00", ""), "вт, 1 сентября · 10:00"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := whenText(c.m, shownOccurrence(c.m, testNow), testNow); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestRelativeDay(t *testing.T) {
	cases := []struct {
		date string
		now  time.Time
		want string
	}{
		{"2026-09-27", testNow, "Сегодня"},
		{"2026-09-28", testNow, "Завтра"},
		{"2026-09-29", testNow, "Послезавтра"},
		{"2026-09-30", testNow, "Через 3 дня"},
		{"2026-10-02", testNow, "Через 5 дней"},
		{"2026-10-04", testNow, "Через неделю"},
		{"2026-10-18", testNow, "Через 21 день"},
		// 23:30 UTC is already the 28th in Amsterdam, where the plan is.
		{"2026-09-28", time.Date(2026, 9, 27, 23, 30, 0, 0, time.UTC), "Сегодня"},
	}
	for _, c := range cases {
		m := plan(t, 1, "x", c.date, "", "")
		if got := relativeDay(m, m.FirstOccurrence(), c.now); got != c.want {
			t.Errorf("%s at %v: got %q, want %q", c.date, c.now, got, c.want)
		}
	}
	atStart := reminded(plan(t, 1, "x", "2026-09-27", "19:00", ""), domain.RemindAtStart)
	if got := reminderWord(atStart, atStart.FirstOccurrence(), testNow); got != "Сейчас" {
		t.Errorf("reminder at the start: %q", got)
	}
	allDay := reminded(plan(t, 1, "x", "2026-09-28", "", ""), domain.RemindAtStart)
	if got := reminderWord(allDay, allDay.FirstOccurrence(), testNow); got != "Завтра" {
		t.Errorf("all-day reminder on the day before: %q", got)
	}
}

func TestMomentNoticeTexts(t *testing.T) {
	m := plan(t, 1, "Ужин", "2026-10-18", "19:00", "")
	m.Why = "Годовщина <3"
	if got, want := renderMomentCreated("Дима", m, testNow, maxMessageLen),
		"🗓 <b>Дима</b> · новый план\n«Ужин»\nВс, 18 октября · 19:00\nПочему: Годовщина &lt;3"; got != want {
		t.Errorf("created %q, want %q", got, want)
	}
	m.Why = ""
	if got, want := renderMomentCreated("Дима", m, testNow, maxMessageLen),
		"🗓 <b>Дима</b> · новый план\n«Ужин»\nВс, 18 октября · 19:00"; got != want {
		t.Errorf("created without why %q, want %q", got, want)
	}
	m.Why = strings.Repeat("я", 300)
	if got := renderMomentCreated("Дима", m, testNow, maxMessageLen); !strings.HasSuffix(got, "Почему: "+strings.Repeat("я", momentWhyExcerpt-1)+"…") {
		t.Errorf("long why is not cut: %q", got)
	}

	moved := plan(t, 1, "Ужин", "2026-10-19", "20:00", "")
	if got, want := renderMomentRescheduled("Аня", moved, testNow, maxMessageLen),
		"🔁 <b>Аня</b> · перенесено\n«Ужин» → пн, 19 октября · 20:00"; got != want {
		t.Errorf("rescheduled %q, want %q", got, want)
	}
	if got, want := renderMomentDeleted("Аня", moved, maxMessageLen), "🗑 <b>Аня</b> · отменено «Ужин»"; got != want {
		t.Errorf("deleted %q, want %q", got, want)
	}

	r := reminded(plan(t, 1, "Ужин", "2026-10-18", "19:00", ""), domain.RemindDay)
	r.Why = "Годовщина"
	at := time.Date(2026, 10, 17, 17, 0, 0, 0, time.UTC)
	if got, want := renderReminder(domain.Happening{Moment: r, Occurrence: r.FirstOccurrence()}, at, maxMessageLen),
		"⏰ <b>Завтра</b> · «Ужин»\nВс, 18 октября · 19:00\nПочему: Годовщина"; got != want {
		t.Errorf("reminder %q, want %q", got, want)
	}
	week := reminded(lasting(t, plan(t, 2, "Отпуск", "2026-10-18", "", ""), "2026-10-25"), domain.RemindWeek)
	at = time.Date(2026, 10, 11, 7, 0, 0, 0, time.UTC)
	if got, want := renderReminder(domain.Happening{Moment: week, Occurrence: week.FirstOccurrence()}, at, maxMessageLen),
		"⏰ <b>Через неделю</b> · «Отпуск»\n18–25 октября"; got != want {
		t.Errorf("week reminder %q, want %q", got, want)
	}
}

func TestMomentNoticesUseNoGenderedVerbs(t *testing.T) {
	m := plan(t, 1, "Ужин", "2026-10-18", "19:00", "")
	texts := []string{
		renderMomentCreated("Дима", m, testNow, maxMessageLen),
		renderMomentRescheduled("Дима", m, testNow, maxMessageLen),
		renderMomentDeleted("Дима", m, maxMessageLen),
		renderReminder(domain.Happening{Moment: m, Occurrence: m.FirstOccurrence()}, testNow, maxMessageLen),
	}
	for _, s := range texts {
		if strings.Contains(s, "(а)") || strings.Contains(s, "ил ") || strings.Contains(s, "ила ") {
			t.Errorf("gendered wording in %q", s)
		}
	}
}

func TestPlansCommand(t *testing.T) {
	e := newTestEnv(t)
	for _, m := range []domain.Moment{
		plan(t, 1, "Ужин", "2026-09-27", "19:00", ""),
		plan(t, 2, "Концерт", "2026-10-18", "", ""),
		lasting(t, plan(t, 3, "Отпуск", "2026-10-18", "", ""), "2026-10-25"),
		plan(t, 4, "Кино", "2026-09-28", "20:00", "22:00"),
		plan(t, 5, "Было", "2026-09-01", "", ""),
		plan(t, 6, "Нескоро", "2027-03-01", "", ""),
	} {
		e.svc.moments.put(m)
	}
	e.handle(commandUpdate(alice, "plans"))
	sent := e.api.lastSent(t)
	want := "🗓 <b>Ближайшие планы</b>\n" +
		"• Сегодня · 19:00 — Ужин\n" +
		"• Завтра · 20:00–22:00 — Кино\n" +
		"• Вс, 18 октября — Концерт\n" +
		"• 18–25 октября — Отпуск"
	if sent.Text != want {
		t.Errorf("/plans %q, want %q", sent.Text, want)
	}
	if got := buttonTexts(sent.ReplyMarkup); !slices.Equal(got, []string{"Открыть планы"}) {
		t.Errorf("buttons %v", got)
	}
	if got := webAppURLs(sent.ReplyMarkup); !slices.Equal(got, []string{testWebApp + "?plans=1"}) {
		t.Errorf("open button %v", got)
	}
}

func TestPlansCommandShowsTheFirstEight(t *testing.T) {
	e := newTestEnv(t)
	for i := range 10 {
		e.svc.moments.put(plan(t, domain.MomentID(i+1), fmt.Sprintf("План %d", i+1), fmt.Sprintf("2026-10-%02d", i+1), "", ""))
	}
	e.handle(commandUpdate(alice, "plans"))
	text := e.api.lastSent(t).Text
	if n := strings.Count(text, "• "); n != plansShown {
		t.Errorf("%d lines, want %d: %q", n, plansShown, text)
	}
	if !strings.HasSuffix(text, "• Чт, 8 октября — План 8\n…и ещё 2 плана") {
		t.Errorf("/plans tail %q", text)
	}
}

func TestPlansCommandEmptyAndFailing(t *testing.T) {
	e := newTestEnv(t)
	e.handle(commandUpdate(alice, "plans"))
	sent := e.api.lastSent(t)
	if want := "🗓 <b>Ближайшие планы</b>\nПока ничего не запланировано. Добавьте первый момент в приложении ✨"; sent.Text != want {
		t.Errorf("empty /plans %q", sent.Text)
	}
	if got := webAppURLs(sent.ReplyMarkup); !slices.Equal(got, []string{testWebApp + "?plans=1"}) {
		t.Errorf("open button %v", got)
	}

	e.svc.moments.err = errors.New("disk on fire")
	e.handle(commandUpdate(alice, "plans"))
	if text := e.api.lastSent(t).Text; strings.Contains(text, "Ближайшие планы") || strings.Contains(text, "disk on fire") {
		t.Errorf("failing /plans answered %q", text)
	}
}

func TestMomentDeepLinks(t *testing.T) {
	w := &webApp{}
	if w.momentLink(7) != "" || w.plansLink() != "" {
		t.Error("deep links without a Mini App URL")
	}
	w.set(testWebApp)
	if got := w.momentLink(7); got != testWebApp+"?moment=7" {
		t.Errorf("moment link %q", got)
	}
	if got := w.plansLink(); got != testWebApp+"?plans=1" {
		t.Errorf("plans link %q", got)
	}
}
