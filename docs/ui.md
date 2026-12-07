# Settings in the web UI

The fields of the settings pages. The UI shows these descriptions in the hints (?) next to the fields. Environment variables are in [Configuration](configuration.md).

## Projects

A project is one service (backend, frontend, worker) with its own DSN. Deleting a project stops its DSN at once (its apps get 403, as for an unknown project, since its DSN is gone; what they sent just before is not stored) and frees its name; users and notification connections lose it until a restore; its data is kept until it is purged, so an admin can restore it ([Deleted projects](#deleted-projects)). Only admins delete and restore projects.

| Field | |
|---|---|
| Color | The color of the project's badge in lists and emails. |
| DSN | The address the app's Sentry SDK sends to. Safe to put in browser code: it only allows sending to this project. Reset DSN on the Installation page gives a new one and stops the old one; the project shows as connected again once an app sends with the new one. |
| Paused | While paused, nothing the project's apps send is stored or notified. |
| Logs | Log levels to store; others are dropped. Errors of every level are always stored. |
| Disk share | The part of MAX_DATABASE_SIZE the project may take. When it reaches 90% of it, the project's own least useful data ([Retention](configuration.md#retention)) is deleted down to 70% of its share, so a flood in one project does not push out the others. 100% means no limit of its own. Only admins change it. |
| Allowed domains | Sites whose browsers may send to the project, e.g. `https://app.example.com` or `https://*.example.com`. Empty: any site. Backend apps are not checked. |
| History kept | The oldest record of each kind still stored. When the database is full, the least useful data goes first ([Retention](configuration.md#retention)). |
| Dropped | The logs and events not stored, or held back by the app's SDK, since the first of them, kept across restarts until none is dropped for 7 days. A project that only had whole requests refused (too large, unreadable, not received whole, server busy) shows only the last 24 hours. Under the storage bar, the same for all projects you see together, since the earliest of them. |
| Dropped by reason | What was sent in the last 24 hours and not stored, by reason (below). Resets on restart. |

## Deleted projects

Admins see the deleted projects under the list until their data is purged. Their issues, logs and delivery log stay visible meanwhile to users who see every project (users lose the project at the delete), the project shown as "name (deleted)".

| Field | |
|---|---|
| Deleted | When the project was deleted. Users and notification connections lost it then. |
| Purged | When its issues, events and logs are deleted for good, unless the database fills up first: then deleted projects' data goes before any other ([Retention](configuration.md#retention)). |
| Size | The data it still holds. |
| Restore | Brings the project back with its data, its DSN and its place in the users and notification connections that had it; a connection the delete turned off is turned on again unless it was changed meanwhile (an unsubscribe too). Its old DSN works again: reset it on the Installation page if it leaked. When another project took its name meanwhile, it asks for a new one. |

## Dropped

Why something sent was not stored.

| Reason | |
|---|---|
| rate limit | Over `RATE_LIMIT_EVENTS_PER_MINUTE` or `RATE_LIMIT_LOGS_PER_MINUTE`; the SDK pauses until the minute ends. |
| over its part of the queue | The queue was filling up and the project held its part of it ([Ingest](configuration.md#ingest)), so one flooding project does not hold back the others. |
| queue full, storing behind | The whole queue was full: the server receives faster than it stores ([Ingest](configuration.md#ingest)). |
| database full, the cleanup catching up | The data reached `MAX_DATABASE_SIZE` before the cleanup freed room; logs stop first, errors a little later. |
| server busy | Too many requests being read at once, the database failing, or the server stopping. |
| too large | A request over the size a request may have. |
| unreadable | Not a Sentry envelope, or a body that cannot be decoded. |
| not received whole | The body arrived too slowly, or the app hung up. |
| held back by the SDK during a rate limit | The SDK reported it dropped these while the server told it to pause. |
| the SDK's queue was full | The SDK reported it dropped these because its own send queue was full. |

## Notifications

A connection sends new issues, and issues that came back, to an email address, a Telegram chat or a Slack channel. It sends at most 5 a minute for each project; the rest come as one summary ("backend: 120 more issues in the last 1 minute").

It also tells when a project's data was dropped (first time in 24 hours) and when the cleanup deleted data. With PUBLIC_URL set, each notification email has a link to unsubscribe, which pauses every connection that sends to that address.

| Field | |
|---|---|
| Type | Email needs a mail server (SMTP_HOST). Telegram and Slack need only their tokens. |
| Email address | Gets a 6-digit code first; nothing is sent until the code is entered. |
| Telegram bot token | The token @BotFather gives for your bot. Add the bot to the chat. |
| Chat ID | The chat the bot writes to: a number (negative for groups) or @channel_name. To find it, write a message in the chat and press Find chat ID. |
| Incoming webhook URL | A Slack incoming webhook. Mattermost and Rocket.Chat webhooks work too. |
| Slack bot token | Instead of a webhook: a bot token (xoxb-…) with the chat:write scope. The bot also puts a prompt for a coding agent in a thread under each error. |
| Channel ID | The channel the Slack bot posts to (C0123456789, at the bottom of the channel details). Invite the bot first. |
| Projects | Projects whose issues are sent. All projects includes ones added later. |
| Levels | Levels that are sent; a new connection sends fatal and error. Events of other levels are still stored. |
| Active | Off: nothing is sent. |
| Include Open issue link | Adds a link to the issue page (needs PUBLIC_URL). Off by default for chats, which people outside the team may read. |

## Users

- An admin changes every other user.
- A user sees only the users of the role user they share a project with. They change those users' access to their own projects, and the name, role, password or deletion only when they have all of that user's projects.
- Everyone changes their own name and password on the **Account** page.

The user's page, and the Account page for yourself, also shows their sessions, the newest 100 sign-ins and the newest 100 refused attempts. A session can be disconnected there (not the one you use), and a linked Google account unlinked: its sessions end and Google links again only after a sign-in with the password. On another user's page only when you have all of their projects.

| Field | |
|---|---|
| Email | The login. Set once, when the user is added; for another one, delete the user and add a new one. |
| Role | What the user may do. An admin gives admin or user; a user gives user only. |
| Projects | Projects the user sees, in the UI and through their coding agents. Only for the role user: an admin sees every project. All projects includes ones added later. |

## Audit log

Every change made in the UI, by a coding agent or through the REST API: when, who, from which IP address, what record and which fields changed (before and after). Entries are never deleted.

Recorded: issue statuses and deletes, deleted logs, projects (restores of deleted ones too; their automatic deletion later is not), notification connections, users (added, changed, password reset, deleted, sessions ended, Google unlinked, agents disconnected). Not recorded: changes to your own account, test messages and failed attempts. Passwords and tokens are never stored; a changed one shows as `[replaced]`. A DSN reset keeps the old and the new DSN. A request that changed several records (a bulk resolve) is one entry with the list of its records.

An admin sees every entry. A user sees the entries of their projects; changes made by people they do not see on the Users page (admins, users of other projects) show only as "Admin" or "User", without email or IP.
