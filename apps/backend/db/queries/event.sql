-- name: ListEventsWithTagsByUserAndDateRange :many
-- Unions the user's own events (with tag joins) with subscribed events
-- (SPEC-004). Tags are LEFT JOINed so untagged events produce one NULL-tag
-- row; the Go side aggregates rows into EventReadModel per event (ADR-022).
-- The subscribed side sends NULL series columns so the owner's series is
-- never exposed to subscribers (SPEC-009).
-- UNION ALL is safe because a user can never subscribe to their own event.
SELECT e.id, e.user_id, e.title, e.description, e.start_at, e.end_at, e.location, e.url,
       e.created_at, e.updated_at,
       FALSE AS is_subscribed, NULL::uuid AS subscription_id,
       rs.id AS series_id, rs.pattern_type AS series_pattern_type, rs.monthly_nth AS series_monthly_nth,
       rs.end_type AS series_end_type, rs.end_until_date AS series_end_until_date,
       rs.end_count AS series_end_count, rs.timezone AS series_timezone,
       et.tag_id, et.position, t.name AS tag_name, t.color AS tag_color
FROM events e
LEFT JOIN recurring_event_series rs ON rs.id = e.series_id
LEFT JOIN event_tags et ON et.event_id = e.id
LEFT JOIN tags t ON t.id = et.tag_id
WHERE e.user_id = sqlc.arg('user_id')
  AND e.end_at > sqlc.arg('start_date')
  AND e.start_at < sqlc.arg('end_date')

UNION ALL

SELECT e.id, e.user_id, e.title, e.description, e.start_at, e.end_at, e.location, e.url,
       e.created_at, e.updated_at,
       TRUE AS is_subscribed, es.id AS subscription_id,
       NULL::uuid, NULL::varchar, NULL::varchar, NULL::varchar, NULL::date, NULL::smallint, NULL::text,
       NULL::uuid, NULL::smallint, NULL::text, NULL::text
FROM event_subscriptions es
JOIN events e ON e.id = es.event_id
WHERE es.user_id = sqlc.arg('user_id')
  AND e.end_at > sqlc.arg('start_date')
  AND e.start_at < sqlc.arg('end_date')

ORDER BY start_at, subscription_id NULLS FIRST, position NULLS FIRST;

-- name: ListEventsWithTagsByUserAndDateRangeFilteredByTag :many
-- Returns only events owned by the user that carry a specific tag, together
-- with ALL their tags (not just the filter tag). Subscribed events are
-- excluded (SPEC-008: tagId filter applies to own events only).
SELECT e.id, e.user_id, e.title, e.description, e.start_at, e.end_at, e.location, e.url,
       e.created_at, e.updated_at,
       FALSE AS is_subscribed, NULL::uuid AS subscription_id,
       rs.id AS series_id, rs.pattern_type AS series_pattern_type, rs.monthly_nth AS series_monthly_nth,
       rs.end_type AS series_end_type, rs.end_until_date AS series_end_until_date,
       rs.end_count AS series_end_count, rs.timezone AS series_timezone,
       et.tag_id, et.position, t.name AS tag_name, t.color AS tag_color
FROM events e
LEFT JOIN recurring_event_series rs ON rs.id = e.series_id
JOIN event_tags et_filter ON et_filter.event_id = e.id
                         AND et_filter.tag_id = sqlc.arg('tag_id')
LEFT JOIN event_tags et ON et.event_id = e.id
LEFT JOIN tags t ON t.id = et.tag_id
WHERE e.user_id = sqlc.arg('user_id')
  AND e.end_at > sqlc.arg('start_date')
  AND e.start_at < sqlc.arg('end_date')
ORDER BY e.start_at, et.position;

-- name: SearchEventsWithTagsByUser :many
-- SPEC-013 keyword search over the user's calendar. Own events match by title
-- or tag name; subscribed events by title only, since subscribers cannot see
-- the owner's tags (SPEC-008). Own series collapse to one representative
-- occurrence: the earliest matching one from today_start_at, else the latest
-- matching one. Subscribed occurrences are never collapsed because
-- subscriptions are per occurrence (SPEC-009).
-- The limit is applied in the page CTE, before joining tags, so it counts
-- events rather than tag rows. Callers pass their limit + 1 to detect hasMore.
-- ESCAPE '\' states the escape character escapeLikePattern uses on the
-- keyword, so the pairing is visible here rather than implied by the default.
WITH matched_own AS (
    SELECT e.id, e.series_id, e.start_at
    FROM events e
    WHERE e.user_id = sqlc.arg('user_id')
      AND e.title ILIKE sqlc.arg('pattern')::text ESCAPE '\'
    UNION
    SELECT e.id, e.series_id, e.start_at
    FROM tags t
    JOIN event_tags et ON et.tag_id = t.id
    JOIN events e ON e.id = et.event_id
    WHERE t.user_id = sqlc.arg('user_id')
      AND t.name ILIKE sqlc.arg('pattern')::text ESCAPE '\'
      AND e.user_id = sqlc.arg('user_id')
),
ranked_own AS (
    SELECT id, series_id,
           ROW_NUMBER() OVER (
               PARTITION BY series_id
               ORDER BY start_at < sqlc.arg('today_start_at')::timestamptz,
                        CASE WHEN start_at >= sqlc.arg('today_start_at')::timestamptz THEN start_at END,
                        start_at DESC,
                        id
           ) AS rn
    FROM matched_own
),
candidates AS (
    SELECT id, NULL::uuid AS subscription_id
    FROM ranked_own
    WHERE series_id IS NULL OR rn = 1
    -- SubscribeToShare rejects subscribing to one's own event (no DB
    -- constraint), so no event appears in both branches.
    UNION ALL
    SELECT e.id, es.id
    FROM event_subscriptions es
    JOIN events e ON e.id = es.event_id
    WHERE es.user_id = sqlc.arg('user_id')
      AND e.title ILIKE sqlc.arg('pattern')::text ESCAPE '\'
),
-- ord fixes the SPEC-013 order once, so the LIMIT and the final ORDER BY
-- cannot drift apart.
ordered AS (
    SELECT c.id, c.subscription_id,
           ROW_NUMBER() OVER (
               ORDER BY e.start_at < sqlc.arg('today_start_at')::timestamptz,
                        CASE WHEN e.start_at >= sqlc.arg('today_start_at')::timestamptz THEN e.start_at END,
                        e.start_at DESC,
                        e.title,
                        e.id
           ) AS ord
    FROM candidates c
    JOIN events e ON e.id = c.id
),
page AS (
    SELECT id, subscription_id, ord
    FROM ordered
    ORDER BY ord
    LIMIT sqlc.arg('row_limit')::int
)
SELECT e.id, e.user_id, e.title, e.description, e.start_at, e.end_at, e.location, e.url,
       (p.subscription_id IS NOT NULL)::boolean AS is_subscribed, p.subscription_id,
       rs.id AS series_id, rs.pattern_type AS series_pattern_type, rs.monthly_nth AS series_monthly_nth,
       rs.end_type AS series_end_type, rs.end_until_date AS series_end_until_date,
       rs.end_count AS series_end_count, rs.timezone AS series_timezone,
       et.tag_id, t.name AS tag_name, t.color AS tag_color
FROM page p
JOIN events e ON e.id = p.id
-- The owner's series and tags are never exposed to subscribers (SPEC-008/009).
LEFT JOIN recurring_event_series rs ON rs.id = e.series_id AND p.subscription_id IS NULL
LEFT JOIN event_tags et ON et.event_id = e.id AND p.subscription_id IS NULL
LEFT JOIN tags t ON t.id = et.tag_id
ORDER BY p.ord, et.position NULLS FIRST;

-- name: InsertEvent :one
INSERT INTO events (id, user_id, title, description, start_at, end_at, location, url, series_id)
VALUES (
    sqlc.arg('id'),
    sqlc.arg('user_id'),
    sqlc.arg('title'),
    sqlc.arg('description'),
    sqlc.arg('start_at'),
    sqlc.arg('end_at'),
    sqlc.arg('location'),
    sqlc.arg('url'),
    sqlc.arg('series_id')
)
RETURNING id, user_id, title, description, start_at, end_at, location, url, series_id, created_at, updated_at;

-- name: FindEventWithTagsByID :many
-- One row per tag (or one row with NULL tag columns when the event has
-- none). Reading the event and its tags in one statement gives them the same
-- snapshot, so a concurrent edit cannot be seen half applied.
SELECT e.id, e.user_id, e.title, e.description, e.start_at, e.end_at, e.location, e.url,
       e.series_id, e.created_at, e.updated_at, et.tag_id, et.position
FROM events e
LEFT JOIN event_tags et ON et.event_id = e.id
WHERE e.id = $1
ORDER BY et.position;

-- name: FindEventReadModelByID :one
-- Read-side counterpart of FindEventWithTagsByID (ADR-022 logical CQRS): same table,
-- kept as its own query so the read path can diverge independently later.
SELECT id, user_id, title, description, start_at, end_at, location, url, created_at, updated_at
FROM events
WHERE id = $1
LIMIT 1;

-- name: UpdateEvent :one
UPDATE events
SET title = $2,
    description = $3,
    start_at = $4,
    end_at = $5,
    location = $6,
    url = $7,
    series_id = $8,
    updated_at = NOW()
WHERE id = $1
RETURNING id, user_id, title, description, start_at, end_at, location, url, series_id, created_at, updated_at;

-- name: DeleteEvent :exec
DELETE FROM events
WHERE id = $1;

-- name: ListEventTagsByEventID :many
SELECT tag_id, position
FROM event_tags
WHERE event_id = $1
ORDER BY position;

-- name: InsertEventTag :exec
INSERT INTO event_tags (event_id, tag_id, position)
VALUES ($1, $2, $3);

-- name: DeleteEventTagsByEventID :exec
DELETE FROM event_tags
WHERE event_id = $1;

-- name: FindEventByIDForUpdate :one
SELECT id, user_id, title, description, start_at, end_at, location, url, series_id, created_at, updated_at
FROM events
WHERE id = $1
FOR UPDATE;
