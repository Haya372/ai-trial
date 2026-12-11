-- Without the purpose column, the remaining rows are all used as login requests.
DELETE FROM sso_authorizations WHERE purpose <> 'login';

ALTER TABLE sso_authorizations
    DROP COLUMN user_id,
    DROP COLUMN purpose;
