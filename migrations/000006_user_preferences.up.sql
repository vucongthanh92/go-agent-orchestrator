BEGIN;
CREATE TABLE user_preferences(
    user_id uuid PRIMARY KEY REFERENCES users(id),
    notifications boolean NOT NULL DEFAULT true
);
COMMIT;
