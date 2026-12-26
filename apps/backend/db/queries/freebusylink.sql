-- name: InsertFreeBusyLink :one
-- created_at is passed explicitly: issuance validates against the use case's
-- now, and the list orders by the same value (SPEC-015).
INSERT INTO free_busy_links (
    id, user_id, token_hash, recipient_note, start_date, end_date,
    weekday_mask, start_minute, end_minute, timezone, expires_at, created_at
)
VALUES (
    sqlc.arg('id'),
    sqlc.arg('user_id'),
    sqlc.arg('token_hash'),
    sqlc.arg('recipient_note'),
    sqlc.arg('start_date'),
    sqlc.arg('end_date'),
    sqlc.arg('weekday_mask'),
    sqlc.arg('start_minute'),
    sqlc.arg('end_minute'),
    sqlc.arg('timezone'),
    sqlc.arg('expires_at'),
    sqlc.arg('created_at')
)
RETURNING *;

-- name: ListActiveFreeBusyLinksByUser :many
-- now comes from the application, not NOW(), so the list and viewing agree
-- on which links have expired (SPEC-015).
SELECT *
FROM free_busy_links
WHERE user_id = sqlc.arg('user_id')
  AND expires_at > sqlc.arg('now')
ORDER BY created_at DESC, id;

-- name: DeleteFreeBusyLinkByUser :execrows
DELETE FROM free_busy_links
WHERE id = sqlc.arg('id')
  AND user_id = sqlc.arg('user_id');

-- name: FindFreeBusyLinkByTokenHash :one
SELECT *
FROM free_busy_links
WHERE token_hash = $1;

-- name: ListBusyIntervalsByUser :many
-- The same calendar as ListEventsWithTagsByUserAndDateRange (own events,
-- including recurrence occurrences, plus subscribed events), but only the
-- times are read so nothing else about an event reaches the free/busy view
-- (SPEC-015, PRD-015 non-functional requirements).
SELECT e.start_at, e.end_at
FROM events e
WHERE e.user_id = sqlc.arg('user_id')
  AND e.end_at > sqlc.arg('from_at')
  AND e.start_at < sqlc.arg('to_at')

UNION ALL

SELECT e.start_at, e.end_at
FROM event_subscriptions es
JOIN events e ON e.id = es.event_id
WHERE es.user_id = sqlc.arg('user_id')
  AND e.end_at > sqlc.arg('from_at')
  AND e.start_at < sqlc.arg('to_at')

ORDER BY start_at, end_at;

-- name: FindFreeBusyLinkViewByTokenHash :one
-- users is joined only for the publisher's display name. A deleted
-- publisher's links are already gone by ON DELETE CASCADE, so the join never
-- hides a link.
SELECT sqlc.embed(fbl), u.display_name AS publisher_display_name
FROM free_busy_links fbl
JOIN users u ON u.id = fbl.user_id
WHERE fbl.token_hash = $1;
