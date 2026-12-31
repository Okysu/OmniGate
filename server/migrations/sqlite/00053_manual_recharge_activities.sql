-- +goose Up
-- Manual recharges recorded so far were rewarded by hand: they count towards
-- activity progress, but the tiers they reached by this moment are settled.
ALTER TABLE membership_entries ADD COLUMN settled_at TEXT;
UPDATE membership_entries SET settled_at = strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now');

-- +goose Down
ALTER TABLE membership_entries DROP COLUMN settled_at;
