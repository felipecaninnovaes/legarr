-- The one account, its sessions and the API key (ADR 0009). Times are Unix
-- nanoseconds.
CREATE TABLE account (
    id             INTEGER PRIMARY KEY CHECK (id = 1),
    username       TEXT    NOT NULL,
    password_hash  TEXT    NOT NULL
) STRICT;

-- token_hash is the SHA-256 of the token in the cookie.
CREATE TABLE sessions (
    token_hash  BLOB    PRIMARY KEY NOT NULL,
    last_used   INTEGER NOT NULL
) STRICT, WITHOUT ROWID;

-- Outlives the account: reset-auth keeps it.
CREATE TABLE api_key (
    id     INTEGER PRIMARY KEY CHECK (id = 1),
    value  TEXT    NOT NULL
) STRICT;
