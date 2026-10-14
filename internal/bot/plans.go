package bot

import (
	"context"
	"strconv"
	"time"

	"github.com/Mikkkin/dreamer-bot/internal/domain"
)

const (
	// plansHorizon is how far ahead /plans looks.
	plansHorizon = 90 * 24 * time.Hour
	// plansShown is how many upcoming moments /plans lists; the rest are
	// in the Mini App.
	plansShown = 8
	// momentWhyExcerpt bounds the «почему» quoted in notices and reminders.
	momentWhyExcerpt = 200
)

// weekdays are the short Russian names, indexed by time.Weekday.
var weekdays = [...]string{"вс", "пн", "вт", "ср", "чт", "пт", "сб"}

// months are the genitive month names ("18 октября"), indexed by time.Month.
var months = [...]string{"", "января", "февраля", "марта", "апреля", "мая", "июня",
	"июля", "августа", "сентября", "октября", "ноября", "декабря"}

// dayText is "18 октября", or "18 октября 2027" with the year.
func dayText(d domain.CivilDate, withYear bool) string {
	s := strconv.Itoa(d.Day) + " " + months[d.Month]
	if withYear {
		s += " " + strconv.Itoa(d.Year)
	}
	return s
}

// daysText names the days an occurrence covers: "вс, 18 октября" for one
// day, "18–25 октября" or "30 октября – 2 ноября" for several. The year is
// shown only when it is not thisYear.
func daysText(o domain.Occurrence, thisYear int) string {
	first, last := o.Date, o.LastDate
	switch {
	case first == last:
		return weekdays[first.Weekday()] + ", " + dayText(first, first.Year != thisYear)
	case first.Year != last.Year:
		return dayText(first, true) + " – " + dayText(last, true)
	case first.Month != last.Month:
		return dayText(first, false) + " – " + dayText(last, last.Year != thisYear)
	}
	return strconv.Itoa(first.Day) + "–" + dayText(last, last.Year != thisYear)
}

// clockText is "19:00", "19:00–21:00" or, for an all-day moment, "весь день".
func clockText(m domain.Moment) string {
	if m.Time == nil {
		return "весь день"
	}
	s := m.Time.String()
	if m.EndTime != nil {
		s += "–" + m.EndTime.String()
	}
	return s
}

// whenText describes an occurrence in the moment's own zone: "вс, 18
// октября · 19:00", "вс, 18 октября · весь день" or "18–25 октября". now
// decides whether the year is worth showing.
func whenText(m domain.Moment, o domain.Occurrence, now time.Time) string {
	days := daysText(o, now.In(m.Location()).Year())
	if o.Date != o.LastDate {
		return days
	}
	return days + " · " + clockText(m)
}

// shownOccurrence is the occurrence a notice talks about: the one in
// progress or next, or the moment's own date when it is over.
func shownOccurrence(m domain.Moment, now time.Time) domain.Occurrence {
	if o, ok := m.NextOccurrence(now); ok {
		return o
	}
	return m.FirstOccurrence()
}

// daysAway counts the days from now to the occurrence, both in the
// moment's zone, so «завтра» means tomorrow where the plan happens.
func daysAway(m domain.Moment, o domain.Occurrence, now time.Time) int {
	return domain.DateOf(now.In(m.Location())).DaysUntil(o.Date)
}

// relativeDay names the occurrence's day as seen at now: «Сегодня»,
// «Завтра», «Послезавтра», «Через неделю» or «Через 5 дней».
func relativeDay(m domain.Moment, o domain.Occurrence, now time.Time) string {
	n := daysAway(m, o, now)
	switch {
	case n <= 0:
		return "Сегодня"
	case n == 1:
		return "Завтра"
	case n == 2:
		return "Послезавтра"
	case n == 7:
		return "Через неделю"
	}
	return "Через " + strconv.Itoa(n) + " " + plural(n, "день", "дня", "дней")
}

// reminderWord heads a reminder: «Сейчас» when it fires as a timed moment
// starts, otherwise the relative day.
func reminderWord(m domain.Moment, o domain.Occurrence, now time.Time) string {
	if m.Time != nil && m.Remind != nil && *m.Remind == domain.RemindAtStart {
		return "Сейчас"
	}
	return relativeDay(m, o, now)
}

func whyLine(h *htmlText, why string) {
	if why == "" {
		return
	}
	text, _ := excerpt(why, momentWhyExcerpt)
	h.NL().Text("Почему: " + text)
}

func renderMomentCreated(actor string, m domain.Moment, now time.Time, limit int) string {
	h := newHTML(limit)
	h.Text("🗓 ").Bold(actor).Text(" · новый план").NL()
	h.Text("«" + m.Title + "»").NL()
	h.Text(capitalize(whenText(m, shownOccurrence(m, now), now)))
	whyLine(h, m.Why)
	return h.String()
}

// renderMomentRescheduled shows where the moment moved to.
func renderMomentRescheduled(actor string, m domain.Moment, now time.Time, limit int) string {
	h := newHTML(limit)
	h.Text("🔁 ").Bold(actor).Text(" · перенесено").NL()
	h.Text("«" + m.Title + "» → " + whenText(m, shownOccurrence(m, now), now))
	return h.String()
}

func renderMomentDeleted(actor string, m domain.Moment, limit int) string {
	h := newHTML(limit)
	h.Text("🗑 ").Bold(actor).Text(" · отменено «" + m.Title + "»")
	return h.String()
}

func renderReminder(hp domain.Happening, now time.Time, limit int) string {
	m, o := hp.Moment, hp.Occurrence
	h := newHTML(limit)
	h.Text("⏰ ").Bold(reminderWord(m, o, now)).Text(" · «" + m.Title + "»").NL()
	h.Text(capitalize(whenText(m, o, now)))
	whyLine(h, m.Why)
	return h.String()
}

// planLine is one line of /plans: "Сегодня · 19:00 — Ужин", "Вс, 18
// октября — Концерт" or "18–25 октября — Отпуск".
func planLine(hp domain.Happening, now time.Time) string {
	m, o := hp.Moment, hp.Occurrence
	if o.Date != o.LastDate {
		return daysText(o, now.In(m.Location()).Year()) + " — " + m.Title
	}
	day := capitalize(daysText(o, now.In(m.Location()).Year()))
	switch daysAway(m, o, now) {
	case 0:
		day = "Сегодня"
	case 1:
		day = "Завтра"
	}
	if m.Time != nil {
		day += " · " + clockText(m)
	}
	return day + " — " + m.Title
}

func renderPlans(list []domain.Happening, now time.Time) string {
	h := newHTML(maxMessageLen)
	h.Text("🗓 ").Bold("Ближайшие планы").NL()
	if len(list) == 0 {
		h.Text("Пока ничего не запланировано. Добавьте первый момент в приложении ✨")
		return h.String()
	}
	for i, hp := range list[:min(len(list), plansShown)] {
		if i > 0 {
			h.NL()
		}
		h.Text("• " + planLine(hp, now))
	}
	if rest := len(list) - plansShown; rest > 0 {
		h.NL().Text("…и ещё " + strconv.Itoa(rest) + " " + plural(rest, "план", "плана", "планов"))
	}
	return h.String()
}

// sendPlans answers /plans with the moments of the next three months.
func (a *app) sendPlans(ctx context.Context, chatID int64) {
	now := a.now()
	list, err := a.svc.Moments.Upcoming(ctx, now.Add(plansHorizon))
	if err != nil {
		a.say(ctx, chatID, a.userError(err, "list upcoming moments"))
		return
	}
	if _, err := sendHTML(ctx, a.api, chatID, renderPlans(list, now), openKeyboard("Открыть планы", a.web.plansLink())); err != nil {
		a.log.Warn("bot: send plans failed", "err", err)
	}
}
