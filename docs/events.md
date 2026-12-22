# Lifecycle events

After recording a delivery, the dispatcher emits `newsletter.delivery.sent`,
`newsletter.delivery.failed` or `newsletter.delivery.unknown` with campaign
and delivery IDs. Unknown means a delivery may have succeeded. Check before
resending. Campaign and consent events remain available. Recipients and
email bodies are excluded from delivery events.
