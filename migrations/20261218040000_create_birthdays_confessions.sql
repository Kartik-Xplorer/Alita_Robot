-- Anonymous confessions settings & user birthdays.
CREATE TABLE IF NOT EXISTS confess_settings (
    chat_id BIGINT PRIMARY KEY,
    enabled BOOLEAN NOT NULL DEFAULT FALSE,
    counter INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS user_birthdays (
    user_id BIGINT NOT NULL,
    chat_id BIGINT NOT NULL,
    display_name VARCHAR(255) NOT NULL DEFAULT '',
    birth_day INTEGER NOT NULL,
    birth_month INTEGER NOT NULL,
    last_celebrated_year INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (user_id, chat_id)
);

CREATE INDEX IF NOT EXISTS idx_user_birthdays_day_month ON user_birthdays (birth_month, birth_day);
