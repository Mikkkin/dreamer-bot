package bot

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	tg "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/Mikkkin/dreamer-bot/internal/domain"
	"github.com/Mikkkin/dreamer-bot/internal/service"
)

const (
	// notifyCreatedDelay lets the author finish the new item (photos are
	// uploaded right after it is created) before the partner hears of it.
	notifyCreatedDelay = 15 * time.Second
	// notifyUpdatedQuiet is how long a recipe must stay unchanged before its
	// edits are announced: one edit in the Mini App is several API calls
	// (fields, then each photo), and the partner should hear of it once.
	notifyUpdatedQuiet = 60 * time.Second
	// notifyTimeout bounds the delivery of one notification.
	notifyTimeout = 30 * time.Second
	// maxPhotoUpload is the Bot API limit for sendPhoto.
	maxPhotoUpload int64 = 10 << 20
)

// notifier implements service.Notifier. Every notice is delivered in its own
// goroutine, detached from the request that triggered it; drain waits for
// all of them on shutdown (pending recipe edits and imports are announced
// right away).
type notifier struct {
	api         messenger
	web         *webApp
	log         *slog.Logger
	svc         atomic.Pointer[service.Services]
	delay       time.Duration // before a creation is announced
	quiet       time.Duration // after the last edit of a recipe
	importQuiet time.Duration // after an import or the importer's last edit
	timeout     time.Duration
	now         func() time.Time

	mu       sync.Mutex
	closed   bool
	quit     chan struct{}
	wg       sync.WaitGroup
	creating map[domain.RecipeID]int            // RecipeCreated notices not delivered yet
	updates  map[updateKey]*pendingUpdate       // edit bursts waiting for quiet
	imports  map[domain.RecipeID]*pendingImport // imported recipes in their review window
	plans    map[domain.MomentID]*pendingPlan   // MomentCreated notices not delivered yet
	moves    map[moveKey]*pendingMove           // reschedule bursts waiting for quiet
}

// updateKey identifies one burst of edits: a recipe changed by one person
// (whose partners are told). Edits by the other partner form their own burst.
type updateKey struct {
	recipe domain.RecipeID
	actor  domain.UserID
}

// pendingUpdate is the latest state of an edit burst; guarded by
// notifier.mu. bump wakes the waiting goroutine when due moves.
type pendingUpdate struct {
	r    service.Recipients
	rec  domain.Recipe
	due  time.Time
	bump chan struct{}
}

var _ service.Notifier = (*notifier)(nil)

func newNotifier(api messenger, web *webApp, log *slog.Logger) *notifier {
	return &notifier{
		api:         api,
		web:         web,
		log:         log,
		delay:       notifyCreatedDelay,
		quiet:       notifyUpdatedQuiet,
		importQuiet: notifyImportedQuiet,
		timeout:     notifyTimeout,
		now:         time.Now,
		quit:        make(chan struct{}),
		creating:    make(map[domain.RecipeID]int),
		updates:     make(map[updateKey]*pendingUpdate),
		imports:     make(map[domain.RecipeID]*pendingImport),
		plans:       make(map[domain.MomentID]*pendingPlan),
		moves:       make(map[moveKey]*pendingMove),
	}
}

// attach gives the notifier access to the services, used to reload items
// before announcing them and to read cover photos.
func (n *notifier) attach(s *service.Services) { n.svc.Store(s) }

// WishCreated announces a new wish after a short delay, with its final title
// and cover. A wish deleted in the meantime is not announced.
func (n *notifier) WishCreated(ctx context.Context, r service.Recipients, w domain.Wish) {
	n.spawn(ctx, func(ctx context.Context) {
		n.pause()
		ctx, cancel := context.WithTimeout(ctx, n.timeout)
		defer cancel()
		w, ok := n.reloadWish(ctx, w)
		if !ok {
			return
		}
		actor := r.Actor.DisplayName()
		n.deliver(ctx, r.To, notice{
			cover:   coverOf(w.Images),
			caption: renderWishCreated(actor, w, maxCaptionLen),
			text:    renderWishCreated(actor, w, maxMessageLen),
			kb:      openKeyboard("Открыть ✨", n.web.wishLink(w.ID)),
		})
	})
}

// WishFulfilled announces a fulfilled wish right away.
func (n *notifier) WishFulfilled(ctx context.Context, r service.Recipients, w domain.Wish) {
	n.spawn(ctx, func(ctx context.Context) {
		ctx, cancel := context.WithTimeout(ctx, n.timeout)
		defer cancel()
		actor := r.Actor.DisplayName()
		n.deliver(ctx, r.To, notice{
			cover:   coverOf(w.Images),
			caption: renderWishFulfilled(actor, w, maxCaptionLen),
			text:    renderWishFulfilled(actor, w, maxMessageLen),
			kb:      openKeyboard("Открыть ✨", n.web.wishLink(w.ID)),
		})
	})
}

// RecipeCreated announces a new recipe after a short delay. Until the notice
// reloads the recipe, edits of it (the photos uploaded right after creating
// it) are not announced separately: the notice shows that state. Edits made
// while it is being delivered are announced as usual.
func (n *notifier) RecipeCreated(ctx context.Context, r service.Recipients, rec domain.Recipe) {
	n.mu.Lock()
	n.creating[rec.ID]++
	n.mu.Unlock()
	spawned := n.spawn(ctx, func(ctx context.Context) {
		n.pause()
		ctx, cancel := context.WithTimeout(ctx, n.timeout)
		defer cancel()
		rec, ok := n.reloadRecipe(ctx, rec)
		n.created(rec.ID)
		if !ok {
			return
		}
		actor := r.Actor.DisplayName()
		n.deliver(ctx, r.To, notice{
			cover:   coverOf(rec.Images),
			caption: renderRecipeCreated(actor, rec, maxCaptionLen),
			text:    renderRecipeCreated(actor, rec, maxMessageLen),
			kb:      openKeyboard("Открыть ✨", n.web.recipeLink(rec.ID)),
		})
	})
	if !spawned {
		n.created(rec.ID)
	}
}

// created marks a RecipeCreated notice as done.
func (n *notifier) created(id domain.RecipeID) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.creating[id]--; n.creating[id] <= 0 {
		delete(n.creating, id)
	}
}

func (n *notifier) isCreating(id domain.RecipeID) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.creating[id] > 0
}

// RecipeUpdated coalesces edits: the partner hears of a recipe once it has
// stayed unchanged for the quiet period. Edits while the recipe's creation
// notice is pending are folded into that notice, edits by the importer of
// a recipe in its review window restart the window instead, and a recipe
// deleted in the meantime is not announced.
func (n *notifier) RecipeUpdated(ctx context.Context, r service.Recipients, rec domain.Recipe) {
	if n.foldIntoImport(r, rec) {
		return
	}
	key := updateKey{recipe: rec.ID, actor: r.Actor.ID}
	n.mu.Lock()
	if n.creating[rec.ID] > 0 {
		n.mu.Unlock()
		n.log.Debug("bot: recipe edit folded into its creation notice", "recipe_id", rec.ID)
		return
	}
	due := n.now().Add(n.quiet)
	if p, ok := n.updates[key]; ok {
		p.r, p.rec, p.due = r, rec, due
		n.mu.Unlock()
		wake(p.bump)
		return
	}
	p := &pendingUpdate{r: r, rec: rec, due: due, bump: make(chan struct{}, 1)}
	n.updates[key] = p
	n.mu.Unlock()
	if !n.spawn(ctx, func(ctx context.Context) { n.announceUpdate(ctx, key, p) }) {
		n.mu.Lock()
		delete(n.updates, key)
		n.mu.Unlock()
	}
}

func (n *notifier) announceUpdate(ctx context.Context, key updateKey, p *pendingUpdate) {
	r, rec := n.awaitQuiet(key, p)
	ctx, cancel := context.WithTimeout(ctx, n.timeout)
	defer cancel()
	if n.isCreating(rec.ID) {
		return
	}
	rec, ok := n.reloadRecipe(ctx, rec)
	if !ok {
		return
	}
	n.deliver(ctx, r.To, notice{
		text: renderRecipeUpdated(r.Actor.DisplayName(), rec, maxMessageLen),
		kb:   openKeyboard("Открыть ✨", n.web.recipeLink(rec.ID)),
	})
}

// awaitQuiet waits until the burst has seen no edit for the quiet period
// (or the notifier shuts down), then removes it from the pending set and
// returns its latest state. Later edits start a new burst.
func (n *notifier) awaitQuiet(key updateKey, p *pendingUpdate) (r service.Recipients, rec domain.Recipe) {
	n.waitQuiet(&p.due, p.bump, func() {
		delete(n.updates, key)
		r, rec = p.r, p.rec
	})
	return r, rec
}

// waitQuiet sleeps until *due (moved by later edits under n.mu, which then
// send on bump) has passed or the notifier shuts down. It calls done under
// n.mu, so an edit either lands before it or starts a new burst.
func (n *notifier) waitQuiet(due *time.Time, bump <-chan struct{}, done func()) {
	for {
		n.mu.Lock()
		wait := due.Sub(n.now())
		if wait <= 0 || n.closed {
			done()
			n.mu.Unlock()
			return
		}
		n.mu.Unlock()
		t := time.NewTimer(wait)
		select {
		case <-t.C:
		case <-bump:
		case <-n.quit:
		}
		t.Stop()
	}
}

// RecipeCooked tells partners right away and lets them rate this cooking
// from the notice.
func (n *notifier) RecipeCooked(ctx context.Context, r service.Recipients, rec domain.Recipe, cook domain.Cook) {
	n.spawn(ctx, func(ctx context.Context) {
		ctx, cancel := context.WithTimeout(ctx, n.timeout)
		defer cancel()
		n.deliver(ctx, r.To, notice{
			text: renderRecipeCooked(r.Actor.DisplayName(), rec.Title, starsBy(cook, cook.CookedBy), 0, maxMessageLen),
			kb:   rateKeyboard(rec.ID, cook.ID, n.web.recipeLink(rec.ID), 0),
		})
	})
}

// RecipeRated tells partners about a rating (with its comment) right away.
func (n *notifier) RecipeRated(ctx context.Context, r service.Recipients, rec domain.Recipe, _ domain.Cook, rating domain.Rating) {
	n.spawn(ctx, func(ctx context.Context) {
		ctx, cancel := context.WithTimeout(ctx, n.timeout)
		defer cancel()
		n.deliver(ctx, r.To, notice{text: renderRecipeRated(r.Actor.DisplayName(), rec, rating, maxMessageLen)})
	})
}

// WishSaved tells partners about money put aside, with the fresh total.
func (n *notifier) WishSaved(ctx context.Context, r service.Recipients, w domain.Wish, s domain.Saving) {
	n.spawn(ctx, func(ctx context.Context) {
		ctx, cancel := context.WithTimeout(ctx, n.timeout)
		defer cancel()
		w, ok := n.reloadWish(ctx, w)
		if !ok {
			return
		}
		n.deliver(ctx, r.To, notice{text: renderWishSaved(r.Actor.DisplayName(), w, s, maxMessageLen)})
	})
}

// pendingPlan is a MomentCreated notice in its delay; guarded by
// notifier.mu. The author's reschedules meanwhile update m, so the notice
// shows the latest date even when the moment cannot be reloaded.
type pendingPlan struct {
	m      domain.Moment
	author domain.UserID
	to     []domain.User
}

// moveKey identifies one burst of reschedules: a moment moved by one person.
type moveKey struct {
	moment domain.MomentID
	actor  domain.UserID
}

// pendingMove is the latest state of a reschedule burst; guarded by
// notifier.mu.
type pendingMove struct {
	r    service.Recipients
	m    domain.Moment
	due  time.Time
	bump chan struct{}
}

// MomentCreated announces a new moment after a short delay with its latest
// date. A moment deleted in the meantime was added by mistake: nobody
// hears of it.
func (n *notifier) MomentCreated(ctx context.Context, r service.Recipients, m domain.Moment) {
	p := &pendingPlan{m: m, author: r.Actor.ID, to: r.To}
	n.mu.Lock()
	n.plans[m.ID] = p
	n.mu.Unlock()
	spawned := n.spawn(ctx, func(ctx context.Context) {
		n.pause()
		ctx, cancel := context.WithTimeout(ctx, n.timeout)
		defer cancel()
		// Taking the notice out before the reload means a move from now on
		// starts its own burst instead of folding into a notice that is
		// already being built with the old date.
		if !n.planDone(m.ID, p) {
			return
		}
		m, ok := n.reloadMoment(ctx, p.m)
		if !ok {
			return
		}
		n.deliver(ctx, r.To, notice{
			text: renderMomentCreated(r.Actor.DisplayName(), m, n.now(), maxMessageLen),
			kb:   openKeyboard("Открыть", n.web.momentLink(m.ID)),
		})
	})
	if !spawned {
		n.planDone(m.ID, p)
	}
}

// planDone removes the pending creation notice p and reports whether it was
// still pending, i.e. MomentDeleted has not cancelled it.
func (n *notifier) planDone(id domain.MomentID, p *pendingPlan) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.plans[id] != p {
		return false
	}
	delete(n.plans, id)
	return true
}

// isPlanPending reports whether actor's creation notice of the moment is
// still waiting, so their move is told there.
func (n *notifier) isPlanPending(id domain.MomentID, actor domain.UserID) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	p := n.plans[id]
	return p != nil && p.author == actor
}

// MomentRescheduled coalesces moves: the partner hears where the moment
// went once it has stayed put for the quiet period. A move while the
// creation notice is pending is folded into that notice, and a moment
// deleted in the meantime is not announced.
func (n *notifier) MomentRescheduled(ctx context.Context, r service.Recipients, m domain.Moment) {
	key := moveKey{moment: m.ID, actor: r.Actor.ID}
	n.mu.Lock()
	// Only the author's own moves fold into their pending creation notice;
	// a move by the partner is news for the author and goes out on its own.
	if p := n.plans[m.ID]; p != nil && p.author == r.Actor.ID {
		p.m = m
		n.mu.Unlock()
		n.log.Debug("bot: moment reschedule folded into its creation notice", "moment_id", m.ID)
		return
	}
	due := n.now().Add(n.quiet)
	if p, ok := n.moves[key]; ok {
		p.r, p.m, p.due = r, m, due
		n.mu.Unlock()
		wake(p.bump)
		return
	}
	p := &pendingMove{r: r, m: m, due: due, bump: make(chan struct{}, 1)}
	n.moves[key] = p
	n.mu.Unlock()
	if !n.spawn(ctx, func(ctx context.Context) { n.announceMove(ctx, key, p) }) {
		n.mu.Lock()
		delete(n.moves, key)
		n.mu.Unlock()
	}
}

func (n *notifier) announceMove(ctx context.Context, key moveKey, p *pendingMove) {
	var r service.Recipients
	var m domain.Moment
	n.waitQuiet(&p.due, p.bump, func() {
		delete(n.moves, key)
		r, m = p.r, p.m
	})
	ctx, cancel := context.WithTimeout(ctx, n.timeout)
	defer cancel()
	if n.isPlanPending(m.ID, r.Actor.ID) {
		return
	}
	m, ok := n.reloadMoment(ctx, m)
	if !ok {
		return
	}
	n.deliver(ctx, r.To, notice{
		text: renderMomentRescheduled(r.Actor.DisplayName(), m, n.now(), maxMessageLen),
		kb:   openKeyboard("Открыть", n.web.momentLink(m.ID)),
	})
}

// MomentDeleted announces a cancelled moment right away. When its creation
// notice is still pending, that notice is dropped and only those who knew
// of the moment hear of the cancellation: nobody, when the author deletes
// it, or the author, when the partner does.
func (n *notifier) MomentDeleted(ctx context.Context, r service.Recipients, m domain.Moment) {
	n.mu.Lock()
	p := n.plans[m.ID]
	delete(n.plans, m.ID)
	n.mu.Unlock()
	to := r.To
	if p != nil {
		to = slices.DeleteFunc(slices.Clone(to), func(u domain.User) bool {
			return slices.ContainsFunc(p.to, func(v domain.User) bool { return v.ID == u.ID })
		})
		n.log.Debug("bot: moment deleted before its creation notice", "moment_id", m.ID)
	}
	if len(to) == 0 {
		return
	}
	n.spawn(ctx, func(ctx context.Context) {
		ctx, cancel := context.WithTimeout(ctx, n.timeout)
		defer cancel()
		n.deliver(ctx, to, notice{
			text: renderMomentDeleted(r.Actor.DisplayName(), m, maxMessageLen),
			kb:   openKeyboard("Планы", n.web.plansLink()),
		})
	})
}

func (n *notifier) reloadMoment(ctx context.Context, m domain.Moment) (domain.Moment, bool) {
	s := n.svc.Load()
	if s == nil {
		return m, true
	}
	fresh, err := s.Moments.Get(ctx, m.ID)
	switch {
	case err == nil:
		return fresh, true
	case errors.Is(err, domain.ErrNotFound):
		n.log.Debug("bot: moment deleted before notification", "moment_id", m.ID)
		return m, false
	}
	n.log.Warn("bot: reload moment for notification failed", "moment_id", m.ID, "err", err)
	return m, true
}

// starsBy returns the stars user gave the cooking, 0 when none.
func starsBy(c domain.Cook, user domain.UserID) int {
	for _, rt := range c.Ratings {
		if rt.UserID == user {
			return rt.Stars
		}
	}
	return 0
}

// spawn runs fn in a tracked goroutine with a context that survives the
// caller's request. After drain has started, notices are dropped and spawn
// reports false.
func (n *notifier) spawn(ctx context.Context, fn func(context.Context)) bool {
	n.mu.Lock()
	if n.closed {
		n.mu.Unlock()
		n.log.Warn("bot: shutting down, notification dropped")
		return false
	}
	n.wg.Add(1)
	n.mu.Unlock()

	detached := context.WithoutCancel(ctx)
	go func() {
		defer n.wg.Done()
		defer func() {
			if p := recover(); p != nil {
				n.log.Error("bot: notification panic", "panic", fmt.Sprint(p))
			}
		}()
		fn(detached)
	}()
	return true
}

// pause waits for the announcement delay, cut short by shutdown.
func (n *notifier) pause() {
	if n.delay <= 0 {
		return
	}
	t := time.NewTimer(n.delay)
	defer t.Stop()
	select {
	case <-t.C:
	case <-n.quit:
	}
}

// drain stops accepting notices and waits for those in flight.
func (n *notifier) drain() {
	n.mu.Lock()
	if !n.closed {
		n.closed = true
		close(n.quit)
	}
	n.mu.Unlock()
	n.wg.Wait()
}

func (n *notifier) reloadWish(ctx context.Context, w domain.Wish) (domain.Wish, bool) {
	s := n.svc.Load()
	if s == nil {
		return w, true
	}
	fresh, err := s.Wishes.Get(ctx, w.ID)
	switch {
	case err == nil:
		return fresh, true
	case errors.Is(err, domain.ErrNotFound):
		n.log.Debug("bot: wish deleted before notification", "wish_id", w.ID)
		return w, false
	}
	n.log.Warn("bot: reload wish for notification failed", "wish_id", w.ID, "err", err)
	return w, true
}

func (n *notifier) reloadRecipe(ctx context.Context, r domain.Recipe) (domain.Recipe, bool) {
	s := n.svc.Load()
	if s == nil {
		return r, true
	}
	fresh, err := s.Recipes.Get(ctx, r.ID)
	switch {
	case err == nil:
		return fresh, true
	case errors.Is(err, domain.ErrNotFound):
		n.log.Debug("bot: recipe deleted before notification", "recipe_id", r.ID)
		return r, false
	}
	n.log.Warn("bot: reload recipe for notification failed", "recipe_id", r.ID, "err", err)
	return r, true
}

type notice struct {
	cover   *domain.ImageID
	caption string
	text    string
	kb      *models.InlineKeyboardMarkup // nil = no buttons
}

// deliver sends the notice to every recipient. Failures (e.g. a partner who
// blocked the bot) are logged and never propagated.
func (n *notifier) deliver(ctx context.Context, to []domain.User, msg notice) {
	kb := msg.kb
	var photo []byte
	if msg.cover != nil {
		photo = n.loadCover(ctx, *msg.cover)
	}
	for _, u := range to {
		chatID := int64(u.ID)
		if photo != nil {
			_, err := n.api.SendPhoto(ctx, &tg.SendPhotoParams{
				ChatID:      chatID,
				Photo:       &models.InputFileUpload{Filename: "cover.jpg", Data: bytes.NewReader(photo)},
				Caption:     msg.caption,
				ParseMode:   models.ParseModeHTML,
				ReplyMarkup: markup(kb),
			})
			if err == nil {
				continue
			}
			if errors.Is(err, tg.ErrorForbidden) {
				n.log.Warn("bot: partner unreachable", "user_id", u.ID, "err", err)
				continue
			}
			n.log.Warn("bot: notification photo failed, sending text", "user_id", u.ID, "err", err)
		}
		if _, err := sendHTML(ctx, n.api, chatID, msg.text, kb); err != nil {
			n.log.Warn("bot: notification failed", "user_id", u.ID, "err", err)
		}
	}
}

// loadCover reads the cover photo into memory so it can be uploaded to
// several recipients; nil means "send text only".
func (n *notifier) loadCover(ctx context.Context, id domain.ImageID) []byte {
	s := n.svc.Load()
	if s == nil {
		return nil
	}
	f, err := s.Images.Open(ctx, id, service.VariantFull)
	if err != nil {
		n.log.Warn("bot: open cover for notification failed", "image_id", id, "err", err)
		return nil
	}
	defer f.Content.Close()
	data, err := io.ReadAll(io.LimitReader(f.Content, maxPhotoUpload+1))
	if err != nil || int64(len(data)) > maxPhotoUpload {
		n.log.Warn("bot: cover unusable for notification", "image_id", id, "err", err)
		return nil
	}
	return data
}
