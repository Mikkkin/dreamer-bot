package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strconv"
	"time"

	"github.com/Mikkkin/dreamer-bot/internal/domain"
)

const (
	// The labels domain-separate the calendar keys from each other and from
	// the initData and media keys, although all of them come from the same
	// bot token.
	feedKeyLabel   = "dreamer/calendar-feed/v1"
	momentKeyLabel = "dreamer/moment-ics/v1"
	// momentURLTTL is the minimum lifetime of a signed .ics link: the Mini
	// App embeds it in every moment, like media URLs.
	momentURLTTL = 12 * time.Hour
	// FeedTokenLen is the length of a feed token: a SHA-256 MAC in
	// unpadded base64url.
	FeedTokenLen = 43
)

// CalendarSigner derives the capability URLs of the shared calendar that
// calendar apps open without Telegram: each person's subscription feed and
// a short-lived link to the .ics of one moment. It is safe for concurrent
// use.
//
// A feed token is HMAC(feed key, "<user>/<generation>/<issued ms>"), so the
// address can be shown again at any time without storing a secret, a new
// generation revokes the old address, and a database created anew never
// re-issues an address that was given out before (its feeds are issued at
// other times). Rotating the bot token rotates every address, which then
// has to be subscribed again.
type CalendarSigner struct {
	feedKey   []byte
	momentKey []byte
	now       func() time.Time
}

// NewCalendarSigner derives both keys from the bot token. A nil now means
// time.Now.
func NewCalendarSigner(botToken string, now func() time.Time) *CalendarSigner {
	if now == nil {
		now = time.Now
	}
	return &CalendarSigner{feedKey: derive(feedKeyLabel, botToken), momentKey: derive(momentKeyLabel, botToken), now: now}
}

func derive(label, botToken string) []byte {
	m := hmac.New(sha256.New, []byte(label))
	m.Write([]byte(botToken))
	return m.Sum(nil)
}

// FeedToken returns the secret part of the feed's address: 43 characters
// of [A-Za-z0-9_-].
func (s *CalendarSigner) FeedToken(f domain.CalendarFeed) string {
	m := hmac.New(sha256.New, s.feedKey)
	m.Write([]byte(strconv.FormatInt(int64(f.UserID), 10) + "/" + strconv.FormatInt(f.Generation, 10) + "/" +
		strconv.FormatInt(f.CreatedAt.UnixMilli(), 10)))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// IsFeedToken reports whether s has the shape of a feed token, so that
// anything else is refused before any MAC is computed.
func IsFeedToken(s string) bool {
	if len(s) != FeedTokenLen {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	// 43 characters carry 258 bits; the last one must leave the two extra
	// bits zero, or two spellings would decode to the same MAC.
	_, err := base64.RawURLEncoding.Strict().DecodeString(s)
	return err == nil
}

// MomentURL returns "/cal/moment/{id}.ics?exp={unix}&sig={hex}". Like media
// URLs, the expiry is rounded up to the next full hour, so the URL is the
// same for an hour and the moment JSON stays stable.
func (s *CalendarSigner) MomentURL(id domain.MomentID) string {
	exp := expiryAfter(s.now(), momentURLTTL)
	return "/cal/moment/" + strconv.FormatInt(int64(id), 10) + ".ics?exp=" + strconv.FormatInt(exp, 10) +
		"&sig=" + hex.EncodeToString(s.momentMAC(int64(id), exp))
}

// VerifyMoment reports whether sig is a valid, unexpired signature for the
// moment's .ics. exp and sig are the raw query values; non-canonical
// encodings are rejected.
func (s *CalendarSigner) VerifyMoment(id domain.MomentID, exp, sig string) bool {
	if id <= 0 {
		return false
	}
	expUnix, got, ok := parseSigned(exp, sig)
	if !ok || !hmac.Equal(s.momentMAC(int64(id), expUnix), got) {
		return false
	}
	return s.now().Unix() <= expUnix
}

func (s *CalendarSigner) momentMAC(id, exp int64) []byte {
	m := hmac.New(sha256.New, s.momentKey)
	m.Write([]byte(strconv.FormatInt(id, 10) + "/" + strconv.FormatInt(exp, 10)))
	return m.Sum(nil)
}
