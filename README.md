# Reachwell

## 1. What Reachwell is

Reachwell is a single-binary, single-person cold email CLI written in Go for selling AI Search visibility to local service businesses in India from a Windows laptop and your own SMTP account. Unlike bulk outreach tools that fire templates at scraped lists, Reachwell refuses to send any email until you have recorded specific evidence from the business's own website, read the drafted email on screen, and explicitly approved it—one message at a time.

## 2. The five stages

```text
+-----------------------------------------------------------------------------+
| 1. find      reachwell find --category "..." --area "..." --limit 40        |
|              Writes businesses and new prospects to SQLite.                 |
+-----------------------------------------------------------------------------+
                                      |
                                      v
+-----------------------------------------------------------------------------+
| 2. enrich    reachwell enrich --limit 25                                    |
|              Fetches up to 5 public pages per site; writes contacts.        |
+-----------------------------------------------------------------------------+
                                      |
                                      v
+-----------------------------------------------------------------------------+
| 3. verify    reachwell verify --limit 25                                    |
|              Runs syntax, MX, and SMTP RCPT checks; updates contact state.  |
+-----------------------------------------------------------------------------+
                                      |
                                      v
+-----------------------------------------------------------------------------+
| 4. review    reachwell evidence set ... && reachwell draft ...              |
|              reachwell review                                               |
|              Writes evidence, drafts, and human approvals to SQLite.        |
+-----------------------------------------------------------------------------+
                                      |
                                      v
+-----------------------------------------------------------------------------+
| 5. send &    reachwell send --next [--live]                                 |
|    track     reachwell track                                                |
|              Writes sends, send_attempts, replies, and suppressions.        |
+-----------------------------------------------------------------------------+
```

## 3. Quickstart (Windows PowerShell)

Install Go 1.27.5 and Git, then open a new PowerShell window:

```powershell
winget install --id GoLang.Go --version 1.27.5 --exact --accept-package-agreements --accept-source-agreements
winget install --id Git.Git --exact --accept-package-agreements --accept-source-agreements
go version
```

Download `gosom/google-maps-scraper` v1.33.0, verify its SHA-256 hash, and install its browser runtime once:

```powershell
New-Item -ItemType Directory -Force -Path C:\Tools\gmaps | Out-Null
curl.exe -L -o C:\Tools\gmaps\google-maps-scraper.exe "https://github.com/gosom/google-maps-scraper/releases/download/v1.33.0/google_maps_scraper-1.33.0-windows-amd64.exe"
(Get-FileHash C:\Tools\gmaps\google-maps-scraper.exe -Algorithm SHA256).Hash
# Expected: 7F7D229EDB466451A5693B521F42FEBB24D4C25D184EDA279A5BDDF14AB0BA8A

$env:PLAYWRIGHT_INSTALL_ONLY = "1"
& C:\Tools\gmaps\google-maps-scraper.exe
Remove-Item Env:PLAYWRIGHT_INSTALL_ONLY
```

Build Reachwell with `CGO_ENABLED=0` and run through to a dry-run send:

```powershell
$env:CGO_ENABLED = "0"
go build -o reachwell.exe .\cmd\reachwell

.\reachwell.exe init
.\reachwell.exe find --category "dental clinic" --area "Indiranagar, Bengaluru" --limit 10
.\reachwell.exe enrich --limit 10
.\reachwell.exe verify --limit 10
.\reachwell.exe evidence set --prospect 1 --query "best dentist in Indiranagar" --assistants chatgpt,perplexity --seen no --rivals "Competitor A, Competitor B" --page https://example.com/services --why "the services page does not mention Indiranagar or implants"
.\reachwell.exe draft --prospect 1
.\reachwell.exe review
.\reachwell.exe send --next
```

The final command runs in dry-run mode by default, prints the full message, and sends nothing.

To schedule reply checking every 15 minutes in Windows Task Scheduler (optional, only run if you want it):

```powershell
$action  = New-ScheduledTaskAction -Execute "C:\Tools\reachwell\reachwell.exe" -Argument "track"
$trigger = New-ScheduledTaskTrigger -Once -At (Get-Date) -RepetitionInterval (New-TimeSpan -Minutes 15)
Register-ScheduledTask -TaskName "Reachwell track" -Action $action -Trigger $trigger -Description "Reachwell reply check"
```

Remove the scheduled task at any time with:

```powershell
Unregister-ScheduledTask -TaskName "Reachwell track" -Confirm:$false
```

## 4. Safety defaults

- **20 per day cap and 50 hard ceiling**: prevents volume spikes that trigger spam filters and burn sender reputation on a personal mailbox.
- **One message per recipient domain per day (max 2)**: stops you from emailing multiple people at the same business on the same day, which looks like automated blasting.
- **Suppression list that the tool cannot clear (enforced by SQLite triggers)**: guarantees that once someone opts out or is suppressed, no bug or later run can erase the block and email them again.
- **Required unsubscribe line and `List-Unsubscribe` header appended at send time**: ensures every recipient has an unambiguous opt-out path that cannot be accidentally removed while editing a draft.
- **Protected domain refusal**: stops you from accidentally sending cold mail from your primary work or resume domain unless you explicitly pass `--allow-primary-domain`.
- **Dry run by default**: ensures running `reachwell send` without `--live` prints the exact email and never touches SMTP.
- **Typed confirmation (`SEND FOR REAL`)**: prevents accidental live sends from shell history recall or stray keypresses.
- **Reply stop including out-of-office auto-replies**: halts outreach as soon as anyone responds or is away from their desk, preventing awkward follow-ups.

## 5. Legal and terms of service

### Google Maps scraping

Scraping Google Maps is against Google's terms of service. The scraper (`gosom/google-maps-scraper`) is a separate program that you download and run yourself, and the risk of running it is yours to accept.

### Cold email in India

There is no Indian anti-spam statute aimed specifically at email; the telecom rules (TCCCPR 2018) cover voice calls and SMS, not email. The Digital Personal Data Protection Act 2023 is the law that applies: it is consent based, it has no business contact exemption, marketing is not one of its listed legitimate uses, and it does not apply to personal data the person made public themselves—which is the ground this tool operates on because it only ever uses addresses published on the business's own website. Its core duties, including notice, consent, rights and penalties, take effect 18 months after it was brought into force in November 2025, so the legal position must be checked at the time of reading rather than assumed from this paragraph. Penalties reach tens of crores of rupees. Keep volume tiny, identify yourself clearly, honour every opt-out the same day, and do not treat this paragraph as legal advice.

### What Reachwell does to stay on the right side

Reachwell reads only public pages, enforces one request per second per host and at most five pages per site, never imports purchased or rented lists, never automates LinkedIn or other platforms, sends one message at a time after human review, appends an unsubscribe line to every message, and maintains an append-only suppression list enforced by database triggers.

Take your own advice on this: you sell visibility and reputation advice to local businesses for a living, so do not do anything with this tool that you would not defend publicly to a client.

## 6. Requirements

Windows 10 or 11 with PowerShell 5.1 or later (Windows only in v1, PowerShell only).

- **Phase 1**: Go `1.27.5` (`CGO_ENABLED=0`), Git.
- **Phase 2**: `gosom/google-maps-scraper` `v1.33.0` (`google-maps-scraper.exe`) and its Playwright browser runtime.
- **Phase 3**: nothing new.
- **Phase 4**: nothing new (`notepad.exe` ships with Windows; `$env:EDITOR` is used if set).
- **Phase 5**: SMTP host, port, username, and `REACHWELL_SMTP_PASSWORD` set as a User environment variable.
- **Phase 6**: IMAP host, port (993), and `REACHWELL_IMAP_PASSWORD` set as a User environment variable.

## 7. Configuration

Default data directory on Windows: `%AppData%\Reachwell`.

- Config file: `%AppData%\Reachwell\config.toml`
- Database: `%AppData%\Reachwell\reachwell.db`
- Template: `%AppData%\Reachwell\templates\first-touch.txt`
- Scraper runs: `%AppData%\Reachwell\runs\<run-id>\`

Environment variables read (precedence: flag > environment > file > default):

- `REACHWELL_SMTP_PASSWORD`
- `REACHWELL_IMAP_PASSWORD`
- `REACHWELL_SCRAPER_PATH`
- `REACHWELL_DATA_DIR`

Passwords never go in `config.toml`; placing `smtp_password` or `imap_password` in `config.toml` is refused at load time.

```text
key                  type      default                                  controls
data_dir             string    %AppData%\Reachwell                      where config, database, runs and templates live
db_path              string    <data_dir>\reachwell.db                  the SQLite file
scraper_path         string    C:\Tools\gmaps\google-maps-scraper.exe   the scraper binary find runs
scraper_depth        int       3                                        -depth passed to the scraper, max 10
scraper_concurrency  int       2                                        -c passed to the scraper, max 4
timezone             string    Asia/Kolkata                             the zone used for sent_on, the send window and today's caps
from_address         string    (none)                                   the From address on every message, and the default probe_from
from_name            string    (none)                                   the display name on every message
probe_from           string    from_address                             the MAIL FROM used by the SMTP probe in verify
protected_domains    []string  []                                       domains Reachwell refuses to send from without --allow-primary-domain
unsubscribe_address  string    (none)                                   the address in the unsubscribe line and the List-Unsubscribe header
smtp_host            string    (none)                                   SMTP server
smtp_port            int       587                                      SMTP port
smtp_security        string    starttls                                 starttls, tls or none
smtp_username        string    (none)                                   SMTP user; password comes from REACHWELL_SMTP_PASSWORD
imap_host            string    (none)                                   IMAP server for track
imap_port            int       993                                      IMAP port, always TLS
imap_mailbox         string    INBOX                                    the mailbox track reads
daily_cap            int       20                                       live sends per day; values above 50 are clamped to 50
per_domain_cap       int       1                                        live sends per recipient domain per day; max 2
dry_run              bool      true                                     when true, send prints the message and sends nothing
send_window_start    string    09:30                                    earliest local time a live send may start
send_window_end      string    18:30                                    latest local time a live send may start
weekdays_only        bool      true                                     refuse live sends on Saturday and Sunday
min_gap_seconds      int       60                                       refuse a live send within this many seconds of the last one
```

## 8. Commands

```text
reachwell init
    interactive; writes config.toml, creates the database, copies the template
    refuses to overwrite an existing config

reachwell doctor
    checks: config loads, database opens and reports schema version, scraper path exists
    and runs with -h, from_address domain has MX, SPF and DMARC TXT records exist,
    SMTP connects and authenticates, IMAP connects, REACHWELL_*_PASSWORD are set,
    daily_cap is within the clamp, protected_domains is not empty
    prints one line per check: ok, warn or fail; exits 1 if any check fails

reachwell status
    prints counts per prospect state, today's sends against both caps,
    dry_run, the database path and schema version

reachwell find
    --category string        required
    --area string            required
    --limit int              40, max 200
    --print-command          print the scraper argv and exit

reachwell enrich
    --limit int              25, max 100

reachwell verify
    --limit int              25, max 100
    --probe-from string      from_address by default

reachwell evidence set
    --prospect int           required
    --query string           required
    --assistants string      required, comma separated
    --seen string            no or yes, required
    --rivals string          required when --seen no
    --page string            required when --seen no
    --why string             required when --seen no

reachwell evidence show
    --prospect int           required

reachwell draft
    --prospect int           one prospect
    --pending                every verified prospect with evidence, at most 25
    exactly one of the two is required

reachwell review
    --list                   print the queue as text instead of opening the screen

reachwell send
    --prospect int           one prospect
    --next                   the oldest approved prospect
    --live                   send for real; without it, dry run
    --allow-primary-domain   bypass the protected domain guard
    exactly one of --prospect or --next is required

reachwell track
    --dry-run                connect and count, write nothing

reachwell contacts
    --prospect int           required

reachwell suppress
    --email string           required
    --reason string          manual by default
    --note string

global flags
    --config string          path to config.toml, default %AppData%\Reachwell\config.toml
    --json                   machine readable output on every command
    --version                prints reachwell <version> <commit> <build date>
```

## 9. Docker

The included `Dockerfile` builds a static `CGO_ENABLED=0` Linux binary inside a minimal `scratch` image for anyone who wants a containerized build, but `find` depends on `google-maps-scraper`'s Playwright browser runtime and a real network, and the interactive `review` screen opens a local editor, so Docker is not the supported path on Windows.

## 10. Credits

- [gosom/google-maps-scraper](https://github.com/gosom/google-maps-scraper) (`v1.33.0`) for local business listings.
- [reacherhq/check-if-email-exists](https://github.com/reacherhq/check-if-email-exists) for the in-process SMTP RCPT verification approach.
- Go dependencies (pinned): `modernc.org/sqlite`, `github.com/spf13/cobra`, `github.com/charmbracelet/bubbletea`, `github.com/wneessen/go-mail`, `github.com/emersion/go-imap/v2`, `github.com/BurntSushi/toml`, `golang.org/x/net`.
