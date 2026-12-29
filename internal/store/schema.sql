CREATE TABLE IF NOT EXISTS schema_migrations (
    version    INTEGER PRIMARY KEY,
    applied_at TEXT NOT NULL
);

-- One row per command run that touched the outside world, so `status` can say
-- when find last ran and how it went.
CREATE TABLE IF NOT EXISTS runs (
    id         INTEGER PRIMARY KEY,
    kind       TEXT NOT NULL,
    started_at TEXT NOT NULL,
    ended_at   TEXT,
    args       TEXT NOT NULL DEFAULT '',
    counts     TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS ix_runs_kind ON runs(kind, id DESC);

-- One row per Google Maps listing. Deduplicated on the place id, which the
-- scraper returns for nearly every listing, with the data id and CID as the
-- fallbacks for the rest.
CREATE TABLE IF NOT EXISTS businesses (
    id           INTEGER PRIMARY KEY,
    place_id     TEXT,
    data_id      TEXT,
    cid          TEXT,
    name         TEXT NOT NULL,
    category     TEXT NOT NULL DEFAULT '',
    area         TEXT NOT NULL DEFAULT '',
    address      TEXT NOT NULL DEFAULT '',
    phone        TEXT NOT NULL DEFAULT '',
    website      TEXT NOT NULL DEFAULT '',
    website_host TEXT NOT NULL DEFAULT '',
    rating       REAL,
    review_count INTEGER,
    latitude     REAL,
    longitude    REAL,
    run_id       INTEGER REFERENCES runs(id),
    created_at   TEXT NOT NULL,
    updated_at   TEXT NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS ux_businesses_place_id ON businesses(place_id) WHERE place_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS ix_businesses_website_host ON businesses(website_host);
CREATE INDEX IF NOT EXISTS ix_businesses_name_host ON businesses(name, website_host);

-- One row per business Vishal might email. The state column is the queue.
CREATE TABLE IF NOT EXISTS prospects (
    id          INTEGER PRIMARY KEY,
    business_id INTEGER NOT NULL UNIQUE REFERENCES businesses(id) ON DELETE CASCADE,
    state       TEXT NOT NULL DEFAULT 'new',
    note        TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS ix_prospects_state ON prospects(state, id);

-- Every address found or generated for a prospect, with what verification
-- concluded. is_primary marks the one that will be written to.
CREATE TABLE IF NOT EXISTS contacts (
    id           INTEGER PRIMARY KEY,
    prospect_id  INTEGER NOT NULL REFERENCES prospects(id) ON DELETE CASCADE,
    email        TEXT NOT NULL,
    source       TEXT NOT NULL,
    pattern      TEXT NOT NULL DEFAULT '',
    page_url     TEXT NOT NULL DEFAULT '',
    is_primary   INTEGER NOT NULL DEFAULT 0,
    verification TEXT NOT NULL DEFAULT 'unverified',
    verify_note  TEXT NOT NULL DEFAULT '',
    mx_host      TEXT NOT NULL DEFAULT '',
    verified_at  TEXT,
    created_at   TEXT NOT NULL,
    UNIQUE(prospect_id, email)
);
CREATE INDEX IF NOT EXISTS ix_contacts_email ON contacts(email);
CREATE INDEX IF NOT EXISTS ix_contacts_prospect ON contacts(prospect_id, is_primary DESC);
CREATE INDEX IF NOT EXISTS ix_contacts_verification ON contacts(verification, id);

-- The AI-visibility finding for one business. One row per prospect, because
-- the draft is built from exactly this and a second finding would make the
-- email vague.
CREATE TABLE IF NOT EXISTS evidence (
    id          INTEGER PRIMARY KEY,
    prospect_id INTEGER NOT NULL UNIQUE REFERENCES prospects(id) ON DELETE CASCADE,
    query       TEXT NOT NULL,
    assistants  TEXT NOT NULL,
    seen        INTEGER NOT NULL,
    rivals      TEXT NOT NULL DEFAULT '',
    page_url    TEXT NOT NULL DEFAULT '',
    why         TEXT NOT NULL DEFAULT '',
    captured_at TEXT NOT NULL
);

-- Every assembled draft, including the revisions made in the editor.
CREATE TABLE IF NOT EXISTS drafts (
    id          INTEGER PRIMARY KEY,
    prospect_id INTEGER NOT NULL REFERENCES prospects(id) ON DELETE CASCADE,
    contact_id  INTEGER NOT NULL REFERENCES contacts(id),
    revision    INTEGER NOT NULL DEFAULT 1,
    subject     TEXT NOT NULL,
    body        TEXT NOT NULL,
    state       TEXT NOT NULL DEFAULT 'pending',
    created_at  TEXT NOT NULL,
    edited_at   TEXT,
    decided_at  TEXT
);
CREATE INDEX IF NOT EXISTS ix_drafts_state ON drafts(state, id);
CREATE INDEX IF NOT EXISTS ix_drafts_prospect ON drafts(prospect_id, revision DESC);

-- One row per message that actually left. sent_on is the local date, which is
-- what both caps count, and recipient_domain is stored rather than parsed at
-- query time so the per-domain cap is one index lookup.
CREATE TABLE IF NOT EXISTS sends (
    id               INTEGER PRIMARY KEY,
    prospect_id      INTEGER NOT NULL REFERENCES prospects(id),
    contact_id       INTEGER NOT NULL REFERENCES contacts(id),
    draft_id         INTEGER NOT NULL REFERENCES drafts(id),
    message_id       TEXT NOT NULL UNIQUE,
    from_address     TEXT NOT NULL,
    to_address       TEXT NOT NULL,
    recipient_domain TEXT NOT NULL,
    sent_on          TEXT NOT NULL,
    sent_at          TEXT NOT NULL,
    smtp_response    TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS ix_sends_sent_on ON sends(sent_on);
CREATE INDEX IF NOT EXISTS ix_sends_domain_day ON sends(recipient_domain, sent_on);
CREATE INDEX IF NOT EXISTS ix_sends_to ON sends(to_address);
CREATE INDEX IF NOT EXISTS ix_sends_prospect ON sends(prospect_id);

-- Every attempt, including the ones a guard refused, so the caps can be
-- audited after the fact and a refusal is never invisible.
CREATE TABLE IF NOT EXISTS send_attempts (
    id          INTEGER PRIMARY KEY,
    prospect_id INTEGER NOT NULL,
    contact_id  INTEGER,
    at          TEXT NOT NULL,
    mode        TEXT NOT NULL,
    outcome     TEXT NOT NULL,
    detail      TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS ix_attempts_at ON send_attempts(at);

-- Replies and unsubscribe requests found by track. A reply stops the sequence.
CREATE TABLE IF NOT EXISTS replies (
    id           INTEGER PRIMARY KEY,
    prospect_id  INTEGER NOT NULL REFERENCES prospects(id),
    send_id      INTEGER REFERENCES sends(id),
    message_id   TEXT NOT NULL UNIQUE,
    in_reply_to  TEXT NOT NULL DEFAULT '',
    from_address TEXT NOT NULL,
    subject      TEXT NOT NULL DEFAULT '',
    received_at  TEXT NOT NULL,
    snippet      TEXT NOT NULL DEFAULT '',
    is_auto      INTEGER NOT NULL DEFAULT 0,
    kind         TEXT NOT NULL DEFAULT 'reply'
);
CREATE INDEX IF NOT EXISTS ix_replies_prospect ON replies(prospect_id);
CREATE INDEX IF NOT EXISTS ix_replies_from ON replies(from_address);

-- The suppression list. It has no delete path in the binary, and these
-- triggers make that true at the database level as well.
CREATE TABLE IF NOT EXISTS suppressions (
    id         INTEGER PRIMARY KEY,
    email      TEXT NOT NULL UNIQUE,
    reason     TEXT NOT NULL,
    note       TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);
CREATE TRIGGER IF NOT EXISTS suppressions_no_delete
BEFORE DELETE ON suppressions
BEGIN
    SELECT RAISE(ABORT, 'the suppression list cannot be cleared');
END;
CREATE TRIGGER IF NOT EXISTS suppressions_no_email_change
BEFORE UPDATE OF email ON suppressions
BEGIN
    SELECT RAISE(ABORT, 'a suppression row cannot be rewritten');
END;
