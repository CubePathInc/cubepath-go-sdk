# Changelog

## Unreleased

- Notification channel types PagerDuty, Squadcast, Better Stack, signed webhook, Teams and Telegram: constants `NotificationChannelPagerDuty`, `NotificationChannelSquadcast`, `NotificationChannelBetterStack`, `NotificationChannelSignedWebhook`, `NotificationChannelTeams` and `NotificationChannelTelegram`, and the group constants `NotificationChannelGroup*`.
- `CloudAlerts.ListNotificationChannelTypes` (`GET /triggers/notificators/types`) returns the types and the settings of each one.
- `CloudAlerts.RotateNotificationChannelSecret` creates a new signing secret for a signed webhook channel; the previous one stays valid for 24 hours.
- `NotificationChannel` has `SigningSecret` (only on creation of a signed webhook) and `Warnings`. The secret settings in `Config` come back masked for every type, Slack and Discord included.
- `CloudAlertService` has two new methods, so a type that implements the interface must add them.
- `NotificationChannelType` follows what `GET /triggers/notificators/types` serves; the `NeedsPlan` field it declared is removed because the API never sends it. `NotificationChannelSecretRotation` keeps only `id`, `type`, `config` and `signing_secret` of the rotate-secret answer.
