-- name: InsertRecurringSeries :exec
INSERT INTO recurring_event_series (
    id, user_id, pattern_type, monthly_nth, end_type, end_until_date, end_count, timezone
)
VALUES (
    sqlc.arg('id'),
    sqlc.arg('user_id'),
    sqlc.arg('pattern_type'),
    sqlc.arg('monthly_nth'),
    sqlc.arg('end_type'),
    sqlc.arg('end_until_date'),
    sqlc.arg('end_count'),
    sqlc.arg('timezone')
);

-- name: FindRecurringSeriesWithExceptionsByID :many
-- One row per excluded date (or one row with a NULL date when there are
-- none). Reading the series and its excluded dates in one statement gives
-- them the same snapshot, so a concurrent change cannot be seen half applied.
SELECT s.id, s.user_id, s.pattern_type, s.monthly_nth, s.end_type, s.end_until_date,
       s.end_count, s.timezone, x.excluded_date
FROM recurring_event_series s
LEFT JOIN recurring_series_exceptions x ON x.series_id = s.id
WHERE s.id = $1
ORDER BY x.excluded_date;

-- name: FindRecurringSeriesByIDForUpdate :one
SELECT id, user_id, pattern_type, monthly_nth, end_type, end_until_date, end_count, timezone
FROM recurring_event_series
WHERE id = $1
FOR UPDATE;

-- name: ListRecurringSeriesExceptions :many
SELECT excluded_date
FROM recurring_series_exceptions
WHERE series_id = $1
ORDER BY excluded_date;

-- name: UpdateRecurringSeries :exec
UPDATE recurring_event_series
SET pattern_type = sqlc.arg('pattern_type'),
    monthly_nth = sqlc.arg('monthly_nth'),
    end_type = sqlc.arg('end_type'),
    end_until_date = sqlc.arg('end_until_date'),
    end_count = sqlc.arg('end_count'),
    timezone = sqlc.arg('timezone')
WHERE id = sqlc.arg('id');

-- name: DeleteRecurringSeriesExceptionsNotIn :exec
-- Deletes only the dates no longer excluded, so the rows of the kept dates
-- keep their created_at (when each date was excluded).
DELETE FROM recurring_series_exceptions
WHERE series_id = sqlc.arg('series_id')
  AND NOT (excluded_date = ANY(sqlc.arg('kept_dates')::date[]));

-- name: InsertRecurringSeriesExceptions :exec
-- ON CONFLICT skips the dates already stored, leaving their created_at as is.
INSERT INTO recurring_series_exceptions (series_id, excluded_date)
SELECT sqlc.arg('series_id'), d
FROM unnest(sqlc.arg('excluded_dates')::date[]) AS d
ON CONFLICT (series_id, excluded_date) DO NOTHING;

-- name: DeleteRecurringSeries :exec
DELETE FROM recurring_event_series
WHERE id = $1;

-- name: ListOccurrencesWithTagsBySeriesID :many
-- One row per tag (or one row with NULL tag columns for an untagged event).
-- id breaks ties between occurrences that start at the same time, so each
-- event's rows stay together.
SELECT e.id, e.user_id, e.title, e.description, e.start_at, e.end_at, e.location, e.url,
       e.series_id, e.created_at, e.updated_at, et.tag_id, et.position
FROM events e
LEFT JOIN event_tags et ON et.event_id = e.id
WHERE e.series_id = $1
ORDER BY e.start_at, e.id, et.position;

-- name: ListOccurrencesWithTagsBySeriesIDForUpdate :many
-- OF e locks only the events: FOR UPDATE cannot lock the nullable side of an
-- outer join, and the event row lock already blocks a delete of its tags.
SELECT e.id, e.user_id, e.title, e.description, e.start_at, e.end_at, e.location, e.url,
       e.series_id, e.created_at, e.updated_at, et.tag_id, et.position
FROM events e
LEFT JOIN event_tags et ON et.event_id = e.id
WHERE e.series_id = $1
ORDER BY e.start_at, e.id, et.position
FOR UPDATE OF e;

-- name: CountOccurrencesBySeriesID :one
SELECT COUNT(*)
FROM events
WHERE series_id = $1;

-- name: InsertOccurrences :copyfrom
INSERT INTO events (id, user_id, title, description, start_at, end_at, location, url, series_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: InsertOccurrenceTags :copyfrom
INSERT INTO event_tags (event_id, tag_id, position)
VALUES ($1, $2, $3);

-- name: DeleteOccurrencesFromBySeriesID :exec
DELETE FROM events
WHERE series_id = sqlc.arg('series_id')
  AND start_at >= sqlc.arg('from_at');

-- name: DeleteOccurrencesBySeriesID :exec
DELETE FROM events
WHERE series_id = $1;

-- name: UpdateOccurrences :exec
-- Updates every occurrence in one statement: updating them one by one would
-- take a round trip per occurrence, up to about 730. Empty strings become
-- NULL like the single-event writes, since a text[] cannot carry NULLs.
UPDATE events AS e
SET title = v.title,
    description = NULLIF(v.description, ''),
    start_at = v.start_at,
    end_at = v.end_at,
    location = NULLIF(v.location, ''),
    url = NULLIF(v.url, ''),
    series_id = v.series_id,
    updated_at = NOW()
FROM (
    -- Parallel unnest calls in one SELECT zip the arrays row by row; sqlc
    -- cannot type the multi-argument form unnest(a, b, ...).
    SELECT unnest(sqlc.arg('ids')::uuid[]) AS id,
           unnest(sqlc.arg('titles')::text[]) AS title,
           unnest(sqlc.arg('descriptions')::text[]) AS description,
           unnest(sqlc.arg('start_ats')::timestamptz[]) AS start_at,
           unnest(sqlc.arg('end_ats')::timestamptz[]) AS end_at,
           unnest(sqlc.arg('locations')::text[]) AS location,
           unnest(sqlc.arg('urls')::text[]) AS url,
           unnest(sqlc.arg('series_ids')::uuid[]) AS series_id
) AS v
WHERE e.id = v.id;

-- name: DeleteEventTagsByEventIDs :exec
DELETE FROM event_tags
WHERE event_id = ANY(sqlc.arg('event_ids')::uuid[]);
