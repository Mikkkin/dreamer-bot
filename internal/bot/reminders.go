package bot

import (
	"context"
	"fmt"
	"time"

	"github.com/Mikkkin/dreamer-bot/internal/domain"
	"github.com/Mikkkin/dreamer-bot/internal/service"
)

// reminderEvery is how often due reminders are looked for, so a reminder
// goes out at most this late.
const reminderEvery = time.Minute

// remindLoop sends the due reminders right away (they may have fired while
// the bot was down) and then every interval until ctx is done.
func (n *notifier) remindLoop(ctx context.Context, every time.Duration) {
	n.sendReminders(ctx)
	sweepEvery(ctx, every, func() { n.sendReminders(ctx) })
}

// sendReminders sends every due reminder to everyone the bot can message,
// the author included. Each reminder is claimed first and sent only by the
// claimer, so it goes out at most once, also across restarts; one that
// fails to send is not retried. Failures are logged and never end the loop.
func (n *notifier) sendReminders(ctx context.Context) {
	defer func() {
		if p := recover(); p != nil {
			n.log.Error("bot: reminder panic", "panic", fmt.Sprint(p))
		}
	}()
	s := n.svc.Load()
	if s == nil {
		return
	}
	qctx, cancel := context.WithTimeout(ctx, n.timeout)
	defer cancel()
	due, err := s.Moments.DueReminders(qctx)
	if err != nil {
		n.log.Warn("bot: load due reminders failed", "err", err)
		return
	}
	if len(due) == 0 {
		return
	}
	// Unclaimed reminders stay due for their grace period, so a failure
	// here is retried on the next sweep.
	to, err := reachable(qctx, s)
	if err != nil {
		n.log.Warn("bot: load users for reminders failed", "err", err)
		return
	}
	if len(to) == 0 {
		n.log.Debug("bot: nobody to remind yet", "due", len(due))
		return
	}
	for _, h := range due {
		if ctx.Err() != nil {
			return
		}
		n.remind(ctx, s, to, h)
	}
}

// reachable returns the whitelisted users the bot can message.
func reachable(ctx context.Context, s *service.Services) ([]domain.User, error) {
	users, err := s.Users.List(ctx)
	if err != nil {
		return nil, err
	}
	var out []domain.User
	for _, u := range users {
		if u.HasChat {
			out = append(out, u)
		}
	}
	return out, nil
}

func (n *notifier) remind(ctx context.Context, s *service.Services, to []domain.User, h domain.Happening) {
	cctx, cancel := context.WithTimeout(ctx, n.timeout)
	ok, err := s.Moments.ClaimReminder(cctx, h)
	cancel()
	if err != nil {
		n.log.Warn("bot: claim reminder failed", "moment_id", h.Moment.ID, "err", err)
		return
	}
	if !ok {
		n.log.Debug("bot: reminder already sent or rescheduled", "moment_id", h.Moment.ID)
		return
	}
	// A claimed reminder is never sent again, so shutdown does not cut its
	// delivery short; the timeout still bounds a slow Telegram.
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), n.timeout)
	defer cancel()
	n.deliver(sctx, to, notice{
		text: renderReminder(h, n.now(), maxMessageLen),
		kb:   openKeyboard("Открыть", n.web.momentLink(h.Moment.ID)),
	})
}
