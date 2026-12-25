# 0019: what makes open sign-up safe (V5, minus the deploy)

Plan V5 said sign-up opens only with email verification, rate limits, a locked
refresh and backups. All four, and what was left out:

- **Email verification.** A 6-digit code at sign-up, reusing the password-reset
  table (new `purpose` column) so TTL, attempt ceiling, throttle and hashing are
  the same tested code. The access token carries `ev`; `AuthInject` answers 403
  `email_unverified` outside `/auth/` while it is false, so no per-request DB
  read. The web client refreshes after verifying to get a verified token.
  - Google sign-in counts as verified. Linking Google to an **unverified**
    password account drops that password and its sessions: otherwise someone who
    registered your address first keeps a way in after you claim it.
  - A completed password reset also verifies (the code proved the mailbox).
  - Rows from before migration 008 are marked verified; v2 was never deployed.
- **Rate limits.** 10 POSTs a minute per IP and path on the seven unauthenticated
  or email-sending auth routes, fixed window, in memory. Caddy now overwrites
  `X-Real-IP` and strips `True-Client-IP`, or chi's RealIP would let a client
  pick its own IP. One replica only; Redis or Caddy's limiter if that changes.
- **Refresh lock-down.** No cron token after all: the hourly in-process job now
  refreshes FX and prices, so nothing external has to call the endpoints. The
  manual buttons stay, behind one 5-minute per-server cooldown (429).
- **Backups.** `docker/backup.sh` from host cron: `pg_dump -Fc`, 14 days kept,
  `rclone copy` off the box when `BACKUP_REMOTE` is set. Restore steps in
  `docs/deploy.md`. Waiting on a bucket (R2 or B2).

Not done: per-account login lockout (argon2 cost plus the per-IP limit covers
one person's scale), CAPTCHA, disposable-email blocking. The deploy itself waits
on a VPS, domain and Resend sending domain.
