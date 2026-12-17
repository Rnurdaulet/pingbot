# pingbot

[![CI](https://github.com/Rnurdaulet/pingbot/actions/workflows/ci.yml/badge.svg)](https://github.com/Rnurdaulet/pingbot/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/Rnurdaulet/pingbot)](https://github.com/Rnurdaulet/pingbot/releases)
[![License: MIT](https://img.shields.io/badge/license-MIT-green.svg)](LICENSE)
![Go](https://img.shields.io/badge/go-1.26-blue)

HTTP uptime checks → Telegram alerts. Single Go binary, YAML config, and a small built-in web UI. Sit it behind Caddy/nginx/Traefik.

- Anti-flap thresholds, `up` / `down` / `degraded` (slow or certificate expiring)
- Reminders while a target stays down, flap detection, alerts queued and retried when Telegram is unreachable
- Own-network check: if pingbot's host is offline, targets are not marked DOWN
- Web UI: monitors with 24h uptime bars, latency charts, incidents, add/edit/pause from the browser, optional public status page
- SQLite or Postgres, optional healthchecks.io heartbeat so you notice if pingbot itself dies

## Run

**Server without source** (prebuilt GHCR image only): copy [deploy/standalone/](deploy/standalone/) — compose, `config` / `.env` examples, Caddy snippet. See that folder's README.

**From this repo** (build locally):

```bash
cp config.example.yaml config.yaml
cp .env.example .env
# edit both, then:

docker network create proxy   # once
docker compose up -d --build
```

Or use the image: `image: ghcr.io/rnurdaulet/pingbot:latest` and drop `build: .`.

Without Docker: `go build -o pingbot ./cmd/pingbot && ./pingbot -config config.yaml`, or grab a binary from [Releases](https://github.com/Rnurdaulet/pingbot/releases).

`curl http://localhost:8080/healthz` → `ok` (uncomment `ports` in compose if you are not using a proxy).

No reverse proxy on the box? Use the Caddy overlay (TLS via Let's Encrypt):

```bash
DOMAIN=status.example.com docker compose -f docker-compose.yml -f docker-compose.caddy.yml up -d
```

## Web UI

Open pingbot's address in a browser. The first visit asks for a **setup token**: pingbot prints it once at start while no account exists.

```bash
docker logs pingbot 2>&1 | grep setup_token
```

Create the admin with it; more users can be added under Settings. Then:

- **Monitors**: one line on top says whether everything is up and whether alerts reach Telegram; down monitors come first with the reason. Targets created in the UI are stored in the database and can be edited or deleted.
- **Monitors from `config.yaml`** are marked `config`. URL, method, headers and name stay in the file. Check and alert settings (interval, timeout, slow limit, cert warning, thresholds, reminders) can be changed in the UI: the change is stored in the database, wins over the file, and "Reset to config.yaml" removes it. The file itself is never rewritten.
- **Monitor page**: uptime 24h / 7d / 30d, latency chart (1h–30d), incidents, recent checks, "Check now".
- **Incidents**, **Mute alerts** (up to 7 days), **Status page**, **Settings** (password, users, effective config).
- **Telegram alerts** (Settings): the chat to alert, which alerts to send (down, recovered, slow, certificate, reminders, flapping) and a test message. Stored in the database and wins over `telegram.chat_id`; the bot token stays in the config.
- **Languages**: English, Russian, Kazakh. Picked from the browser, switchable in the top bar.
- **Status page** (off by default): `/status` shows the monitors you pick, under public names you choose. URLs and error texts are never shown.

The UI has no external dependencies (no CDN, no build step) and uses relative URLs, so it works at the root of a domain or under a path prefix stripped by the proxy — see [deploy/nginx](deploy/nginx/nginx.conf) and [deploy/caddy](deploy/caddy/Caddyfile). Behind a proxy set `server.trust_proxy: true`. Turn the UI off with `server.ui: false`.

## Monitor types

- **HTTP(S)**: status code, optional keyword or JSON value check, latency and certificate expiry.
- **TCP**: connects to `host:port` (databases, mail, SSH).
- **Push**: for cron jobs and backups that can't be polled. The job calls `GET` or `POST /api/push/<token>` every `interval`; an interval without a call counts as a failed check, so `fail_threshold` missed intervals raise DOWN. `?status=down&msg=...` reports a failure right away. The push URL works with the web UI off; keep it secret.

```bash
0 3 * * * /usr/local/bin/backup.sh && curl -fsS https://pingbot.example.com/api/push/<token>
```

## Config

See [config.example.yaml](config.example.yaml). `${VAR}` expands from the environment.

| Field | Default | Notes |
|---|---|---|
| `method` | `GET` | |
| `expect_status` | `[200]` | |
| `follow_redirects` | `true` | unset + 3xx in `expect_status` → `false` |
| `interval` / `timeout` | `30s` / `5s` | |
| `type` | `http` | `http`, `tcp` (`url: host:port`) or `push` (see below) |
| `keyword` / `keyword_absent` | off | http: the body (first 1 MB) must contain the text; with `keyword_absent: true` it must not |
| `json_path` / `json_value` | off | http: the JSON value at a dotted path (`data.items.0.state`) must equal `json_value` (compared as text); without `json_value` the path only has to exist |
| `push_token` | — | push: the secret in `/api/push/<token>`, 16+ chars |
| `max_latency_ms` | off | slower → `degraded` |
| `ssl_warn_days` | `14` for https | cert within N days → `degraded`, expired → `down`; `0` = off |
| `fail_threshold` / `ok_threshold` | `3` / `2` | anti-flap |
| `remind_every` | `6h` | repeat the DOWN alert while it lasts; `0s` = off |

Under `defaults:` you can also set `ssl_warn_days`, `remind_every`, `flap_threshold` (`6`) and `flap_window` (`1h`). Unknown keys are reported as warnings at start. Targets created in the UI must use an interval of at least 5s and a timeout of at most 60s.

### Telegram setup

1. Open [@BotFather](https://t.me/BotFather) → `/newbot` → copy the token into `TELEGRAM_BOT_TOKEN`.
2. Add the bot to your alerts group. For a private group also send any message to the group so the bot sees an update.
3. Get the group `chat_id`:

```bash
curl -s "https://api.telegram.org/bot<TOKEN>/getUpdates" | jq '.result[].message.chat.id'
```

Group ids are negative (`-100...` for supergroups) — copy the value including the minus into `TELEGRAM_CHAT_ID`. If the output is empty, send another message to the group and retry, or check that the bot was actually added.

4. Verify before the first run:

```bash
curl -s -X POST "https://api.telegram.org/bot<TOKEN>/sendMessage" \
  -d chat_id=<CHAT_ID> -d text="pingbot test"
```

The message should appear in the group. Note: by default bots in groups have "privacy mode" on — pingbot only sends messages, so this does not matter for alerts.

On start pingbot also sends a Telegram summary with each target and last-known status from the DB (`telegram.startup_notify`, default on). Set `require_on_start: true` to exit if that send fails.

In the alerts chat you can also ask the bot (no domain needed):

- `/status` — current status per target  
- `/stats` (or `/history`) — uptime for 24h / 7d / 30d  
- `/incidents [N]` — last N downs (default 10)  
- `/check <target>` — live HTTP check now  
- `/info` — config summary (tokens/auth redacted)  
- `/mute 1h` / `/unmute` — silence alerts during maintenance  
- `/help` — command list  

Commands are registered via `setMyCommands` (shown in Telegram’s menu). Alerts use HTML (`<b>name</b>`). DOWN alerts include inline buttons **Check** and **Mute 1h**.

Only messages from `TELEGRAM_CHAT_ID` are answered. Mute suppresses Telegram alerts only; checks and DB history keep running.

### Heartbeat

Put a [healthchecks.io](https://healthchecks.io) ping URL in `HEARTBEAT_URL`.

Deploy pack: [deploy/standalone/](deploy/standalone/). Proxy snippets: [deploy/](deploy/). Compose does not publish `8080` — only the `proxy` network.

## Storage

```yaml
storage:
  driver: sqlite          # or postgres
  path: data/pingbot.db   # sqlite
  # dsn: ${DATABASE_URL}  # postgres
  retention: 720h         # per-check history for charts, default 30 days
```

## Stats

`GET /api/stats` — status + uptime for 24h / 7d / 30d. If `PINGBOT_API_TOKEN` is set:

```bash
curl -s -H "Authorization: Bearer $PINGBOT_API_TOKEN" http://localhost:8080/api/stats | jq
```

## Security

Config is trusted (the checker will hit any URL you give it, including internal ones). Every UI user can do the same, so only give accounts to people you would give the config file.

- Passwords are stored as PBKDF2-SHA256 hashes; sessions are random tokens kept hashed in the database, in an `HttpOnly`, `SameSite=Strict` cookie (`Secure` over https).
- Login is rate limited per address and per username; state-changing requests need a custom header (CSRF protection); a strict Content-Security-Policy and `X-Frame-Options: DENY` are sent.
- Secrets in URLs, headers and the bot token are masked in logs, alerts and the UI. Targets from `config.yaml` never show their headers or body in the UI.
- `/api/stats` is open unless `PINGBOT_API_TOKEN` is set (a signed-in UI session also works).

Details: [SECURITY.md](SECURITY.md).

## Publishing checklist (maintainer)

One-time steps after creating the GitHub repo:

1. `git remote add origin git@github.com:Rnurdaulet/pingbot.git && git push -u origin main`
2. Settings → Security: enable **Private vulnerability reporting**
3. Add topics: `go`, `monitoring`, `uptime`, `telegram`, `sqlite`
4. `git tag v0.1.0 && git push --tags` — Actions builds binaries (GoReleaser) and the multi-arch image to GHCR

## License

MIT — see [LICENSE](LICENSE). Contributions welcome; see [CONTRIBUTING.md](CONTRIBUTING.md).
