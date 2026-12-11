-- Without this lock, a row inserted between the DELETE and the ALTER TABLE
-- would survive.
LOCK TABLE sso_authorizations IN ACCESS EXCLUSIVE MODE;

-- Without the purpose column, the remaining rows are all used as login requests.
DELETE FROM sso_authorizations WHERE purpose <> 'login';

ALTER TABLE sso_authorizations
    DROP COLUMN user_id,
    DROP COLUMN purpose;
