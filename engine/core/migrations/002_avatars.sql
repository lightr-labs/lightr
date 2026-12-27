-- +goose Up
ALTER TABLE orgs ADD COLUMN logo_url TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN avatar_url TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE orgs DROP COLUMN logo_url;
ALTER TABLE users DROP COLUMN avatar_url;
