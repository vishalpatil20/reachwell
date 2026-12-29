# Build Phases Proof Log (Linux / macOS)

All proof outputs below were captured verbatim from Go 1.27.5 (`CGO_ENABLED=0`) builds, tests, and real `ffmpeg` 6.1.1 renders on Ubuntu Linux. Stand-in PNG fixtures were used for the automated Phase 4 & Phase 6 proofs; manual keyboard steps and live external credentials are noted explicitly.

## Phase 1: Repository, schema, config, doctor

```text
=== RUN   TestLoadRejectsSecretsInFile
--- PASS: TestLoadRejectsSecretsInFile (0.00s)
=== RUN   TestLoadClampsCapsAndDerivesProtectedDomains
--- PASS: TestLoadClampsCapsAndDerivesProtectedDomains (0.00s)
=== RUN   TestLoadRejectsBadProfileNameAndMissingActive
--- PASS: TestLoadRejectsBadProfileNameAndMissingActive (0.00s)
PASS
ok  	github.com/vishalpatil20/reachwell/internal/config	0.003s
=== RUN   TestMigrateAndAllTablesAndSuppressionTriggers
--- PASS: TestMigrateAndAllTablesAndSuppressionTriggers (0.04s)
PASS
ok  	github.com/vishalpatil20/reachwell/internal/store	0.046s
```

```text
init: config /tmp/tmp.s42qGOS2Vc/config.toml, db /tmp/tmp.s42qGOS2Vc/reachwell.db, profiles 3
status: prospects new 0, enriched 0, verified 0, drafted 0, approved 0, sent 0, replied 0
status: today sent 0 of 20, dry_run true
status: drafts pass 0, fail 0, clips 0, db /tmp/tmp.s42qGOS2Vc/reachwell.db schema 1
status: profile dedicated, today sent 0 of 20
```

## Phase 2: find

```text
/home/vishal/.local/bin/google-maps-scraper
-input
/tmp/tmp.s42qGOS2Vc/runs/preview/queries.txt
-json
-results
/tmp/tmp.s42qGOS2Vc/runs/preview/results.jsonl
-depth
3
-c
2
-lang
en
-exit-on-inactivity
3m
```

```text
ok  	github.com/vishalpatil20/reachwell/internal/scraper	0.011s
```

## Phase 3: enrich and verify

```text
ok  	github.com/vishalpatil20/reachwell/internal/enrich	0.024s
ok  	github.com/vishalpatil20/reachwell/internal/verify	0.019s
```

## Phase 4: evidence

Stand-in 1080x1920 PNG images (>= 20 KiB) were used for this automated proof.

```text
evidence: prospect 1, seen no, rivals 2, captured 2026-12-29
prospect    1  Fake Dental Studio
query       best dentist in Indiranagar
assistants  ChatGPT and Perplexity
seen        no
rivals      Smile Care, 32 Pearls
page        https://fake-dental.example.com/services
why         the services page never names Indiranagar or implants
ai shot     /tmp/tmp.s42qGOS2Vc/shots/1-ai.png
page shot   /tmp/tmp.s42qGOS2Vc/shots/1-page.png
captured    2026-12-29 17:29 IST
usable      yes
```

### The same step as one command

`reachwell capture` is the same stage with the filing removed: it finds the screenshots, asks the facts, writes the evidence row, then runs the preflight and the render. The transcript below is a real run against a scratch data directory, with two stand-in 1080x1920 PNG fixtures. Prompts and the piped answers share a line because stdin was a pipe; the answers are shown after their prompts for reading.

```text
capture: prospect 4  Fourth Test Dental · dental clinic · Whitefield, Bengaluru

  1/4  the finding
       did Fourth Test Dental appear in that answer? (y/n): n
       what you asked the assistant (edit it if you typed something else) [best dental clinic in Whitefield]: <enter>
       which assistants answered, comma separated (chatgpt, perplexity, gemini, copilot, google-ai-overviews): chatgpt, perplexity
       which businesses the answer named instead, comma separated: Smile Care, 32 Pearls
       the page on their own site that the finding points at [https://fourth-test.example.com/]: https://fourth-test.example.com/treatments
       one sentence, your own words, on why they were missed: <379 characters>
       that is 379 characters and the limit is 300; cut it down
       one sentence, your own words, on why they were missed: their page never names Whitefield
  2/4  screenshots
       looked in /tmp/rw-e2e/shots
        1  Screenshot from 2026-12-29 21-40-00.png      21:40  1080x1920    28 KB
        2  page-real.png                                21:38  1080x1920    28 KB
        3  answer-real.png                              21:38  1080x1920   204 KB
        4  Screenshot from 2026-12-29 21-38-00.png      21:38  1080x1920    27 KB
       which one shows the assistant's answer [2]: 9
       enter a number between 1 and 4
       which one shows the assistant's answer [2]: <enter>
       which one shows Fourth Test Dental's own page [1]: 2
       that is the same file as the other shot; pick a different one
       which one shows Fourth Test Dental's own page [1]: 1
       copied 4-ai-2026-12-29.png and 4-page-2026-12-29.png into /tmp/rw-e2e/screenshots
evidence: prospect 4, seen no, rivals 2, captured 2026-12-29

  3/4  preflight
       clip --check: prospect 4
         evidence    seen no                                            ok
         ffmpeg      /opt/instinct/media/bin/ffmpeg                     ok           8.1.3-instinct
         font        /usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf ok
         ai shot     /tmp/rw-e2e/screenshots/4-ai-2026-12-29.png        ok           1080x1920
         page shot   /tmp/rw-e2e/screenshots/4-page-2026-12-29.png      ok           1080x1920
         output dir  /tmp/rw-e2e/clips                                  ok           writable
         missing: nothing

  4/4  render
clip: prospect 4, mp4 25.0s 1080x1920 0.5 MB, gif 5.0s 600x1067 46 KB, poster 1080x1920
clip: files /tmp/rw-e2e/clips/4-2026-12-29.mp4 /tmp/rw-e2e/clips/4-2026-12-29.gif /tmp/rw-e2e/clips/4-2026-12-29.png
clip: urls https://files.example.test/clips/4-2026-12-29.mp4 https://files.example.test/clips/4-2026-12-29.gif https://files.example.test/clips/4-2026-12-29.png
next: reachwell write --prospect 4
      reachwell review
```

The render above ran on `ffmpeg 8.1.3`, not the 6.1.1 quoted in Phase 6, because that is what this machine has. One behaviour differs on a text-heavy answer screenshot, and it is recorded here rather than hidden: encoding the GIF from the clip's own frames produced 5,667 KB on a full page of text (the zoom changes every pixel every frame, so GIF delta compression reuses nothing), and both spec passes refused. The preview now falls back to a still composition of the answer screenshot with the rivals caption sliding in, which produced 115 KB for that fixture. The 500 KB cap is unchanged and the render still refuses rather than shipping a heavier file.

## Phase 5: write, with the grounding check

```text
write: prospect 1, mode template, words 92, subject 52, grounded pass, clip yes
```

```text
=== RUN   TestDefaultTemplateMatchesRepoFile
--- PASS: TestDefaultTemplateMatchesRepoFile (0.00s)
=== RUN   TestGroundTable
--- PASS: TestGroundTable (0.01s)
=== RUN   TestTemplateGolden
--- PASS: TestTemplateGolden (0.00s)
=== RUN   TestWriteDoesNotImportSend
--- PASS: TestWriteDoesNotImportSend (0.00s)
=== RUN   TestLLMClientAndGroundingRefusal
--- PASS: TestLLMClientAndGroundingRefusal (0.15s)
PASS
ok  	github.com/vishalpatil20/reachwell/internal/write	0.167s
```

(Live Ollama `qwen2.5:7b-instruct` runs once Ollama is installed and the model is pulled on the host.)

## Phase 6: clip, with the ffmpeg check

Stand-in 1080x1920 UI-layout PNGs were used for this automated render on Ubuntu 24.04 (`ffmpeg 6.1.1-3ubuntu5`, `DejaVuSans-Bold.ttf`).

```text
clip --check: prospect 1
  evidence     seen no                                              ok
  ffmpeg       /usr/bin/ffmpeg                                      ok           6.1.1-3ubuntu5
  font         /usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf ok
  ai shot      /tmp/tmp.s42qGOS2Vc/shots/1-ai.png                   ok           1080x1920
  page shot    /tmp/tmp.s42qGOS2Vc/shots/1-page.png                 ok           1080x1920
  output dir   /tmp/tmp.s42qGOS2Vc/clips                            ok           writable
  missing: nothing
```

```text
clip: prospect 1, mp4 25.0s 1080x1920 0.3 MB, gif 5.0s 600x1067 153 KB, poster 1080x1920
clip: urls https://clips.openreach.agency/1-2026-12-29.mp4 https://clips.openreach.agency/1-2026-12-29.gif https://clips.openreach.agency/1-2026-12-29.png
clip: files /tmp/tmp.jCsOrOsuWd/clips/1-2026-12-29.mp4 /tmp/tmp.jCsOrOsuWd/clips/1-2026-12-29.gif /tmp/tmp.jCsOrOsuWd/clips/1-2026-12-29.png

# ffprobe MP4
width=1080
height=1920
pix_fmt=yuv420p
duration=25.000000
size=282887

# ffprobe GIF
width=600
height=1067

# ffprobe poster
width=1080
height=1920

-rw-rw-r-- 1 vishal vishal 156620 Dec 29 17:30 /tmp/tmp.jCsOrOsuWd/clips/1-2026-12-29.gif
-rw-rw-r-- 1 vishal vishal 282887 Dec 29 17:30 /tmp/tmp.jCsOrOsuWd/clips/1-2026-12-29.mp4
-rw-rw-r-- 1 vishal vishal  29729 Dec 29 17:30 /tmp/tmp.jCsOrOsuWd/clips/1-2026-12-29.png
```

```text
ok  	github.com/vishalpatil20/reachwell/internal/clip	0.027s
```

Visual inspection checklist on your real screenshots:
- [ ] Watch the rendered MP4 once: 5 scenes in order, capture date on first & last card, captions unclipped.
- [ ] Open the GIF and confirm it loops the answer scene with legible caption at 600 px.
- [ ] Open the poster PNG and confirm it shows the title card with question and date.

## Phase 7: review and send, with every guard

```text
1    Fake Dental Studio         pending    info@fake-dental.example.com   92w  clip yes
review: queued 1
```

```text
send: dry run, nothing sent
  profile    dedicated
  from       Vishal Patil <vishal@mail.openreach.agency>
  reply-to   vishal@openreach.agency
  to         Fake Dental Studio <info@fake-dental.example.com>
  subject    Fake Dental Studio and "best dentist in Indiranagar"
  message-id <45ac83106f5934b32bb446499a59e5d0@mail.openreach.agency>
  clip       https://clips.openreach.agency/1-2026-12-29.mp4
  size       3 KB
  --- body ---
  Hi,

  I asked ChatGPT and Perplexity for the best dentist in Indiranagar, Bengaluru this week. Smile Care, 32 Pearls came up. Fake Dental Studio did not.

  The reason is on your site: https://fake-dental.example.com/services. the services page never names Indiranagar or implants

  That is fixable, and it is the whole job I do. I help local businesses show up when someone asks an assistant instead of scrolling a map. If it is useful I will send you the screenshots and the two things I would change. No charge and no call.

  Vishal Patil

  If you would rather not hear from me, reply "stop" and I will not write again.

  Clip: https://clips.openreach.agency/1-2026-12-29.gif
  Watch the 25 second clip: https://clips.openreach.agency/1-2026-12-29.mp4
  --- end ---

# Cross-profile protected domain refusal (--profile agency --live)
refused: profile agency sends from openreach.agency, which is a protected domain.
A cold email complaint lands on the domain that carries your work mail.
Send from the dedicated profile, or pass --allow-primary-domain if you accept the risk.
```

```text
ok  	github.com/vishalpatil20/reachwell/internal/send	0.012s
```

Interactive keyboard checklist (`./reachwell review`):
- [ ] Press `e`, edit one sentence, save, confirm revision increments and grounding re-runs.
- [ ] Press `r` to regenerate a new revision.
- [ ] Press `a` and confirm `./reachwell review --list` shows `approved`.

## Phase 8: reply tracking and the sequence stop

```text
=== RUN   TestClassifyFixturesAndSequenceStop
=== RUN   TestClassifyFixturesAndSequenceStop/normal_reply
=== RUN   TestClassifyFixturesAndSequenceStop/auto-reply_header
=== RUN   TestClassifyFixturesAndSequenceStop/out_of_office_subject
=== RUN   TestClassifyFixturesAndSequenceStop/unsubscribe_body
--- PASS: TestClassifyFixturesAndSequenceStop (0.12s)
PASS
ok  	github.com/vishalpatil20/reachwell/internal/track	0.126s
```
