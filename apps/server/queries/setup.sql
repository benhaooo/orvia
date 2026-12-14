-- name: SetupLock :exec
select pg_advisory_xact_lock(hashtext('orvia:setup'));
