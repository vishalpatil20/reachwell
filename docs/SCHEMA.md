# Database Schema

Reachwell stores all pipeline state in one SQLite database configured with `WAL`, `busy_timeout(5000)`, and `foreign_keys(1)`. Timestamps are RFC3339 strings in the configured timezone, and calendar dates are `YYYY-MM-DD` strings computed in Go.

## Tables

- `schema_migrations`: tracks applied forward-only schema versions.
- `runs`: logs each external-facing command run (`find`, `enrich`, `verify`, `track`) with arguments and summary counts.
- `businesses`: stores Google Maps listings deduplicated by `place_id`, `data_id`, `cid`, or `(name, website_host)`.
- `prospects`: one-to-one queue entry for each business with a website; `state` drives the pipeline.
- `contacts`: stores discovered or pattern-generated email addresses per prospect along with verification results and `is_primary`.
- `evidence`: stores the single AI-visibility finding for a prospect that backs its draft.
- `drafts`: stores every generated and editor-revised draft for a prospect.
- `sends`: records every live message sent, including `message_id`, `recipient_domain`, and local `sent_on`.
- `send_attempts`: audit log of every send attempt, including dry runs, guard refusals, and SMTP errors.
- `replies`: records inbound replies, auto-replies, and unsubscribe requests detected by `track`.
- `suppressions`: append-only do-not-contact list protected by `BEFORE DELETE` and `BEFORE UPDATE OF email` triggers.

## Indexes

- `ix_runs_kind` on `runs(kind, id DESC)`: serves `LastRunByKind` for `status`; without it, finding the latest run of a kind scans the entire `runs` table.
- `ux_businesses_place_id` on `businesses(place_id) WHERE place_id IS NOT NULL`: enforces deduplication and serves `place_id` lookups during `find` upserts; without it, every listing would require a full scan of `businesses` and duplicate place IDs could be inserted.
- `ix_businesses_website_host` on `businesses(website_host)`: serves host-level lookups and grouping across businesses; without it, filtering by website host scans all businesses.
- `ix_businesses_name_host` on `businesses(name, website_host)`: serves the fallback deduplication match in `find` when `place_id`, `data_id`, and `cid` are absent; without it, fallback matching scans all businesses.
- `ix_prospects_state` on `prospects(state, id)`: serves oldest-first queue queries (`enrich`, `draft --pending`, `review`, `send --next`) and `status` state counts; without it, every stage scans the entire `prospects` table and sorts by `id`.
- `ix_contacts_email` on `contacts(email)`: serves sender-address matching in `track` when `In-Reply-To` and `References` are missing; without it, each inbound message scans all contacts.
- `ix_contacts_prospect` on `contacts(prospect_id, is_primary DESC)`: serves `contacts --prospect` and primary contact lookups; without it, fetching a prospect's contacts scans and sorts the `contacts` table.
- `ix_contacts_verification` on `contacts(verification, id)`: serves `verify` selecting oldest `unverified` contacts; without it, every verification batch scans all contacts.
- `ix_drafts_state` on `drafts(state, id)`: serves filtering drafts by review state; without it, state-based draft queries scan all drafts.
- `ix_drafts_prospect` on `drafts(prospect_id, revision DESC)`: serves fetching the latest draft revision for a prospect in `draft`, `review`, `send`, and `track`; without it, every latest-draft lookup scans and sorts all drafts.
- `ix_sends_sent_on` on `sends(sent_on)`: serves the daily cap count in `send` and `status`; without it, counting today's sends scans the entire `sends` history.
- `ix_sends_domain_day` on `sends(recipient_domain, sent_on)`: serves the per-domain daily cap check in `send`; without it, checking domain volume scans all sends for the day or the whole table.
- `ix_sends_to` on `sends(to_address)`: serves recipient history lookups by address; without it, querying sends to an address scans all rows in `sends`.
- `ix_sends_prospect` on `sends(prospect_id)`: serves looking up sends belonging to a prospect; without it, joining or filtering sends by prospect scans all sends.
- `ix_attempts_at` on `send_attempts(at)`: serves chronological audit queries on send attempts; without it, time-ordered audit queries scan and sort `send_attempts`.
- `ix_replies_prospect` on `replies(prospect_id)`: serves fetching replies for a prospect; without it, checking replies by prospect scans all replies.
- `ix_replies_from` on `replies(from_address)`: serves lookup of replies by sender address; without it, sender queries scan all replies.
