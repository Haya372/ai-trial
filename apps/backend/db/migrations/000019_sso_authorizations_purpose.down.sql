-- Without this lock, a row inserted between the DELETE and the ALTER TABLE
-- would survive. DROP COLUMN user_id still locks users after it, in the
-- reverse order of deleting a user, so do not roll back while users are being
-- deleted. Locking users first instead deadlocks with signing in or with
-- inserting a reauth request, depending on the lock mode.
LOCK TABLE sso_authorizations IN ACCESS EXCLUSIVE MODE;

-- Without the purpose column, the remaining rows are all used as login requests.
DELETE FROM sso_authorizations WHERE purpose <> 'login';

ALTER TABLE sso_authorizations
    DROP COLUMN user_id,
    DROP COLUMN purpose;
