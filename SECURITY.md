# Security

Report vulnerabilities privately (GitHub Security Advisories once published, or contact the maintainer). Don't open a public issue.

## Trust model

- **`config.yaml` is trusted.** The checker requests whatever URLs you configure, including localhost / metadata / private nets. Restrict who can edit config and `.env`.
- **`/api/stats` leaks target names and incident details.** Set `server.api_token` (`PINGBOT_API_TOKEN`) or lock it down at the proxy. `/healthz` can stay open.
- **Web UI users are as trusted as the config.** Any signed-in user can add targets, so they can make pingbot request internal URLs. All users have the same rights. Turn the UI off with `server.ui: false` if you do not need it.
- **First account:** while no user exists, pingbot logs a one-time setup token; only someone who can read the log can create the admin. Read it right after the first start.
- **Public status page** is off by default and shows only the names you choose plus up/down and uptime.
- Behind a proxy, set `server.trust_proxy: true` so login rate limiting uses the real client address. Without a proxy leave it off: the header could be forged.
- **No TLS in pingbot itself** — put a reverse proxy in front; don't expose `:8080`.
- Alert text may include hostnames / TLS errors; treat the Telegram chat as trusted.
- Use `sslmode=require` for Postgres in production. Never commit `.env`.
