-- name: SetupLock :exec
select pg_advisory_xact_lock(hashtext('orvia:setup'));

-- name: SecretKeyCheck :one
-- 首次启动时记下校验值；已经记过时返回原来的值，由调用方比较。
update deployment set secret_key_check = coalesce(secret_key_check, @value::text) returning secret_key_check::text;
