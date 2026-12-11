-- Deleting a user locks users and then, through the cascade,
-- sso_authorizations, the order in which dropping user_id locks them. Locking
-- users first stops deletions without blocking reads or the foreign key check
-- of an INSERT that already holds sso_authorizations.
LOCK TABLE users IN SHARE ROW EXCLUSIVE MODE;
-- Without this lock, a row inserted between the DELETE and the ALTER TABLE
-- would survive.
LOCK TABLE sso_authorizations IN ACCESS EXCLUSIVE MODE;

-- Without the purpose column, the remaining rows are all used as login requests.
DELETE FROM sso_authorizations WHERE purpose <> 'login';

ALTER TABLE sso_authorizations
    DROP COLUMN user_id,
    DROP COLUMN purpose;
