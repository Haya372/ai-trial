-- Without this lock, a row inserted between the DELETE and the ALTER TABLE
-- would survive. Dropping user_id also locks users, which is locked first here
-- because deleting a user locks the two in that order.
LOCK TABLE users, sso_authorizations IN ACCESS EXCLUSIVE MODE;

-- Without the purpose column, the remaining rows are all used as login requests.
DELETE FROM sso_authorizations WHERE purpose <> 'login';

ALTER TABLE sso_authorizations
    DROP COLUMN user_id,
    DROP COLUMN purpose;
