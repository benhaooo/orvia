-- +goose Up
-- 由 SECRET_KEY 算出的校验值，不能反推出密钥；首次启动时写入，之后启动时用它发现换错的密钥。
alter table deployment add column secret_key_check text;
