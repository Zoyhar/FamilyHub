package api

import (
	"context"

	"github.com/Zoyhar/FamilyHub/server/internal/places"
	"github.com/Zoyhar/FamilyHub/server/internal/store"
	"github.com/Zoyhar/FamilyHub/server/internal/webpush"
)

// Notifier is what the push endpoints need from the notification service.
type Notifier interface {
	PublicKey() string
	Test(ctx context.Context, user string, locale *string) (int, error)
}

func toNotificationSettings(n store.NotificationSettings) NotificationSettings {
	return NotificationSettings{Added: n.Added, Changed: n.Changed, Todos: n.Todos, Birthdays: n.Birthdays,
		BirthdayDaysBefore: n.BirthdayDays, MorningAt: n.Morning, QuietFrom: nullableString(n.QuietFrom), QuietTo: nullableString(n.QuietTo)}
}

func (s *Server) GetNotificationSettings(ctx context.Context, _ GetNotificationSettingsRequestObject) (GetNotificationSettingsResponseObject, error) {
	uid, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	n, err := s.store.NotificationSettings(ctx, uid)
	if err != nil {
		return nil, err
	}
	return GetNotificationSettings200JSONResponse(toNotificationSettings(n)), nil
}

func (s *Server) UpdateNotificationSettings(ctx context.Context, req UpdateNotificationSettingsRequestObject) (UpdateNotificationSettingsResponseObject, error) {
	uid, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	in := store.NotificationSettings{Added: req.Body.Added, Changed: req.Body.Changed, Todos: req.Body.Todos,
		Birthdays: req.Body.Birthdays, BirthdayDays: req.Body.BirthdayDaysBefore, Morning: req.Body.MorningAt}
	in.QuietFrom, _ = fromNullable(req.Body.QuietFrom)
	in.QuietTo, _ = fromNullable(req.Body.QuietTo)
	n, err := s.store.UpdateNotificationSettings(ctx, uid, in)
	if err != nil {
		return nil, err
	}
	return UpdateNotificationSettings200JSONResponse(toNotificationSettings(n)), nil
}

func (s *Server) GetPushKey(context.Context, GetPushKeyRequestObject) (GetPushKeyResponseObject, error) {
	return GetPushKey200JSONResponse{PublicKey: s.notifier.PublicKey()}, nil
}

func (s *Server) SavePushSubscription(ctx context.Context, req SavePushSubscriptionRequestObject) (SavePushSubscriptionResponseObject, error) {
	uid, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	b := req.Body
	if err := (webpush.Subscription{Endpoint: b.Endpoint, P256dh: b.P256dh, Auth: b.Auth}).Validate(); err != nil {
		return nil, &store.InvalidError{Message: err.Error()}
	}
	if err := s.store.SavePushSubscription(ctx, uid, store.PushSubscription{Endpoint: b.Endpoint, P256dh: b.P256dh, Auth: b.Auth}, b.TimeZone); err != nil {
		return nil, err
	}
	return SavePushSubscription204Response{}, nil
}

func (s *Server) RemovePushSubscription(ctx context.Context, req RemovePushSubscriptionRequestObject) (RemovePushSubscriptionResponseObject, error) {
	uid, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.store.RemovePushSubscription(ctx, uid, req.Body.Endpoint); err != nil {
		return nil, err
	}
	return RemovePushSubscription204Response{}, nil
}

func (s *Server) TestPush(ctx context.Context, _ TestPushRequestObject) (TestPushResponseObject, error) {
	u, ok := UserFrom(ctx)
	if !ok {
		return nil, ErrUnauthenticated
	}
	if !s.testLimit.Allow(u.ID) {
		return nil, places.ErrRateLimited
	}
	devices, err := s.notifier.Test(ctx, u.ID, u.Locale)
	if err != nil {
		return nil, err
	}
	return TestPush200JSONResponse{Devices: devices}, nil
}
