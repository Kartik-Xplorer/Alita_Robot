-- Global and per-group crew activity, game wins, and Harbour Rank tracking.
-- Supports individual global stats across all groups and per-group Crewboard rankings.

CREATE TABLE IF NOT EXISTS crew_global_stats (
    user_id BIGINT PRIMARY KEY,
    display_name TEXT NOT NULL DEFAULT '',
    username TEXT NOT NULL DEFAULT '',
    total_messages BIGINT NOT NULL DEFAULT 0,
    harbour_points BIGINT NOT NULL DEFAULT 0,
    letter_tide_wins INTEGER NOT NULL DEFAULT 0,
    sealword_wins INTEGER NOT NULL DEFAULT 0,
    fishrush_wins INTEGER NOT NULL DEFAULT 0,
    longest_word TEXT NOT NULL DEFAULT '',
    secrets_titles INTEGER NOT NULL DEFAULT 0,
    secrets_rare INTEGER NOT NULL DEFAULT 0,
    first_seen_at TIMESTAMP WITH TIME ZONE DEFAULT NOW(),
    last_seen_at TIMESTAMP WITH TIME ZONE DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS crew_chat_stats (
    chat_id BIGINT NOT NULL,
    user_id BIGINT NOT NULL,
    messages BIGINT NOT NULL DEFAULT 0,
    harbour_points BIGINT NOT NULL DEFAULT 0,
    game_wins INTEGER NOT NULL DEFAULT 0,
    first_seen_at TIMESTAMP WITH TIME ZONE DEFAULT NOW(),
    last_seen_at TIMESTAMP WITH TIME ZONE DEFAULT NOW(),
    PRIMARY KEY (chat_id, user_id)
);

CREATE INDEX IF NOT EXISTS idx_crew_chat_stats_leaderboard
    ON crew_chat_stats (chat_id, harbour_points DESC, messages DESC);

CREATE INDEX IF NOT EXISTS idx_crew_chat_stats_user
    ON crew_chat_stats (user_id);
