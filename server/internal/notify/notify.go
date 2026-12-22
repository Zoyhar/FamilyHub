// Package notify turns what the store queues into notifications on people's devices.
package notify

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"
	"unicode/utf8"

	"github.com/Zoyhar/FamilyHub/server/internal/store"
	"github.com/Zoyhar/FamilyHub/server/internal/webpush"
)

const (
	maxText = 200 // characters of a title or body; phones show less, and push services take 4 KB at most
	testTTL = time.Minute
)

// Store is the part of the database the notifier needs.
type Store interface {
	QueueAlarms(ctx context.Context) error
	QueueMorning(ctx context.Context) error
	DueNotifications(ctx context.Context) ([]store.Notification, error)
	NotificationSent(ctx context.Context, key string) error
	NotificationFailed(ctx context.Context, key string) error
	PushSubscriptions(ctx context.Context, user string) ([]store.PushSubscription, error)
	ForgetPushSubscription(ctx context.Context, endpoint string) error
}

type Sender interface {
	PublicKey() string
	Send(ctx context.Context, sub webpush.Subscription, payload []byte, ttl time.Duration) error
}

type Notifier struct {
	store  Store
	sender Sender
	log    *slog.Logger
	now    func() time.Time
}

func New(s Store, sender Sender, log *slog.Logger) *Notifier {
	return &Notifier{store: s, sender: sender, log: log, now: time.Now}
}

func (n *Notifier) PublicKey() string { return n.sender.PublicKey() }

// Run sends what is due every interval until ctx ends.
func (n *Notifier) Run(ctx context.Context, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		if err := n.tick(ctx); err != nil && ctx.Err() == nil {
			n.log.ErrorContext(ctx, "notifications", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (n *Notifier) tick(ctx context.Context) error {
	// What can't be computed must not hold back the rest.
	queueErr := errors.Join(n.store.QueueAlarms(ctx), n.store.QueueMorning(ctx))
	due, err := n.store.DueNotifications(ctx)
	if err != nil {
		return errors.Join(queueErr, err)
	}
	errs := []error{queueErr}
	for _, d := range due {
		if len(d.Devices) == 0 {
			n.log.WarnContext(ctx, "notification not sent: no device has notifications on", "kind", d.Kind, "user", d.UserID)
			errs = append(errs, n.store.NotificationSent(ctx, d.Key))
			continue
		}
		msg := write(d, n.now())
		if n.deliver(ctx, d.Devices, msg, d.Expires.Sub(n.now())) > 0 {
			n.log.InfoContext(ctx, "notification sent", "kind", d.Kind, "devices", len(d.Devices))
			errs = append(errs, n.store.NotificationSent(ctx, d.Key))
		} else {
			errs = append(errs, n.store.NotificationFailed(ctx, d.Key))
		}
	}
	return errors.Join(errs...)
}

// deliver returns how many devices the push services accepted the message for.
func (n *Notifier) deliver(ctx context.Context, devices []store.PushSubscription, msg message, ttl time.Duration) int {
	msg.Title, msg.Body = shorten(msg.Title), shorten(msg.Body)
	payload, err := json.Marshal(msg)
	if err != nil {
		n.log.ErrorContext(ctx, "notification payload", "err", err)
		return 0
	}
	sent := 0
	for _, d := range devices {
		err := n.sender.Send(ctx, webpush.Subscription{Endpoint: d.Endpoint, P256dh: d.P256dh, Auth: d.Auth}, payload, max(ttl, time.Minute))
		switch {
		case err == nil:
			sent++
		case errors.Is(err, webpush.ErrGone), errors.Is(err, webpush.ErrInvalid):
			n.log.InfoContext(ctx, "forgetting a device that no longer takes notifications")
			if err := n.store.ForgetPushSubscription(ctx, d.Endpoint); err != nil {
				n.log.ErrorContext(ctx, "forget device", "err", err)
			}
		default:
			n.log.WarnContext(ctx, "notification not delivered", "err", err)
		}
	}
	return sent
}

// Test sends a notification to all of a user's devices at once and returns how many accepted it.
func (n *Notifier) Test(ctx context.Context, user string, locale *string) (int, error) {
	devices, err := n.store.PushSubscriptions(ctx, user)
	if err != nil {
		return 0, err
	}
	t := textsFor("en")
	if locale != nil {
		t = textsFor(*locale)
	}
	return n.deliver(ctx, devices, message{Title: t.testTitle, Body: t.testBody, URL: "/settings", Tag: "test"}, testTTL), nil
}

func shorten(v string) string {
	if utf8.RuneCountInString(v) <= maxText {
		return v
	}
	return string([]rune(v)[:maxText-1]) + "…"
}
