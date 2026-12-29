PRAGMA journal_mode = WAL;
PRAGMA foreign_keys = ON;

CREATE TABLE IF NOT EXISTS schema_migrations (
    version    INTEGER PRIMARY KEY,
    applied_at TEXT NOT NULL
);

-- One row per command run that touched the outside world, so `status` can say
-- when find, track or clip last ran and how it went. Created before the tables
-- that reference it so the foreign key never points at a missing table.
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
-- One listing is one business, however many times it is scraped.
CREATE UNIQUE INDEX IF NOT EXISTS ux_businesses_place_id ON businesses(place_id) WHERE place_id IS NOT NULL;
-- enrich walks businesses by site, and the per-domain send cap reads the host.
CREATE INDEX IF NOT EXISTS ix_businesses_website_host ON businesses(website_host);
-- The last-resort dedupe key when a listing carries no place id.
CREATE INDEX IF NOT EXISTS ix_businesses_name_host ON businesses(name, website_host);

-- One row per business he might email. The state column is the queue.
CREATE TABLE IF NOT EXISTS prospects (
    id          INTEGER PRIMARY KEY,
    business_id INTEGER NOT NULL UNIQUE REFERENCES businesses(id) ON DELETE CASCADE,
    state       TEXT NOT NULL DEFAULT 'new',
    note        TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
);
-- Every stage claims work with "state = ? order by id limit ?", so state leads.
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
-- track matches a reply to a sender address with one lookup.
CREATE INDEX IF NOT EXISTS ix_contacts_email ON contacts(email);
-- review and send need the primary address of one prospect without scanning.
CREATE INDEX IF NOT EXISTS ix_contacts_prospect ON contacts(prospect_id, is_primary DESC);
-- verify claims unverified contacts oldest first.
CREATE INDEX IF NOT EXISTS ix_contacts_verification ON contacts(verification, id);

-- The AI-visibility finding for one business: what he asked, what the
-- assistants answered, and the two screenshots that prove it. One row per
-- prospect, because the draft and the clip are built from exactly this.
CREATE TABLE IF NOT EXISTS evidence (
    id            INTEGER PRIMARY KEY,
    prospect_id   INTEGER NOT NULL UNIQUE REFERENCES prospects(id) ON DELETE CASCADE,
    query         TEXT NOT NULL,
    assistants    TEXT NOT NULL,
    seen          INTEGER NOT NULL CHECK (seen IN (0, 1)),
    rivals        TEXT NOT NULL DEFAULT '',
    page_url      TEXT NOT NULL DEFAULT '',
    why           TEXT NOT NULL DEFAULT '',
    ai_shot_path  TEXT NOT NULL DEFAULT '',
    page_shot_path TEXT NOT NULL DEFAULT '',
    captured_at   TEXT NOT NULL
);

-- Every assembled draft, including the revisions made in the editor. mode and
-- grounding are stored so a draft can never be described later as something it
-- was not.
CREATE TABLE IF NOT EXISTS drafts (
    id          INTEGER PRIMARY KEY,
    prospect_id INTEGER NOT NULL REFERENCES prospects(id) ON DELETE CASCADE,
    contact_id  INTEGER NOT NULL REFERENCES contacts(id),
    revision    INTEGER NOT NULL DEFAULT 1,
    mode        TEXT NOT NULL CHECK (mode IN ('template', 'llm')),
    model       TEXT NOT NULL DEFAULT '',
    grounding   TEXT NOT NULL DEFAULT 'not_checked' CHECK (grounding IN ('pass', 'fail', 'not_checked')),
    ungrounded  TEXT NOT NULL DEFAULT '',
    words       INTEGER NOT NULL DEFAULT 0,
    subject     TEXT NOT NULL,
    body        TEXT NOT NULL,
    state       TEXT NOT NULL DEFAULT 'pending',
    created_at  TEXT NOT NULL,
    edited_at   TEXT,
    decided_at  TEXT
);
-- review claims pending drafts oldest first.
CREATE INDEX IF NOT EXISTS ix_drafts_state ON drafts(state, id);
-- review and write read the newest revision of one prospect.
CREATE INDEX IF NOT EXISTS ix_drafts_prospect ON drafts(prospect_id, revision DESC);

-- One row per render attempt. path is empty until the render succeeds, and
-- error holds ffmpeg's last line when it does not, so a failure is readable
-- afterwards without re-running anything.
CREATE TABLE IF NOT EXISTS clips (
    id             INTEGER PRIMARY KEY,
    prospect_id    INTEGER NOT NULL REFERENCES prospects(id) ON DELETE CASCADE,
    evidence_id    INTEGER NOT NULL REFERENCES evidence(id),
    mp4_path       TEXT NOT NULL DEFAULT '',
    gif_path       TEXT NOT NULL DEFAULT '',
    poster_path    TEXT NOT NULL DEFAULT '',
    mp4_url        TEXT NOT NULL DEFAULT '',
    gif_url        TEXT NOT NULL DEFAULT '',
    poster_url     TEXT NOT NULL DEFAULT '',
    gif_bytes      INTEGER NOT NULL DEFAULT 0,
    state          TEXT NOT NULL DEFAULT 'pending',
    duration_ms    INTEGER NOT NULL DEFAULT 25000,
    width          INTEGER NOT NULL DEFAULT 1080,
    height         INTEGER NOT NULL DEFAULT 1920,
    ffmpeg_version TEXT NOT NULL DEFAULT '',
    error          TEXT NOT NULL DEFAULT '',
    rendered_at    TEXT,
    created_at     TEXT NOT NULL
);
-- review shows the newest clip for one prospect.
CREATE INDEX IF NOT EXISTS ix_clips_prospect ON clips(prospect_id, id DESC);
-- status counts renders by outcome.
CREATE INDEX IF NOT EXISTS ix_clips_state ON clips(state, id);

-- One row per message that actually left. sent_on is the local date, which is
-- what both caps count. recipient_domain is the mailbox domain; site_host is
-- the business's website host, and cap_counted says whether this send counted
-- against the per-domain cap at all.
CREATE TABLE IF NOT EXISTS sends (
    id               INTEGER PRIMARY KEY,
    prospect_id      INTEGER NOT NULL REFERENCES prospects(id),
    contact_id       INTEGER NOT NULL REFERENCES contacts(id),
    draft_id         INTEGER NOT NULL REFERENCES drafts(id),
    message_id       TEXT NOT NULL UNIQUE,
    profile          TEXT NOT NULL,
    from_address     TEXT NOT NULL,
    reply_to         TEXT NOT NULL DEFAULT '',
    to_address       TEXT NOT NULL,
    recipient_domain TEXT NOT NULL,
    site_host        TEXT NOT NULL DEFAULT '',
    cap_counted      INTEGER NOT NULL DEFAULT 0,
    sent_on          TEXT NOT NULL,
    sent_at          TEXT NOT NULL,
    smtp_response    TEXT NOT NULL DEFAULT ''
);
-- The daily cap counts rows for one date, per profile.
CREATE INDEX IF NOT EXISTS ix_sends_profile_day ON sends(profile, sent_on);
CREATE INDEX IF NOT EXISTS ix_sends_sent_on ON sends(sent_on);
-- The per-domain cap counts rows for one website host on one date.
CREATE INDEX IF NOT EXISTS ix_sends_site_host_day ON sends(site_host, sent_on);
-- track falls back to matching a sender address.
CREATE INDEX IF NOT EXISTS ix_sends_to ON sends(to_address);
-- review and status read the history of one prospect.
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
CREATE INDEX IF NOT EXISTS ix_attempts_prospect ON send_attempts(prospect_id, id DESC);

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
