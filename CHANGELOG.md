# Changelog

## 0.24.0 (2026-12-23)

Support for API tokens limited to projects. No existing method changes its signature.

- `IsForbidden(err)` and `APIError.IsForbidden()` for a 403 (with a limited token, every route of the organization answers 403).
- `VPS.Get` and `Projects.Get` return a 404 `*APIError` (so `IsNotFound` works) instead of a plain `fmt.Errorf` error. Their text is the same, plus a note when the token is limited.
- `Client.Limited()` is true once an answer carried the `X-CubePath-Limited` header, which the API sends on every answer to a token limited to projects. It never goes back to false.
- `Account.Me(ctx)` (`GET /account/me`, scope `account:read`) with `ProjectAccess`: mode, projects the token reaches and whether the token is limited.
- README: a "not found" can also mean "outside the projects of the token", and a create call without a project id gets `project.id_required`.

## 0.23.0 (2026-12-19)

- Notification channel types PagerDuty, Squadcast, signed webhook, Teams and Telegram: constants `NotificationChannelPagerDuty`, `NotificationChannelSquadcast`, `NotificationChannelSignedWebhook`, `NotificationChannelTeams` and `NotificationChannelTelegram`, and the group constants `NotificationChannelGroup*`.
- `CloudAlerts.ListNotificationChannelTypes` (`GET /triggers/notificators/types`) returns the types and the settings of each one.
- `CloudAlerts.RotateNotificationChannelSecret` creates a new signing secret for a signed webhook channel; the previous one stays valid for 24 hours.
- `NotificationChannel` has `SigningSecret` (only on creation of a signed webhook) and `Warnings`. The secret settings in `Config` come back masked for every type, Slack and Discord included.
- `CloudAlertService` has two new methods, so a type that implements the interface must add them.
- `NotificationChannelType` follows what `GET /triggers/notificators/types` serves; the `NeedsPlan` field it declared is removed because the API never sends it.
