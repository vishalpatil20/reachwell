# Database Schema

Reachwell stores all pipeline state in one SQLite database configured with `WAL`, `busy_timeout(5000)`, and `foreign_keys(1)`. Timestamps are RFC3339 strings in the configured timezone, and calendar dates are `YYYY-MM-DD` strings computed in Go.

## Tables

- `schema_migrations`: tracks applied forward-only schema versions.
- `runs`: logs each external-facing command run (`find`, `enrich`, `verify`, `clip`, `track`) with arguments and summary counts.
- `businesses`: stores Google Maps listings deduplicated by `place_id`, `data_id`, `cid`, or `(name, website_host)`.
- `prospects`: one-to-one queue entry for each business with a website; `state` drives the pipeline.
- `contacts`: stores discovered or pattern-generated email addresses per prospect along with verification results and `is_primary`.
- `evidence`: stores the single AI-visibility finding and both screenshot paths (`ai_shot_path`, `page_shot_path`) for a prospect.
- `drafts`: stores every assembled and editor-revised draft along with `mode`, `model`, `grounding`, `ungrounded`, and `words`.
- `clips`: stores every ffmpeg clip render attempt (`mp4`, `gif`, `poster` paths and public URLs, `gif_bytes`, dimensions, state, and error).
- `sends`: records every live message sent, including `profile`, `reply_to`, `recipient_domain`, `site_host`, `cap_counted`, and local `sent_on`.
- `send_attempts`: audit log of every send attempt, including dry runs, guard refusals, and SMTP errors.
- `replies`: records inbound replies, auto-replies, and unsubscribe requests detected by `track`.
- `suppressions`: append-only do-not-contact list protected by `BEFORE DELETE` and `BEFORE UPDATE OF email` triggers.

## Indexes

- `ix_runs_kind` on `runs(kind, id DESC)`: serves `LastRunByKind` for `status`; without it, finding the latest run scans the entire `runs` table.
- `ux_businesses_place_id` on `businesses(place_id) WHERE place_id IS NOT NULL`: enforces listing uniqueness and serves `place_id` upsert lookups in `find`; without it, upserts scan `businesses` and duplicate place IDs could be inserted.
- `ix_businesses_website_host` on `businesses(website_host)`: serves site-level lookups in `enrich` and host matching; without it, host queries scan `businesses`.
- `ix_businesses_name_host` on `businesses(name, website_host)`: serves the fallback deduplication match in `find` when `place_id`, `data_id`, and `cid` are absent; without it, fallback matching scans `businesses`.
- `ix_prospects_state` on `prospects(state, id)`: serves oldest-first queue claims (`state = ? ORDER BY id LIMIT ?`) across `enrich`, `write --pending`, `review`, `send --next`, and `status`; without it, every stage scans and sorts `prospects`.
- `ix_contacts_email` on `contacts(email)`: serves sender-address fallback matching in `track`; without it, every inbound message scans `contacts`.
- `ix_contacts_prospect` on `contacts(prospect_id, is_primary DESC)`: serves `contacts --prospect` and primary contact lookups in `write`, `review`, and `send`; without it, each lookup scans and sorts `contacts`.
- `ix_contacts_verification` on `contacts(verification, id)`: serves `verify` claiming oldest `unverified` contacts; without it, every verify batch scans `contacts`.
- `ix_drafts_state` on `drafts(state, id)`: serves pending draft queue lookups; without it, state queries scan `drafts`.
- `ix_drafts_prospect` on `drafts(prospect_id, revision DESC)`: serves reading the latest revision for a prospect in `write`, `review`, `send`, and `track`; without it, each lookup scans and sorts `drafts`.
- `ix_clips_prospect` on `clips(prospect_id, id DESC)`: serves fetching the newest clip for a prospect in `write`, `review`, and `send`; without it, each lookup scans and sorts `clips`.
- `ix_clips_state` on `clips(state, id)`: serves `status` counting clips by render state; without it, counting scans `clips`.
- `ix_sends_profile_day` on `sends(profile, sent_on)`: serves the per-profile daily cap count in `send` and `status`; without it, counting today's sends for a profile scans `sends`.
- `ix_sends_sent_on` on `sends(sent_on)`: serves date-wide send counts; without it, daily totals scan `sends`.
- `ix_sends_site_host_day` on `sends(site_host, sent_on)`: serves the per-business-domain daily cap check in `send`; without it, checking business host volume scans all sends.
- `ix_sends_to` on `sends(to_address)`: serves recipient address lookups; without it, querying sends by recipient scans `sends`.
- `ix_sends_prospect` on `sends(prospect_id)`: serves send history lookups for a prospect; without it, joining or filtering sends by prospect scans `sends`.
- `ix_attempts_at` on `send_attempts(at)`: serves chronological audit queries on `send_attempts`; without it, time-ordered queries scan and sort `send_attempts`.
- `ix_attempts_prospect` on `send_attempts(prospect_id, id DESC)`: serves per-prospect attempt history lookups; without it, checking attempts for a prospect scans `send_attempts`.
- `ix_replies_prospect` on `replies(prospect_id)`: serves reply lookups by prospect; without it, checking replies for a prospect scans `replies`.
- `ix_replies_from` on `replies(from_address)`: serves reply lookups by sender address; without it, sender queries scan `replies`.
