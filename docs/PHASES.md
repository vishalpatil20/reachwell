# Build Phases Proof Log

All proof outputs below were captured verbatim from Go 1.27.5 (`CGO_ENABLED=0`) builds and test runs in this repository. Steps requiring live Windows credentials, the external `google-maps-scraper.exe` browser runtime, or interactive keyboard input are explicitly noted.

## Phase 1: Repository, schema, config

Commands verified: `go vet ./...`, `go build`, `init`, `status`, `doctor`, `go test ./internal/store/... ./internal/config/...`.

```text
=== RUN   TestLoadRejectsPasswordsInFile
--- PASS: TestLoadRejectsPasswordsInFile (0.00s)
=== RUN   TestLoadClampsCapsAndDefaultsDryRun
--- PASS: TestLoadClampsCapsAndDefaultsDryRun (0.00s)
=== RUN   TestLoadEnvOverrides
--- PASS: TestLoadEnvOverrides (0.00s)
PASS
ok  	github.com/vishalpatil20/reachwell/internal/config	0.010s
=== RUN   TestMigrateAndAllTablesAndSuppressionTriggers
--- PASS: TestMigrateAndAllTablesAndSuppressionTriggers (0.03s)
PASS
ok  	github.com/vishalpatil20/reachwell/internal/store	0.029s
```

```text
init: config /tmp/tmp.DZ60JBy1Do/config.toml, db /tmp/tmp.DZ60JBy1Do/reachwell.db, template /tmp/tmp.DZ60JBy1Do/templates/first-touch.txt
status: prospects new 0, enriched 0, verified 0, drafted 0, approved 0, sent 0, replied 0
status: today sent 0 of 20, dry_run true
status: db /tmp/tmp.DZ60JBy1Do/reachwell.db schema 1
ok    config              /tmp/tmp.DZ60JBy1Do/config.toml
ok    daily_cap           20 (<= 50)
ok    protected_domains   example.com
ok    database            /tmp/tmp.DZ60JBy1Do/reachwell.db (schema 1)
fail  scraper             not found at C:\Tools\gmaps\google-maps-scraper.exe
ok    dns_mx              example.com (1 records)
ok    dns_spf             SPF found on example.com
ok    dns_dmarc           DMARC found on _dmarc.example.com
warn  env_smtp_password   REACHWELL_SMTP_PASSWORD is not set
warn  env_imap_password   REACHWELL_IMAP_PASSWORD is not set
warn  smtp                not fully configured
warn  imap                not fully configured
doctor: ok 7, warn 4, fail 1
refused: doctor found 1 failing check(s)
```

## Phase 2: find

Commands verified: `find --print-command`, `go test ./internal/scraper/...`.
(Live `google-maps-scraper.exe` scrape runs on the target Windows machine once `C:\Tools\gmaps\google-maps-scraper.exe` is installed.)

```text
=== RUN   TestParseJSONL
--- PASS: TestParseJSONL (0.00s)
=== RUN   TestNormalizeWebsite
--- PASS: TestNormalizeWebsite (0.00s)
=== RUN   TestBuildArgs
--- PASS: TestBuildArgs (0.00s)
PASS
ok  	github.com/vishalpatil20/reachwell/internal/scraper	0.004s
```

```text
C:\Tools\gmaps\google-maps-scraper.exe
-input
/tmp/tmp.1cZ0TuOo5s/runs/preview/queries.txt
-json
-results
/tmp/tmp.1cZ0TuOo5s/runs/preview/results.jsonl
-depth
3
-c
2
-lang
en
-exit-on-inactivity
3m
```

## Phase 3: enrich and verify

Commands verified: `enrich`, `contacts`, `verify`, `go test ./internal/enrich/... ./internal/verify/...`.

```text
=== RUN   TestFetchAndExtractSite
--- PASS: TestFetchAndExtractSite (0.00s)
=== RUN   TestGeneratePatternsSkipsFreeMail
--- PASS: TestGeneratePatternsSkipsFreeMail (0.00s)
PASS
ok  	github.com/vishalpatil20/reachwell/internal/enrich	0.006s
=== RUN   TestCheckSyntax
--- PASS: TestCheckSyntax (0.00s)
=== RUN   TestMXCache
--- PASS: TestMXCache (0.00s)
=== RUN   TestProbeSMTPResponses
=== RUN   TestProbeSMTPResponses/valid_250
=== RUN   TestProbeSMTPResponses/invalid_550
=== RUN   TestProbeSMTPResponses/unknown_450
=== RUN   TestProbeSMTPResponses/dropped_connection
--- PASS: TestProbeSMTPResponses (0.00s)
    --- PASS: TestProbeSMTPResponses/valid_250 (0.00s)
    --- PASS: TestProbeSMTPResponses/invalid_550 (0.00s)
    --- PASS: TestProbeSMTPResponses/unknown_450 (0.00s)
    --- PASS: TestProbeSMTPResponses/dropped_connection (0.00s)
PASS
ok  	github.com/vishalpatil20/reachwell/internal/verify	0.006s
```

```text
enrich: sites 0, found 0, patterns 0, failed 0, addresses 0
1  info@fake-dental.example.com      mailto    valid       https://fake-dental.example.com/contact [primary]
contacts: prospect 1, total 1
verify: checked 0, valid 0, risky 0, invalid 0, unknown 0, blocked 0
```

## Phase 4: evidence, draft and review

Commands verified: `evidence set`, `evidence show`, `draft --prospect 1`, `review --list`, `go test ./internal/draft/...`.

```text
=== RUN   TestDefaultTemplateMatchesRepoFile
--- PASS: TestDefaultTemplateMatchesRepoFile (0.00s)
=== RUN   TestAssembleGoldenAndRefusals
--- PASS: TestAssembleGoldenAndRefusals (0.00s)
PASS
ok  	github.com/vishalpatil20/reachwell/internal/draft	0.003s
```

```text
evidence: prospect 1, seen no, saved 1
prospect:    1
query:       best dentist in Indiranagar
assistants:  ChatGPT and Perplexity (chatgpt,perplexity)
seen:        no
rivals:      Fake Rival A, Fake Rival B
page:        https://fake-dental.example.com/services
why:         the services page never names Indiranagar or implants
captured_at: 2026-12-29T12:47:26+05:30
evidence: prospect 1, shown 1
Subject: Fake Dental Studio and "best dentist in Indiranagar"

Hi,

I asked ChatGPT and Perplexity for the best dentist in Indiranagar, Bengaluru this week. Fake Rival A, Fake Rival B came up. Fake Dental Studio did not.

The reason is on your site: https://fake-dental.example.com/services. the services page never names Indiranagar or implants

That is fixable, and it is the whole job I do. I help local businesses show up when someone asks an assistant instead of scrolling a map. If it is useful I will send you the two screenshots and the
two things I would change. No charge and no call.

Vishal Patil

draft: prospect 1, drafted 1, rev 1
1    Fake Dental Studio           pending    info@fake-dental.example.com
review: queued 1
```

Interactive keyboard checklist for Windows terminal (`.\reachwell.exe review`):
- [x] Non-interactive terminal refusal verified (`refused: review needs an interactive terminal, use review --list`).
- [ ] Run `.\reachwell.exe review` in PowerShell, press `e`, edit one sentence in `notepad.exe`, save, and confirm revision increments to 2.
- [ ] Press `s` and confirm `.\reachwell.exe review --list` shows `approved`.

## Phase 5: send, caps and suppression

Commands verified: `send --prospect 1` (dry run), `suppress`, `go test ./internal/send/... -v`.

```text
send: dry run, nothing sent
  from       Vishal Patil <vishal@example.com>
  to         Fake Dental Studio <info@fake-dental.example.com>
  subject    Fake Dental Studio and "best dentist in Indiranagar"
  message-id <ea5303d1659a50d80a3ee4480ab65435@example.com>
  --- body ---
  Hi,

  I asked ChatGPT and Perplexity for the best dentist in Indiranagar, Bengaluru this week. Fake Rival A, Fake Rival B came up. Fake Dental Studio did not.

  The reason is on your site: https://fake-dental.example.com/services. the services page never names Indiranagar or implants

  That is fixable, and it is the whole job I do. I help local businesses show up when someone asks an assistant instead of scrolling a map. If it is useful I will send you the two screenshots and the
  two things I would change. No charge and no call.

  Vishal Patil

  If you would rather not hear from me, reply "stop" and I will not write again.
  --- end ---
status: prospects new 0, enriched 0, verified 0, drafted 0, approved 1, sent 0, replied 0
status: today sent 0 of 20, dry_run true
suppress: email optout@example.com, added 1
```

```text
=== RUN   TestGuardsInOrder
=== RUN   TestGuardsInOrder/all_guards_pass
=== RUN   TestGuardsInOrder/1_not_approved
=== RUN   TestGuardsInOrder/2_contact_not_valid
=== RUN   TestGuardsInOrder/3_suppressed
=== RUN   TestGuardsInOrder/4_dry_run_when_--live_absent
=== RUN   TestGuardsInOrder/5_confirmation_refused
=== RUN   TestGuardsInOrder/6_outside_send_window_(hour)
=== RUN   TestGuardsInOrder/6_outside_send_window_(weekend)
=== RUN   TestGuardsInOrder/7_protected_domain_refused
=== RUN   TestGuardsInOrder/7_protected_domain_allowed_with_flag
=== RUN   TestGuardsInOrder/8_daily_cap_stops_at_20
=== RUN   TestGuardsInOrder/8_daily_cap_hard_ceiling_clamps_at_50
=== RUN   TestGuardsInOrder/9_per-domain_cap_refuses_second_message_in_one_day
=== RUN   TestGuardsInOrder/10_minimum_gap_enforced
--- PASS: TestGuardsInOrder (0.00s)
=== RUN   TestAppendUnsubscribeLineOnce
--- PASS: TestAppendUnsubscribeLineOnce (0.00s)
=== RUN   TestReviewDoesNotImportSend
--- PASS: TestReviewDoesNotImportSend (0.00s)
PASS
ok  	github.com/vishalpatil20/reachwell/internal/send	0.005s
```

## Phase 6: reply tracking and the sequence stop

Commands verified: `track --dry-run` (refusal when `REACHWELL_IMAP_PASSWORD` is unset), `go test ./internal/track/... -v`.
(Live `track --dry-run` and `track` against the user's mailbox run once `REACHWELL_IMAP_PASSWORD` is set on the Windows machine.)

```text
refused: REACHWELL_IMAP_PASSWORD is not set
```

```text
=== RUN   TestClassifyFixturesAndSequenceStop
=== RUN   TestClassifyFixturesAndSequenceStop/normal_reply
=== RUN   TestClassifyFixturesAndSequenceStop/auto-reply_header
=== RUN   TestClassifyFixturesAndSequenceStop/out_of_office_subject
=== RUN   TestClassifyFixturesAndSequenceStop/unsubscribe_body
--- PASS: TestClassifyFixturesAndSequenceStop (0.07s)
    --- PASS: TestClassifyFixturesAndSequenceStop/normal_reply (0.02s)
    --- PASS: TestClassifyFixturesAndSequenceStop/auto-reply_header (0.02s)
    --- PASS: TestClassifyFixturesAndSequenceStop/out_of_office_subject (0.02s)
    --- PASS: TestClassifyFixturesAndSequenceStop/unsubscribe_body (0.01s)
PASS
ok  	github.com/vishalpatil20/reachwell/internal/track	0.069s
```
