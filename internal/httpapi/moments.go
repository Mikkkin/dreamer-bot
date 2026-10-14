package httpapi

import (
	"net/http"

	"github.com/Mikkkin/dreamer-bot/internal/auth"
	"github.com/Mikkkin/dreamer-bot/internal/domain"
)

// momentJSON is a moment of the shared calendar. Every key is always present.
type momentJSON struct {
	ID      int64      `json:"id"`
	Title   string     `json:"title"`
	Why     string     `json:"why"`
	Date    string     `json:"date"`
	EndDate *string    `json:"end_date"`
	Time    *string    `json:"time"`
	EndTime *string    `json:"end_time"`
	TZ      string     `json:"tz"`
	Repeat  string     `json:"repeat"`
	Remind  *int       `json:"remind"`
	ForUser *int64     `json:"for_user"`
	WishID  *int64     `json:"wish_id"`
	Author  personJSON `json:"author"`
	// ICSURL is a short-lived signed link to the moment as an .ics file, for
	// «В Календарь» (Safari opens it without the Mini App's initData).
	ICSURL    string `json:"ics_url"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

func (p presenter) moment(m domain.Moment) momentJSON {
	out := momentJSON{
		ID:        int64(m.ID),
		Title:     m.Title,
		Why:       m.Why,
		Date:      m.Date.String(),
		TZ:        m.TZ,
		Repeat:    string(m.Repeat),
		Remind:    m.Remind,
		Author:    p.author(m.AuthorID),
		ICSURL:    p.calendar.MomentURL(m.ID),
		CreatedAt: timestamp(m.CreatedAt),
		UpdatedAt: timestamp(m.UpdatedAt),
	}
	if m.EndDate != nil {
		s := m.EndDate.String()
		out.EndDate = &s
	}
	if m.Time != nil {
		s := m.Time.String()
		out.Time = &s
	}
	if m.EndTime != nil {
		s := m.EndTime.String()
		out.EndTime = &s
	}
	if m.ForUser != nil {
		id := int64(*m.ForUser)
		out.ForUser = &id
	}
	if m.WishID != nil {
		id := int64(*m.WishID)
		out.WishID = &id
	}
	return out
}

func (s *server) listMoments(w http.ResponseWriter, r *http.Request, _ auth.WebAppUser) error {
	moments, err := s.svc.Moments.List(r.Context())
	if err != nil {
		return err
	}
	p, err := s.presenter(r.Context())
	if err != nil {
		return err
	}
	out := make([]momentJSON, len(moments))
	for i, m := range moments {
		out[i] = p.moment(m)
	}
	writeJSON(w, http.StatusOK, struct {
		Moments []momentJSON `json:"moments"`
	}{out})
	return nil
}

func (s *server) getMoment(w http.ResponseWriter, r *http.Request, _ auth.WebAppUser) error {
	id, err := pathID[domain.MomentID](r, "id")
	if err != nil {
		return err
	}
	m, err := s.svc.Moments.Get(r.Context(), id)
	if err != nil {
		return err
	}
	return s.writeMoment(w, r, http.StatusOK, m)
}

// momentInput is the body of POST /api/moments. Absent nullable fields are
// null; an absent repeat means a one-off moment.
type momentInput struct {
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
}

func (s *server) createMoment(w http.ResponseWriter, r *http.Request, u auth.WebAppUser) error {
	var in momentInput
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.Repeat == "" {
		in.Repeat = string(domain.RepeatNone)
	}
	d := domain.MomentDraft{
		Title:   in.Title,
		Why:     in.Why,
		Date:    in.Date,
		EndDate: in.EndDate,
		Time:    in.Time,
		EndTime: in.EndTime,
		TZ:      in.TZ,
		Repeat:  in.Repeat,
		Remind:  in.Remind,
	}
	if in.ForUser != nil {
		id := domain.UserID(*in.ForUser)
		d.ForUser = &id
	}
	if in.WishID != nil {
		id := domain.WishID(*in.WishID)
		d.WishID = &id
	}
	m, err := s.svc.Moments.Create(r.Context(), u.ID, d)
	if err != nil {
		return err
	}
	return s.writeMoment(w, r, http.StatusCreated, m)
}

// patchMoment changes the given fields. null clears end_date, time (the
// moment becomes all-day), end_time, remind, for_user and wish_id; for the
// other fields it means "empty", which the domain rejects (or, for why,
// clears).
func (s *server) patchMoment(w http.ResponseWriter, r *http.Request, u auth.WebAppUser) error {
	id, err := pathID[domain.MomentID](r, "id")
	if err != nil {
		return err
	}
	fields, err := decodePatch(w, r, "title", "why", "date", "end_date", "time", "end_time", "tz", "repeat", "remind", "for_user", "wish_id")
	if err != nil {
		return err
	}
	var p domain.MomentPatch
	for _, key := range fields.keys() {
		raw := fields[key]
		switch key {
		case "title":
			p.Title, err = patchValue[string](raw, key)
		case "why":
			p.Why, err = patchValue[string](raw, key)
		case "date":
			p.Date, err = patchValue[string](raw, key)
		case "end_date":
			p.EndDate, err = patchNullable[string](raw, key)
		case "time":
			p.Time, err = patchNullable[string](raw, key)
		case "end_time":
			p.EndTime, err = patchNullable[string](raw, key)
		case "tz":
			p.TZ, err = patchValue[string](raw, key)
		case "repeat":
			p.Repeat, err = patchValue[string](raw, key)
		case "remind":
			p.Remind, err = patchNullable[int](raw, key)
		case "for_user":
			p.ForUser, err = patchNullable[domain.UserID](raw, key)
		case "wish_id":
			p.WishID, err = patchNullable[domain.WishID](raw, key)
		}
		if err != nil {
			return err
		}
	}
	m, err := s.svc.Moments.Update(r.Context(), u.ID, id, p)
	if err != nil {
		return err
	}
	return s.writeMoment(w, r, http.StatusOK, m)
}

func (s *server) deleteMoment(w http.ResponseWriter, r *http.Request, u auth.WebAppUser) error {
	id, err := pathID[domain.MomentID](r, "id")
	if err != nil {
		return err
	}
	if err := s.svc.Moments.Delete(r.Context(), u.ID, id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *server) writeMoment(w http.ResponseWriter, r *http.Request, status int, m domain.Moment) error {
	p, err := s.presenter(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, status, p.moment(m))
	return nil
}

// feedJSON is the caller's own subscription. The paths carry the secret
// token; the app builds absolute URLs from its own origin, so the server
// never needs to know its public hostname.
type feedJSON struct {
	FeedPath    string  `json:"feed_path"`
	ConnectPath string  `json:"connect_path"`
	CreatedAt   string  `json:"created_at"`
	LastUsedAt  *string `json:"last_used_at"`
}

type feedEnvelope struct {
	Feed *feedJSON `json:"feed"`
}

func (s *server) feedJSON(f domain.CalendarFeed) *feedJSON {
	token := s.calendar.FeedToken(f)
	out := &feedJSON{
		FeedPath:    feedPathPrefix + token + icsSuffix,
		ConnectPath: connectPathPrefix + token,
		CreatedAt:   timestamp(f.CreatedAt),
	}
	if f.LastUsedAt != nil {
		t := timestamp(*f.LastUsedAt)
		out.LastUsedAt = &t
	}
	return out
}

func (s *server) getFeed(w http.ResponseWriter, r *http.Request, u auth.WebAppUser) error {
	f, ok, err := s.svc.Feeds.Get(r.Context(), u.ID)
	if err != nil {
		return err
	}
	var env feedEnvelope
	if ok {
		env.Feed = s.feedJSON(f)
	}
	writeJSON(w, http.StatusOK, env)
	return nil
}

func (s *server) enableFeed(w http.ResponseWriter, r *http.Request, u auth.WebAppUser) error {
	f, err := s.svc.Feeds.Enable(r.Context(), u.ID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, feedEnvelope{Feed: s.feedJSON(f)})
	return nil
}

func (s *server) resetFeed(w http.ResponseWriter, r *http.Request, u auth.WebAppUser) error {
	f, err := s.svc.Feeds.Reset(r.Context(), u.ID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, feedEnvelope{Feed: s.feedJSON(f)})
	return nil
}

func (s *server) disableFeed(w http.ResponseWriter, r *http.Request, u auth.WebAppUser) error {
	if err := s.svc.Feeds.Disable(r.Context(), u.ID); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
