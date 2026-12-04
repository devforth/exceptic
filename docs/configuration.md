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
| `GOMEMLIMIT` | 75% of the container's memory limit, else `200MiB` | Memory the server tries to stay under, in Go's units (`384MiB`, `1GiB`; `MB` and `GB` are refused). The start logs the value and where it came from. |
| `LOG_FORMAT` | `auto` | `auto` (colored in a terminal, logfmt elsewhere), `pretty`, `text` or `json`. |

## Projects

Projects are added on the Projects page (or by a coding agent with `create_project`), one per service: backend, frontend, worker. Each gets a random id, the number at the end of its DSN.

## Access

| Variable | Default | |
|---|---|---|
| `ADMIN_EMAIL` | `exceptic` | Login for setting up the first admin: an email, up to 254 characters. |
| `ADMIN_PASSWORD` | `exceptic` | Any password up to 256 characters. While there is no admin, log in with `ADMIN_EMAIL` and this password to create the first admin with your own email and password. After that both are ignored. On a server others can reach, set your own: until the first admin exists, whoever logs in with these sets it up. |
| `SESSION_LIFETIME` | `1d` | How long a login lasts. |
| `GOOGLE_CLIENT_ID` | | With `GOOGLE_CLIENT_SECRET` and `PUBLIC_URL`: [Sign in with Google](deployment.md#sign-in-with-google). |
| `GOOGLE_CLIENT_SECRET` | | The secret of that Google client. |
| `API_TOKEN` | | Token for the [REST API](api.md), at least 32 characters (`openssl rand -hex 32`). Without it the REST API is off. |
| `ALLOWED_IPS` | any | Addresses or networks (`203.0.113.7,10.0.0.0/8`) that may open the UI, REST API and MCP. Apps can always send errors. |
| `TRUSTED_PROXIES` | the proxy on this machine, with an https `PUBLIC_URL` | Reverse proxies whose `X-Forwarded-For` gives each person's address, for the login limit and `ALLOWED_IPS`. Not needed for a proxy on the host itself, compose.yml's Caddy included, when `PUBLIC_URL` is https (a proxy in a container of its own needs it); `cloudflare` reads `CF-Connecting-IP` from Cloudflare's networks, beside the proxies listed and instead of the default; `none` trusts no proxy. When to set it: [Other setups](deployment.md#other-setups). |

## Ingest

| Variable | Default | |
|---|---|---|
| `RATE_LIMIT_EVENTS_PER_MINUTE` | `10000` | Errors a project may send per minute. Over it the app pauses sending errors until the minute ends. `0` = no limit. |
| `RATE_LIMIT_LOGS_PER_MINUTE` | `10000` | Logs a project may send per minute. Keep it at least `100`, the most logs the JavaScript SDK sends at once. `0` = no limit. |
| `RECORD_LOG_LEVELS` | `all` | Log levels to store: `fatal`, `error`, `warn`, `info`, `debug`, `trace`, or `all`/`none`. A project can choose its own. Errors of every level are always stored. |

What the server accepted waits in a queue until it is stored: in memory, up to 25% of the memory limit (`GOMEMLIMIT`) but no more than the limit leaves after the server's fixed buffers (176 MB: requests being read, envelopes being parsed, the database's cache and write buffers), and at least 20 MB: 24 MB at the default `200MiB`, 96 MB with `--memory 512m`. What does not fit goes to disk, up to 30% of `MAX_DATABASE_SIZE`, except while a compaction holds new writes. A stop writes what is in memory to disk, and it is stored at the next start; what was already being stored gets 15 more seconds, and what is not stored by then is lost (counted as dropped); a killed process (or one out of memory) loses what was in memory, and a power loss or an OS crash also loses up to a second of what was stored (writes reach the disk once a second). Once the queue (memory and disk) is 50% full, each active project (connected or holding data, not paused) may fill only its part of it: the queue split by disk share and multiplied by 1.5: 2 projects at 100% may take 75% each, 4 take 37.5%, a project at 50% half as much as one at 100%. Every active project keeps at least 5% of the queue. A project over its part is told to wait (429) while the others are still accepted; while a compaction holds new writes, the parts are of the queue in memory. A refused app waits as long as the server takes, at the rate it stored lately, to store what must make room for the envelope (a project over its part at its part of that rate): 1 to 30 seconds, 10 when nothing was stored in the last 10 seconds, and at least 10 while a compaction holds new writes.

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
| `SECRET_KEY` | generated | At least 32 characters (`openssl rand -hex 32`). Encrypts chat tokens and signs the Unsubscribe links of emails and the browsers users logged in from. Without it a key is created in `DATA_DIR/secret.key`. Do not lose or change it: saved chats would stop working, links in emails already sent would fail, and every browser would count as new for the login limit. |
| `SMTP_HOST` | | Mail server, without the port. |
| `SMTP_PORT` | `587` | Port 465 uses TLS, others STARTTLS. |
| `SMTP_USERNAME`, `SMTP_PASSWORD` | | SMTP login. |
| `EMAIL_FROM` | | Sender address. Required with `SMTP_HOST`. |
| `NOTIFY_RETRY_FOR` | `1d` | How long an undelivered message is retried (2s, 10s, 30s, … then hourly). |
| `NOTIFY_KEEP_SENT` | `1d` | How long sent messages stay in the delivery log. |
| `NOTIFY_KEEP_FAILED` | `30d` | How long failed messages stay there. |

## Retention

Nothing is deleted by age: data stays until the database nears its size limit; only events turning a month old are thinned (below).

| Variable | Default | |
|---|---|---|
| `MAX_DATABASE_SIZE` | `2GB` | When the data reaches 90% of it, the least useful data is deleted until it is at 70%. If apps send faster than that, new logs are refused from 100% and new errors from 105%, until the cleanup catches up. Under a flood the files exceed it for a while (deleted data not yet compacted), so give the disk more ([Resources](deployment.md#resources)). At least `500MB`. |
| `COMPACTION_HOLDS_INGEST` | `1` | While a compaction runs, new data waits in the queue (429 once it is full) and is stored when it ends. A compaction starts after a few seconds without new data (the one after a cleanup pauses between its parts when data comes again), unless the files pass 1.25 times `MAX_DATABASE_SIZE`. `0` lets new data be stored meanwhile; under a steady flow the compaction then goes on for as long as data comes, and the cleanup waits for it. |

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

- Events turning a month old keep the error and stack trace and lose the rest (breadcrumbs, request, tags), whatever the size.
- An issue stores at most 10 events a minute; the rest are only counted.
- A log message repeated many times keeps its newest 10 copies.
- The [audit log](ui.md#audit-log) is never deleted.
- A project can have its own **Disk share** (its settings page): it then loses its own data first when it reaches it.
