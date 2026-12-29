# Reachwell

## 1. What Reachwell is

Reachwell is a single Go binary that runs a nine-stage cold outreach pipeline for one person selling AI Search visibility to local service businesses in India from a Linux or macOS laptop. Unlike a scraper wired to a template or an unconstrained LLM, Reachwell refuses to save any email containing a name, number, or competitor that does not trace back to that business's evidence record, and refuses to render a video for any business that already appears in the AI answer.

## 2. The nine stages

```text
1. find      reachwell find --category "dental clinic" --area "Indiranagar, Bengaluru" --limit 40
             Writes businesses and new prospects to SQLite.
2. enrich    reachwell enrich --limit 25
             Fetches up to 5 public pages per site; writes contacts.
3. verify    reachwell verify --limit 25
             Runs syntax, MX, and SMTP RCPT checks; updates contact verification state.
4. evidence  reachwell capture --prospect 12
             Asks the finding, picks up the two screenshots you took, copies them into the data
             directory, writes the finding to SQLite, then runs the clip preflight and render in
             the same pass. `evidence set` still works alone for scripting.
5. write     reachwell write --prospect 12
             Drafts via local Ollama or template, enforces grounding, writes drafts.
6. clip      reachwell clip --prospect 12
             Renders a 25s 1080x1920 MP4, 5s 600px GIF (<500 KB), and poster PNG; writes clips.
7. review    reachwell review
             Shows evidence, draft, and clip one prospect at a time; writes approvals/edits/skips.
8. send      reachwell send --next [--live]
             Sends one guarded multipart/alternative message over SMTP; writes sends and send_attempts.
9. track     reachwell track
             Reads profile inboxes read-only over IMAP; writes replies and stops sequences.
```

### The evidence step in one command

Take the two screenshots yourself first: ask the assistant the question, capture the answer, open the prospect's page, capture that. Reachwell never drives a browser and never writes down what an assistant said, because the clip has to show what you actually saw.

Everything after that is `reachwell capture`. It reads `~/Pictures/Screenshots`, `~/Pictures`, `~/Screenshots` and `~/Desktop` (plus any `--dir` you pass), lists what it found with times and sizes, asks which image is the answer and which is the page, copies both into the data directory as `12-ai-2026-12-29.png` and `12-page-2026-12-29.png`, then asks the four facts only you can supply: what you asked, which assistants answered, which businesses came up instead, and one sentence in your own words on why they were missed. The page URL defaults to their homepage and has to be on their own site.

A rejected answer costs one more line, not the whole run: a `--why` over 300 characters, a page URL on the wrong host, or a screenshot under 720 px is refused at the question, before anything is written.

The finding is saved before the render, so a missing font or a broken ffmpeg does not cost you the answers. Re-running `reachwell capture --prospect 12` offers to keep the two screenshots and prefills every answer from the saved row.

Every question takes a flag, so the same command scripts. With `--yes` nothing is asked: pass `--seen`, `--query`, `--assistants`, `--rivals`, `--page` and `--why`, and only the screenshots are inferred from the two newest files.

```
reachwell capture [--prospect <id>] [--query <q>] [--assistants <list>] [--seen no|yes]
                  [--rivals ...] [--page ...] [--why ...] [--ai-shot ...] [--page-shot ...]
                  [--dir <screenshot dir>] [--yes]
```

## 3. Linux quickstart (Ubuntu 24.04 LTS)

Install Go 1.27.5, Git, ffmpeg, the DejaVu Bold font, and Ollama:

```bash
curl -fsSL -o /tmp/go1.27.5.linux-amd64.tar.gz https://go.dev/dl/go1.27.5.linux-amd64.tar.gz
sudo rm -rf /usr/local/go
sudo tar -C /usr/local -xzf /tmp/go1.27.5.linux-amd64.tar.gz
printf '\nexport PATH=$PATH:/usr/local/go/bin:$HOME/go/bin\n' >> ~/.bashrc
exec bash -l

sudo apt-get update && sudo apt-get install -y git ffmpeg fonts-dejavu-core
curl -fsSL https://ollama.com/install.sh | sh
ollama pull qwen2.5:7b-instruct
```

Download `gosom/google-maps-scraper` v1.33.0, verify its SHA-256 checksum, and install its Playwright runtime once:

```bash
mkdir -p ~/.local/bin
curl -fsSL -o ~/.local/bin/google-maps-scraper https://github.com/gosom/google-maps-scraper/releases/download/v1.33.0/google_maps_scraper-1.33.0-linux-amd64
curl -fsSL -o /tmp/gmaps-checksums.txt https://github.com/gosom/google-maps-scraper/releases/download/v1.33.0/checksums.txt
(cd ~/.local/bin && grep 'google_maps_scraper-1.33.0-linux-amd64$' /tmp/gmaps-checksums.txt | sha256sum -c -)
chmod +x ~/.local/bin/google-maps-scraper
PLAYWRIGHT_INSTALL_ONLY=1 ~/.local/bin/google-maps-scraper
```

Build Reachwell with `CGO_ENABLED=0` and run through to a dry-run send:

```bash
export CGO_ENABLED=0
go build -o reachwell ./cmd/reachwell

./reachwell init
./reachwell find --category "dental clinic" --area "Indiranagar, Bengaluru" --limit 10
./reachwell enrich --limit 10
./reachwell verify --limit 10
./reachwell capture --prospect 1
./reachwell write --prospect 1
./reachwell review
./reachwell send --next
```

## 4. macOS differences (macOS 14+)

- **Package manager**: install Git, ffmpeg, and Ollama with Homebrew (`brew install git ffmpeg ollama && brew services start ollama`).
- **Go tarball**: download `go1.27.5.darwin-arm64.tar.gz` on Apple silicon (`darwin-amd64` on Intel) and add PATH to `~/.zshrc`.
- **Font path**: `/System/Library/Fonts/Supplemental/Arial Bold.ttf` (already present on macOS; nothing to install).
- **Data directory**: `~/Library/Application Support/reachwell` (screenshots and clips default under it).
- **Scheduling**: use `launchd` (`~/Library/LaunchAgents/agency.reachwell.track.plist`, `chmod 600`) instead of `systemd`. Because `launchd` cannot source a shell file, the macOS plist is the one place a password is written to disk on macOS, inside its `EnvironmentVariables` dictionary.

## 5. Sending profiles

Reachwell uses three sending profiles—`dedicated`, `agency`, and `personal`—so the dedicated domain takes the cold-outreach risk, the agency address receives the replies, and your personal mailbox is never used for cold outreach. `from_address` and `reply_to` are separate keys for that exact reason: `dedicated` sends from the dedicated domain with `reply_to` pointing at the agency inbox a person reads. Each profile carries its own `daily_cap` and `per_domain_cap` so one identity can never spend another's budget, and reads its own password pair from `REACHWELL_SMTP_PASSWORD_<NAME>` and `REACHWELL_IMAP_PASSWORD_<NAME>`. On every load, `protected_domains` is automatically derived from every profile's `from_address` and `reply_to` and persisted to `config.toml`, so the protected-domain guard covers every profile rather than only the active one.

## 6. The clip, and why it is never attached

`reachwell clip` produces three files from your screenshots: a 25-second 1080x1920 H.264 MP4, a 5-second looping 600 px wide GIF preview under 500 KB, and a 1080x1920 poster PNG. The email never attaches any of them: the HTML part embeds the GIF as a linked `<img>` pointing to the MP4 alongside a plain play link, and the `text/plain` part carries both URLs as two lines. Attachments count toward message size, and Gmail clips messages over roughly 100 KB behind a "View entire message" link—meaning an attached video turns your cold email into a message most recipients never open. Referencing the clip by URL keeps the entire `multipart/alternative` message around 11 KB (hard-capped at 60 KB), while text-only clients still receive both URLs cleanly.

The GIF is encoded from the clip's own frames first, then retried at 10 fps and 96 colours. A page of text does not fit either pass: the zoom moves every pixel every frame, so GIF delta compression has nothing to reuse, and a full text page measured 5.7 MB that way. When both passes come in over 500 KB the preview falls back to a still composition of the answer screenshot with the rivals caption sliding in, which is the clip's second scene without the zoom, and that lands around 115 KB. The cap is never raised and nothing is silently shipped over it: if the still composition is also over 500 KB, the render refuses and the MP4 stays on disk.

## 7. Safety defaults

- **20/day cap and 50 hard ceiling (per profile)**: prevents volume spikes that trigger spam filters and burn mailbox reputation.
- **One message per business website per day (max 2, skipped for freemail)**: stops you from emailing multiple people at the same company on the same day without collapsing unrelated local businesses that use `gmail.com`.
- **Append-only suppression list enforced by SQLite triggers**: guarantees that once an address or domain opts out, no bug or later run can delete or rewrite the block.
- **Required unsubscribe line and `List-Unsubscribe` / `List-Unsubscribe-Post` headers**: ensures every recipient has an unambiguous one-click opt-out that cannot be edited away.
- **Protected-domain refusal across every profile**: prevents accidental cold sends from your agency or personal domain without explicitly passing `--allow-primary-domain`.
- **Dry run by default**: ensures `reachwell send` never opens an SMTP socket unless `--live` is passed.
- **Typed confirmation (`SEND FOR REAL`) asked last**: prevents accidental live sends from shell history while never making you type the phrase before cheap cap/window/domain checks pass.
- **Reply stop including out-of-office auto-replies**: halts outreach as soon as anyone responds or is away from their desk.

## 8. Grounding rule

No draft is saved unless every proper name, number, and competitor in it appears in that business's evidence record or business record, and any token that fails is named in the refusal.

## 9. Legal and terms of service

### Google Maps scraping

Scraping Google Maps is against Google's terms of service. The scraper (`gosom/google-maps-scraper`) is a separate program that you download and run yourself, and the risk of running it is yours to accept.

### Cold email in India

There is no Indian anti-spam statute aimed specifically at email; the telecom rules (TCCCPR 2018) cover calls and SMS, not email.

The Digital Personal Data Protection Act 2023 is the law that applies. It is consent based, it has no business-contact exemption, marketing is not one of its listed legitimate uses, and it does not apply to personal data the person made public themselves—which is the ground this tool works on, because it only ever uses addresses published on the business's own site. Its core duties, including notice, consent, rights, and penalties, begin eighteen months after the rules were notified in November 2025, so the position must be checked at the time of reading and not assumed from this paragraph. Penalties reach tens of crores of rupees.

### What Reachwell does to stay on the right side

Reachwell reads only public pages, enforces one request per second per host and at most five pages per site, imports no purchased lists, performs no LinkedIn automation, sends one message at a time after human review, includes an unsubscribe line in every message, maintains a suppression list that cannot be cleared, and refuses to render any video for a business that already appears in the AI answer.

Take your own advice on this: you sell visibility advice to local businesses for a living, so do not do anything with this tool that you would not defend publicly to a client.

## 10. Requirements

- **Phase 1**: Go `1.27.5` (`CGO_ENABLED=0`), Git.
- **Phase 2**: `gosom/google-maps-scraper` `v1.33.0` and its Playwright browser runtime.
- **Phase 3**: nothing new.
- **Phase 4**: nothing new (you capture the screenshots yourself; `reachwell capture` does the rest).
- **Phase 5**: Ollama with `qwen2.5:7b-instruct`.
- **Phase 6**: `ffmpeg` 6.1.1+ (`ffprobe`) and one TrueType font file (`DejaVuSans-Bold.ttf` on Ubuntu, `Arial Bold.ttf` on macOS).
- **Phase 7**: SMTP host, username, and `REACHWELL_SMTP_PASSWORD_<NAME>`.
- **Phase 8**: IMAP host and `REACHWELL_IMAP_PASSWORD_<NAME>`.

## 11. Configuration

Data directory: `~/.config/reachwell` on Linux, `~/Library/Application Support/reachwell` on macOS.

Environment variables read: `REACHWELL_SCRAPER_PATH`, `REACHWELL_DATA_DIR`, `REACHWELL_LLM_API_KEY` (or `llm_api_key_env`), and per-profile `REACHWELL_SMTP_PASSWORD_<NAME>` / `REACHWELL_IMAP_PASSWORD_<NAME>`.

Global keys:

```text
key                  type      default                        controls
data_dir             string    os.UserConfigDir()/reachwell   config, db, runs, screenshots, clips
db_path              string    <data_dir>/reachwell.db        SQLite file
scraper_path         string    ~/.local/bin/google-maps-scraper  scraper binary
scraper_depth        int       3                              -depth (max 10)
scraper_concurrency  int       2                              -c (max 4)
timezone             string    Asia/Kolkata                   sent_on, send window, caps
active_profile       string    dedicated                      default profile
protected_domains    []string  derived from all profiles      domains refused without --allow-primary-domain
unsubscribe_address  string    (none)                         List-Unsubscribe address
writer_mode          string    llm                            llm or template
llm_base_url         string    http://127.0.0.1:11434/v1      OpenAI-compatible endpoint
llm_model            string    qwen2.5:7b-instruct            model name
llm_api_key_env      string    REACHWELL_LLM_API_KEY          env var for optional bearer key
llm_timeout_seconds  int       120                            HTTP timeout (10..600)
screenshot_dir       string    <data_dir>/screenshots         screenshot directory
clip_out_dir         string    <data_dir>/clips               MP4/GIF/poster output dir
clip_public_base_url string    (none)                         public base URL for clip links
clip_font_path       string    platform default               absolute path to drawtext font
ffmpeg_path          string    ffmpeg                         ffmpeg executable
dry_run              bool      true                           dry run default
send_window_start    string    09:30                          earliest local send time
send_window_end      string    18:30                          latest local send time
weekdays_only        bool      true                           refuse weekend live sends
min_gap_seconds      int       60                             minimum seconds between live sends
```

Per-profile (`[[profile]]`) keys:

```text
key                  type      default      controls
name                 string    (none)       lowercase letters, digits, hyphens; env suffix
from_address         string    (none)       From address
from_name            string    (none)       display name and clip end card
reply_to             string    from_address Reply-To address
smtp_host            string    (none)       SMTP server
smtp_port            int       587          SMTP port
smtp_security        string    starttls     starttls, tls, or none
smtp_username        string    (none)       SMTP/IMAP username
imap_host            string    (none)       IMAP server
imap_port            int       993          IMAP port (TLS)
imap_mailbox         string    INBOX        IMAP mailbox
daily_cap            int       20           per-profile daily cap (clamped to 50)
per_domain_cap       int       1            per-business-host daily cap (clamped to 2)
```

## 12. Commands and schedules

```text
reachwell init
reachwell doctor     [--profile <name>]
reachwell status     [--profile <name>]
reachwell find       --category <cat> --area <area> [--limit 40] [--print-command]
reachwell enrich     [--limit 25]
reachwell verify     [--limit 25] [--probe-from <addr>]
reachwell capture    [--prospect <id>] [--yes] [--query ... --assistants ... --seen ... --rivals ... --page ... --why ... --ai-shot ... --page-shot ... --dir ...]
reachwell evidence   set --prospect <id> --query <q> --assistants <list> --seen no|yes [--rivals ... --page ... --why ... --ai-shot ... --page-shot ...]
reachwell evidence   show --prospect <id>
reachwell write      --prospect <id> | --pending [--mode llm|template]
reachwell clip       --prospect <id> [--check]
reachwell review     [--list]
reachwell send       --prospect <id> | --next [--profile <name>] [--live] [--allow-primary-domain]
reachwell track      [--dry-run] [--profile <name>]
reachwell contacts   --prospect <id>
reachwell suppress   --email <addr> [--reason manual] [--note <text>]
```

Global flags: `--config <path>`, `--json`, `--version`.

### Linux schedule (systemd user timer)

Write `~/.config/systemd/user/reachwell-track.service` and `~/.config/systemd/user/reachwell-track.timer`:

```ini
# ~/.config/systemd/user/reachwell-track.service
[Unit]
Description=Reachwell reply check

[Service]
Type=oneshot
EnvironmentFile=%h/.config/reachwell/env
ExecStart=%h/go/bin/reachwell track
```

```ini
# ~/.config/systemd/user/reachwell-track.timer
[Unit]
Description=Run the Reachwell reply check every 15 minutes

[Timer]
OnBootSec=5min
OnUnitActiveSec=15min
AccuracySec=1min

[Install]
WantedBy=timers.target
```

```bash
systemctl --user daemon-reload
systemctl --user enable --now reachwell-track.timer
loginctl enable-linger "$USER"
systemctl --user list-timers reachwell-track.timer
# Remove: systemctl --user disable --now reachwell-track.timer
```

### macOS schedule (launchd agent)

Write `~/Library/LaunchAgents/agency.reachwell.track.plist` (`chmod 600`, including an `EnvironmentVariables` dict with `REACHWELL_IMAP_PASSWORD_*` and `REACHWELL_SMTP_PASSWORD_*` since launchd does not source shell files):

```bash
chmod 600 ~/Library/LaunchAgents/agency.reachwell.track.plist
launchctl bootstrap gui/"$(id -u)" ~/Library/LaunchAgents/agency.reachwell.track.plist
launchctl print gui/"$(id -u)"/agency.reachwell.track | head -20
# Remove: launchctl bootout gui/"$(id -u)"/agency.reachwell.track
```

## 13. Docker

The included `Dockerfile` builds a static `CGO_ENABLED=0` Linux binary inside `alpine:3.20` with `ffmpeg` and `ttf-dejavu` for anyone who wants a containerized build, but `find` requires `google-maps-scraper`'s Playwright browser runtime on a real network and `review` opens an interactive local editor, so Docker is not the supported runtime path.

## 14. Credits

- [gosom/google-maps-scraper](https://github.com/gosom/google-maps-scraper) (`v1.33.0`) for local business listings.
- [reacherhq/check-if-email-exists](https://github.com/reacherhq/check-if-email-exists) for the in-process SMTP RCPT verification approach.
- [Ollama](https://ollama.com) and `qwen2.5:7b-instruct` for local email drafting.
- Go dependencies (pinned): `modernc.org/sqlite`, `github.com/spf13/cobra`, `github.com/charmbracelet/bubbletea`, `github.com/wneessen/go-mail`, `github.com/emersion/go-imap/v2`, `github.com/BurntSushi/toml`, `golang.org/x/net`.
