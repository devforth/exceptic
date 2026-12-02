# Configuration

All settings are environment variables. A wrong value stops the server at start with a message naming it. Lists are comma-separated; durations look like `30d`, `12h`, `90m`.

For local development copy [.env.example](../.env.example) to `.env.local`.

## Server

| Variable | Default | |
|---|---|---|
| `APP_NAME` | `Exceptic` | The name shown in the UI, emails and to coding agents. Up to 60 characters. |
| `PORT` | `8000` | Port to listen on. |
| `DATA_DIR` | `./data` (`/data` in the image) | Where the data is kept. Put it on a volume. |
| `PUBLIC_URL` | | The address users and apps reach the server at, e.g. `https://errors.example.com`. Used in DSNs, links in notifications and the MCP address. With `https://` the login works only over HTTPS. |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error`. `debug` logs every request and why an envelope was rejected. |
| `GOMEMLIMIT` | 75% of the container's memory limit, else `200MiB` | Memory the server tries to stay under. The start logs the value and where it came from. |
| `LOG_FORMAT` | `auto` | `auto` (colored in a terminal, logfmt elsewhere), `pretty`, `text` or `json`. |

## Projects

Projects are added on the Projects page (or by a coding agent with `create_project`), one per service: backend, frontend, worker. Each gets a random id, the number at the end of its DSN.

## Access

| Variable | Default | |
|---|---|---|
| `ADMIN_EMAIL` | `admin` | Login for setting up the first admin: an email, up to 254 characters. |
| `ADMIN_PASSWORD` | | 12 to 256 characters. While there is no admin, log in with `ADMIN_EMAIL` and this password to create the first admin with your own email and password. After that both are ignored. |
| `SESSION_LIFETIME` | `1d` | How long a login lasts. |
| `GOOGLE_CLIENT_ID` | | With `GOOGLE_CLIENT_SECRET` and `PUBLIC_URL`: [Sign in with Google](deployment.md#sign-in-with-google). |
| `GOOGLE_CLIENT_SECRET` | | The secret of that Google client. |
| `API_TOKEN` | | Token for the [REST API](api.md), at least 32 characters (`openssl rand -hex 32`). Without it the REST API is off. |
| `ALLOWED_IPS` | any | Addresses or networks (`203.0.113.7,10.0.0.0/8`) that may open the UI, REST API and MCP. Apps can always send errors. |
| `TRUSTED_PROXIES` | the proxy on this machine, with an https `PUBLIC_URL` | Reverse proxies whose `X-Forwarded-For` gives each person's address, for the login limit and `ALLOWED_IPS`. Not needed for a proxy on the same machine; `none` trusts no proxy. When to set it: [Other setups](deployment.md#other-setups). |

## Ingest

| Variable | Default | |
|---|---|---|
| `RATE_LIMIT_EVENTS_PER_MINUTE` | `10000` | Errors a project may send per minute. Over it the app pauses sending errors until the minute ends. `0` = no limit. |
| `RATE_LIMIT_LOGS_PER_MINUTE` | `10000` | Logs a project may send per minute. Keep it at least `100`, the most logs the JavaScript SDK sends at once. `0` = no limit. |
| `RECORD_LOG_LEVELS` | `all` | Log levels to store: `fatal`, `error`, `warn`, `info`, `debug`, `trace`, or `all`/`none`. A project can choose its own. Errors of every level are always stored. |

What the server accepted waits in a queue in memory until it is stored, up to 25% of the memory limit (`GOMEMLIMIT`) and at most 75 MB, what the server stores in the 15 s a stop may take for it, a few seconds of a flood. A normal stop first stores it, for up to 15 s (`stop_grace_period: 30s` in `compose.yml`; with `docker run`, `--stop-timeout 30`); a killed process (or one out of memory) loses it. Once the queue is 50% full, each active project (connected or holding data, not paused) may fill only its part of it: the queue split by disk share and multiplied by 1.5: 2 projects at 100% may take 75% each, 4 take 37.5%, a project at 50% half as much as one at 100%. Every active project keeps at least 5% of the queue, and at least 2 MB. A project over its part is told to wait a few seconds (429) while the others are still accepted.

While a compaction runs (it starts only once nothing came and everything is stored for a few seconds), the database stores nothing new; requests are still accepted into the queue and stored once it ends.

### Size limits

These are fixed.

- A request from an app: up to 20 MB.
- **Logs:** the body 16 KB; at most 64 attributes; an attribute's value 4 KB.
- **Events:** every text 16 KB. An event still over 1 MB loses its least useful parts first (breadcrumbs beyond the newest 10, extra data, the request body, local variables); the error, its stack trace and grouping stay.

Longer values are cut and end with `…`.

## Notifications

Where notifications go is set on the **Notifications** page. Telegram and Slack need nothing here. Email needs a mail server:

| Variable | Default | |
|---|---|---|
| `SECRET_KEY` | generated | At least 32 characters (`openssl rand -hex 32`). Encrypts chat tokens. Without it a key is created in `DATA_DIR/secret.key`. Do not lose or change it: saved chats would stop working. |
| `SMTP_HOST` | | Mail server, without the port. |
| `SMTP_PORT` | `587` | Port 465 uses TLS, others STARTTLS. |
| `SMTP_USERNAME`, `SMTP_PASSWORD` | | SMTP login. |
| `EMAIL_FROM` | | Sender address. Required with `SMTP_HOST`. |
| `NOTIFY_RETRY_FOR` | `1d` | How long an undelivered message is retried (2s, 10s, 30s, … then hourly). |
| `NOTIFY_KEEP_SENT` | `1d` | How long sent messages stay in the delivery log. |
| `NOTIFY_KEEP_FAILED` | `30d` | How long failed messages stay there. |

## Retention

Nothing is deleted by age. Data stays until the database nears its size limit.

| Variable | Default | |
|---|---|---|
| `MAX_DATABASE_SIZE` | `2GB` | When the data reaches 90% of it, the least useful data is deleted until it is at 70%. If apps send faster than that, new logs are refused from 100% and new errors from 105%, until the cleanup catches up. Give the disk 1.25 times this: under a flood the files may reach that much (the data at the limit and deleted data not yet compacted) before the cleanup brings them back. At least `500MB`; `0` turns the limit off. |
| `COMPACTION_HOLDS_INGEST` | `1` | `0` lets new data be stored while a compaction runs (with `1` it waits in the queue); under a steady flow the compaction then goes on for as long as data comes, and the cleanup waits for it. |

The cleanup deletes in this order:

1. Logs older than a month.
2. Events older than a month, keeping the newest 20 of each issue.
3. Events of resolved and ignored issues, keeping the latest.
4. Logs below error, oldest first.
5. Events below error, oldest first, keeping the latest of each issue.
6. Every issue down to its newest 20 events.
7. Error and fatal logs, oldest first.
8. Events older than a week, keeping the latest of each issue.
9. Events of the last week, keeping the latest of each issue.
10. The latest event of issues not seen for a week (the issue stays in the list).
11. Whole issues, longest unseen first.

The first three always run; the rest only until the data is back at 70%. The **Cleanup history** on the Projects page shows every run. Records a deleted issue left behind, which only a bug leaves, are removed apart from the cleanup, once an hour while nothing is being received, and at least once a day.

- Events older than a month keep the error and stack trace and lose the rest (breadcrumbs, request, tags).
- An issue stores at most 10 events a minute; the rest are only counted.
- A log message repeated many times keeps its newest 10 copies.
- The [audit log](ui.md#audit-log) is never deleted.
- A project can have its own **Disk share** (its settings page): it then loses its own data first when it reaches it.
