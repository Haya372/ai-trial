-- name: InsertEmailNotification :exec
INSERT INTO email_notifications (
    id, user_id, recipient_email, kind, status, template_params, attempt_count, requested_at, next_attempt_at
) VALUES (
    sqlc.arg('id'), sqlc.arg('user_id'), sqlc.arg('recipient_email'), sqlc.arg('kind'), sqlc.arg('status'),
    sqlc.arg('template_params'), sqlc.arg('attempt_count'), sqlc.arg('requested_at'), sqlc.arg('next_attempt_at')
);

-- name: FindDueEmailNotificationForUpdate :one
SELECT *
FROM email_notifications
WHERE status = 'pending' AND next_attempt_at <= sqlc.arg('now')
ORDER BY next_attempt_at
LIMIT 1
FOR UPDATE SKIP LOCKED;

-- name: UpdateEmailNotificationClaim :execrows
UPDATE email_notifications
SET status = sqlc.arg('status'),
    attempt_count = sqlc.arg('attempt_count'),
    next_attempt_at = sqlc.narg('next_attempt_at'),
    last_failure_code = sqlc.narg('last_failure_code'),
    template_params = sqlc.arg('template_params')
WHERE id = sqlc.arg('id');

-- name: MarkEmailNotificationInvalidRecord :execrows
-- Run in the transaction where FindDueEmailNotificationForUpdate locked the
-- row. The status check keeps a broken caller from failing a finished row.
UPDATE email_notifications
SET status          = 'failed',
    next_attempt_at = NULL,
    last_failure_code = 'invalid_record',
    template_params = '{}'
WHERE id = sqlc.arg('id')
  AND status = 'pending';

-- Matching the claimed attempt count discards a result whose claim expired
-- and was taken over by another worker (SPEC-010).
-- name: UpdateEmailNotificationResult :execrows
UPDATE email_notifications
SET status = sqlc.arg('status'),
    next_attempt_at = sqlc.narg('next_attempt_at'),
    sent_at = sqlc.narg('sent_at'),
    last_failure_code = sqlc.narg('last_failure_code'),
    template_params = sqlc.arg('template_params')
WHERE id = sqlc.arg('id')
  AND status = 'pending'
  AND attempt_count = sqlc.arg('attempt_count');
