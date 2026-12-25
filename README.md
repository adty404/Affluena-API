# Affluena-API

Affluena-API is an API-first personal finance backend. It implements native auth, profile/session settings, wallets and shared wallets, categories, tags, transactions, quick entry templates, budgeting, trackers, recurring transactions, debt/loan tracking, goals, reports, exports, alerts, notifications, activity audit, and system log inspection.

## Stack

- Go 1.26
- Gin
- PostgreSQL with pgx
- Native JWT auth
- Docker Compose

## Run Locally

```bash
cp .env.example .env
docker compose up --build
```

The API listens on `http://localhost:8080`. Migrations run automatically when `RUN_MIGRATIONS=true`.

For local Go execution without Docker:

```bash
docker compose up postgres -d
cp .env.example .env
set -a
source .env
set +a
go run ./cmd/api
```

For Windows PowerShell:

```powershell
docker compose up postgres -d
Get-Content .env | ForEach-Object {
  if ($_ -match "^\s*#" -or $_ -notmatch "=") { return }
  $name, $value = $_ -split "=", 2
  [Environment]::SetEnvironmentVariable($name.Trim(), $value.Trim(), "Process")
}
go run ./cmd/api
```

## Configuration

The application is configured via environment variables. Copy `.env.example` to `.env` and adjust as needed:

| Variable | Description | Default | Required |
|----------|-------------|---------|----------|
| `APP_ENV` | Environment (`development`, `production`) | `development` | No |
| `HTTP_ADDR` | HTTP server address | `:8080` | No |
| `DATABASE_URL` | PostgreSQL connection string | see .env.example | Yes |
| `ALLOW_INSECURE_DB` | Allow `sslmode=disable` in production (trusted same-host/Docker-network DB) | `false` | No |
| `JWT_SECRET` | JWT signing secret (min 32 chars) | - | **Yes** |
| `ACCESS_TOKEN_TTL` | Access token lifetime | `15m` | No |
| `REFRESH_TOKEN_TTL` | Refresh token lifetime | `720h` | No |
| `RUN_MIGRATIONS` | Run DB migrations on startup | `true` | No |
| `RECURRING_SCHEDULER_ENABLED` | Enable recurring transaction scheduler | `true` | No |
| `RECURRING_SCHEDULER_INTERVAL` | Scheduler check interval | `1m` | No |
| `RECURRING_SCHEDULER_BATCH_SIZE` | Occurrences attempted per tick, after every user got one | `20` | No |
| `NOTIFICATION_SCHEDULER_ENABLED` | Enable the notification scheduler (due reminders H-3/H-1 + weekly summary) | `true` | No |
| `NOTIFICATION_SCHEDULER_INTERVAL` | Notification scheduler tick interval (sends are gated + de-duped, so a frequent tick is safe) | `1h` | No |
| `CORS_ALLOWED_ORIGINS` | Allowed CORS origins (comma-separated) | `http://localhost:5173` | No |
| `TRUSTED_PROXIES` | Reverse-proxy CIDRs/IPs whose `X-Forwarded-For` is trusted for `ClientIP()` (comma-separated). Only these hops can set the client IP used by the auth rate limiter. | `127.0.0.1/8,::1/128,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16` | No |
| `API_LOG_RETENTION_DAYS` | Age (days) beyond which `api_logs` rows (full request/response payloads) are pruned by the background retention job | `30` | No |
| `API_LOG_RETENTION_INTERVAL` | How often the `api_logs` retention prune runs | `6h` | No |
| `SMTP_HOST` | SMTP server host | `sandbox.smtp.mailtrap.io` | No |
| `SMTP_PORT` | SMTP server port | `2525` | No |
| `SMTP_USER` | SMTP username | - | No |
| `SMTP_PASS` | SMTP password | - | No |
| `SMTP_FROM` | Sender email address | `noreply@affluena.com` | No |
| `APP_BASE_URL` | Public base URL of the WEB frontend, used to build links in transactional emails (e.g. the password-reset link `<APP_BASE_URL>/reset-password?token=…`) | `http://localhost:5173` | No |
| `AUTH_RATE_LIMIT_RPS` | Authentication rate limit requests per second | `5` | No |
| `AUTH_RATE_LIMIT_BURST` | Authentication rate limit burst allowance | `10` | No |

**Required Configuration:**
- `JWT_SECRET` must be set to a random string of at least 32 characters in all environments
- The application will fail to start if `JWT_SECRET` is unset, empty, too short, or uses the default placeholder

**Migration Safety Note:**
The internal migration runner (`internal/db/migrate.go`) is currently basic and sufficient for MVP/Development environments. It is forward-only (no down migrations) and serializes concurrent runners via a `pg_advisory_lock` (`migrate.go:23`). However, for Production environments it still lacks advanced safety mechanisms such as checksum validation and dirty-state handling. In particular, applied migrations are tracked by version only (`migrate.go:48`), so editing an already-applied migration file is **silently skipped** rather than detected — never modify a migration that has already run; always add a new one. It is highly recommended to integrate tools like `golang-migrate`, `goose`, `tern`, or `atlas` for production deployments.

## Verify

Run the full pre-commit/pre-push gate:

```bash
make verify
```

The verify script checks Go formatting, unit tests, `go vet`, API build, Postman JSON validity, Docker Compose rebuild, integration tests against PostgreSQL, and `/healthz`.

## Security

Hardening aligned with the OWASP Top 10 (see `affluena-api-lean-prd.md` §3.1 and `docs/system_map.md` §14):

- **Auth**: JWT alg-pinned (HS256), bcrypt password hashing, `crypto/rand` refresh/reset tokens stored as SHA-256, automatic refresh-token rotation.
- **Credential changes revoke all sessions** — `PUT /auth/password` returns a fresh token pair (clients persist it); reset-password forces re-login everywhere.
- **Account deletion requires the password** — `DELETE /auth/account` re-verifies the password (bcrypt) so a stolen access token alone cannot destroy an account; the delete cascades to every user-owned row in one transaction, killing all sessions with it.
- **Rate limiting** — per-IP on `/auth/*` (5 req/s, burst 10) and the whole authenticated API (100 req/s, burst 200) → `429`. `TRUSTED_PROXIES` restricts which hops may set `X-Forwarded-For`, so a client-forged header cannot spoof its source IP to bypass the per-IP limiter (the API only trusts the reverse proxy on the same host/network).
- **Log retention** — `api_logs` stores full request/response payloads per call; a background job prunes rows older than `API_LOG_RETENTION_DAYS` (default 30) so the table stays bounded.
- **Response headers** — `nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer`, CSP `default-src 'none'`, plus HSTS in production. CORS rejects wildcard origins when credentials are enabled.
- **Data**: CSV export defuses formula injection; auth payloads masked in logs.
- **Config fail-fast** — refuses to boot with a default/weak `JWT_SECRET`, or with `sslmode=disable` in production unless `ALLOW_INSECURE_DB=true` is set explicitly (for Postgres on the same trusted host/Docker network).
- **Dependencies** — Go toolchain pinned (`go1.26.4`); `govulncheck ./...` reports no known vulnerabilities.

## Endpoints

The current Gin router registers 108 routes including `GET /healthz`: 5 public auth routes and 102 protected API routes under `/api/v1`.

- `GET /healthz` (pings the database: `200 {"status":"ok"}` when healthy, `503 {"status":"degraded","db":"unreachable"}` when Postgres is unreachable)
- `POST /api/v1/auth/register` (also seeds onboarding defaults atomically: 8 Bahasa Indonesia default categories + a "Dompet Utama" starter wallet — see `docs/API_CONTRACT.md`)
- `POST /api/v1/auth/login`
- `POST /api/v1/auth/refresh`
- `POST /api/v1/auth/forgot-password`
- `POST /api/v1/auth/reset-password`

Protected with `Authorization: Bearer <access_token>`:

- `GET /api/v1/auth/me`
- `PUT /api/v1/auth/account`
- `DELETE /api/v1/auth/account` (permanent account deletion: requires `{ "password" }` re-entry, wipes all user data, returns 204 — see `docs/API_CONTRACT.md`)
- `PUT /api/v1/auth/password`
- `GET /api/v1/auth/sessions`
- `DELETE /api/v1/auth/sessions/:session_id`

### Dashboard, Reports, Export, Activity, Alerts, Notifications

- `GET /api/v1/dashboard/summary?month=YYYY-MM`
- `GET /api/v1/dashboard/cashflow-trend?months=6`
- `GET /api/v1/dashboard/expense-distribution?month=YYYY-MM`
- `GET /api/v1/dashboard/forecast?month=YYYY-MM`
- `GET /api/v1/reports/income?month=YYYY-MM`
- `GET /api/v1/reports/expense?month=YYYY-MM`
- `GET /api/v1/reports/cashflow?month=YYYY-MM`
- `GET /api/v1/reports/debt?month=YYYY-MM`
- `GET /api/v1/reports/goal?month=YYYY-MM`
- `GET /api/v1/reports/overview?month=YYYY-MM`
- `GET /api/v1/export/csv[?from=YYYY-MM-DDTHH:MM:SSZ&to=YYYY-MM-DDTHH:MM:SSZ]`
- `GET /api/v1/export/jobs[?limit=100&offset=0]`
- `GET /api/v1/export/jobs/:id`
- `GET /api/v1/activities[?limit=100&offset=0&sort=created_at_desc]`
- `GET /api/v1/activities/:id`
- `GET /api/v1/system-logs[?limit=100]`
- `GET /api/v1/system-logs/:id`
- `GET /api/v1/alerts[?month=YYYY-MM]`
- `GET /api/v1/alerts/:id`
- `GET /api/v1/notifications/rules`
- `PUT /api/v1/notifications/rules/:id`

### Wallets

- `GET /api/v1/wallets[?limit=100&offset=0&sort=created_at_desc]`
- `POST /api/v1/wallets`
- `GET /api/v1/wallets/:id`
- `PUT /api/v1/wallets/:id`
- `DELETE /api/v1/wallets/:id`
- `POST /api/v1/wallets/:id/invites` (optional `role`: `member` (read+write, default) or `viewer` (read-only))
- `PATCH /api/v1/wallets/:id/members/:member_id`
- `GET /api/v1/wallets/:id/members`
- `GET /api/v1/wallets/:id/analytics?month=YYYY-MM`

### Categories, Tags, Transactions

- `POST /api/v1/categories` (Supports same-user, same-type `parent_id` for nesting, plus optional client-owned `icon`/`color`; new categories append at the end of the user's arranged order)
- `GET /api/v1/categories[?type=income|expense&limit=100&offset=0&sort=position_asc]` (Default order is `position` ascending — the user-arranged order)
- `PUT /api/v1/categories/reorder` (`{"ids": ["<category_id>", ...]}` sets `position` = array index per id in one transaction; omitted ids keep their position; any id not owned by the caller returns 404 and changes nothing)
- `GET /api/v1/categories/:id`
- `PUT /api/v1/categories/:id` (Supports updating same-user, same-type `parent_id`, plus optional `icon`/`color`)
- `DELETE /api/v1/categories/:id`
- `POST /api/v1/tags`
- `GET /api/v1/tags[?limit=100&offset=0&sort=created_at_desc]`
- `GET /api/v1/tags/:id`
- `PUT /api/v1/tags/:id`
- `DELETE /api/v1/tags/:id`
- `POST /api/v1/transactions`
- `POST /api/v1/transactions/split` (Macro endpoint for Split Bill)
- `GET /api/v1/transactions[?type=income|expense|transfer|adjustment&wallet_id=<id>&category_id=<id>&tag_id=<id>&from=YYYY-MM-DD&to=YYYY-MM-DD&search=<text>&limit=100&offset=0&sort=transaction_at_desc]` (`search`: case-insensitive substring over note / category name / source wallet name, max 100 chars, `%`/`_`/`\` literal)
- `GET /api/v1/transactions/:id`
- `PUT /api/v1/transactions/:id`
- `DELETE /api/v1/transactions/:id`

### Quick Entry, Budgets, Debts, Trackers, Recurring, Goals

- `POST /api/v1/quick-entry-templates`
- `GET /api/v1/quick-entry-templates[?limit=100&offset=0&sort=name_asc]`
- `GET /api/v1/quick-entry-templates/:id`
- `PUT /api/v1/quick-entry-templates/:id`
- `DELETE /api/v1/quick-entry-templates/:id`
- `POST /api/v1/quick-entry-templates/:id/execute`
- `POST /api/v1/category-budgets`
- `GET /api/v1/category-budgets?month=YYYY-MM[&limit=100&offset=0&sort=created_at_desc]`
- `GET /api/v1/category-budgets/alerts?month=YYYY-MM`
- `GET /api/v1/category-budgets/report?month=YYYY-MM`
- `GET /api/v1/category-budgets/:id`
- `PUT /api/v1/category-budgets/:id`
- `DELETE /api/v1/category-budgets/:id`
- `POST /api/v1/debts`
- `GET /api/v1/debts[?limit=100&offset=0&sort=opened_at_desc]`
- `GET /api/v1/debts/:id`
- `PUT /api/v1/debts/:id`
- `DELETE /api/v1/debts/:id` (Soft-cancel)
- `POST /api/v1/debts/:id/pay`
- `POST /api/v1/installments`
- `GET /api/v1/installments[?limit=100&offset=0&sort=created_at_desc]`
- `GET /api/v1/installments/:id`
- `PUT /api/v1/installments/:id`
- `DELETE /api/v1/installments/:id`
- `POST /api/v1/installments/:id/pay`
- `GET /api/v1/installments/:id/payments` (payment history, newest first, max 200 rows)
- `POST /api/v1/subscriptions`
- `GET /api/v1/subscriptions[?limit=100&offset=0&sort=next_due_date_asc]`
- `GET /api/v1/subscriptions/:id`
- `PUT /api/v1/subscriptions/:id`
- `DELETE /api/v1/subscriptions/:id`
- `POST /api/v1/subscriptions/:id/pay`
- `GET /api/v1/subscriptions/:id/payments` (payment history, newest first, max 200 rows)
- `POST /api/v1/recurring-transactions`
- `GET /api/v1/recurring-transactions[?limit=100&offset=0&sort=next_run_at_asc]`
- `GET /api/v1/recurring-transactions/:id`
- `PUT /api/v1/recurring-transactions/:id`
- `DELETE /api/v1/recurring-transactions/:id`
- `POST /api/v1/recurring-transactions/:id/run`
- `POST /api/v1/goals`
- `GET /api/v1/goals`
- `GET /api/v1/goals/:id`
- `PUT /api/v1/goals/:id` (accepts an optional `status` of `active`, `achieved`, or `cancelled` to transition the goal lifecycle; omit it to keep the current status)
- `POST /api/v1/goals/:id/members`
- `PUT /api/v1/goals/:id/members/:user_id/respond`

## Pagination And Sorting

List endpoints for wallets, categories, tags, transactions, quick entry templates, category budgets, debts, installments, subscriptions, recurring transactions, and activities support `limit`, `offset`, and `sort`.

- `limit` defaults to `100`, must be positive, and is capped at `200`.
- `offset` defaults to `0`.
- Responses include the collection plus `pagination`: `{"limit":100,"offset":0,"total":123}`.

Supported `sort` values:

- Wallets: `created_at_desc`, `created_at_asc`, `name_asc`, `name_desc`, `balance_desc`, `balance_asc`.
- Categories: `position_asc` (default), `type_name_asc`, `type_name_desc`, `name_asc`, `name_desc`, `created_at_desc`, `created_at_asc`.
- Transactions: `transaction_at_desc`, `transaction_at_asc`, `created_at_desc`, `created_at_asc`, `amount_desc`, `amount_asc`.
- Quick entry templates: `name_asc`, `name_desc`, `created_at_desc`, `created_at_asc`.
- Category budgets: `created_at_desc`, `created_at_asc`, `limit_desc`, `limit_asc`, `spent_desc`, `spent_asc`.
- Debts: `opened_at_desc`, `opened_at_asc`, `due_date_asc`, `due_date_desc`, `amount_desc`, `amount_asc`.
- Installments: `created_at_desc`, `created_at_asc`, `name_asc`, `name_desc`, `due_day_asc`, `due_day_desc`.
- Subscriptions: `next_due_date_asc`, `next_due_date_desc`, `created_at_desc`, `created_at_asc`, `name_asc`, `name_desc`.
- Recurring transactions: `next_run_at_asc`, `next_run_at_desc`, `created_at_desc`, `created_at_asc`, `name_asc`, `name_desc`.
- Tags: `created_at_desc`, `created_at_asc`, `name_asc`, `name_desc`.
- Activities: `created_at_desc`, `created_at_asc`.

`GET /api/v1/goals` is the current exception: it returns a JSON array of accessible goals ordered by `created_at DESC`, without pagination metadata.
`GET /api/v1/activities` returns the activity log in `data` plus `pagination`, scoped to the authenticated user.

## Example Flow

Register:

```bash
curl -s http://localhost:8080/api/v1/auth/register \
  -H 'content-type: application/json' \
  -d '{"email":"user@example.com","password":"password123"}'
```

Create wallet:

```bash
curl -s http://localhost:8080/api/v1/wallets \
  -H 'content-type: application/json' \
  -H "authorization: Bearer $ACCESS_TOKEN" \
  -d '{"name":"BCA Main","type":"bank","currency_code":"IDR","balance_minor":10000000}'
```

Public wallet `type` values are `cash`, `bank`, `e_wallet`, and `investment`. Goal wallets use internal type `goal`, are created only through the financial goal workflow, and cannot be updated or deleted through the generic wallet endpoints.

Create expense category:

```bash
curl -s http://localhost:8080/api/v1/categories \
  -H 'content-type: application/json' \
  -H "authorization: Bearer $ACCESS_TOKEN" \
  -d '{"name":"Lunch","type":"expense","icon":"utensils","color":"#FF8800"}'
```

Reorder categories (position = array index; omitted categories keep their position):

```bash
curl -s -X PUT http://localhost:8080/api/v1/categories/reorder \
  -H 'content-type: application/json' \
  -H "authorization: Bearer $ACCESS_TOKEN" \
  -d '{"ids":["<category_id_1>","<category_id_2>"]}'
```

List expense categories:

```bash
curl -s 'http://localhost:8080/api/v1/categories?type=expense' \
  -H "authorization: Bearer $ACCESS_TOKEN"
```

Create expense transaction:

```bash
curl -s http://localhost:8080/api/v1/transactions \
  -H 'content-type: application/json' \
  -H "authorization: Bearer $ACCESS_TOKEN" \
  -d '{"type":"expense","wallet_id":"<wallet_id>","category_id":"<category_id>","amount_minor":50000,"note":"Lunch"}'
```

List filtered transactions:

```bash
curl -s 'http://localhost:8080/api/v1/transactions?type=expense&tag_id=<tag_id>&from=2026-06-01&to=2026-06-30' \
  -H "authorization: Bearer $ACCESS_TOKEN"
```

Get dashboard summary:

```bash
curl -s 'http://localhost:8080/api/v1/dashboard/summary?month=2026-06' \
  -H "authorization: Bearer $ACCESS_TOKEN"
```

Execute a quick entry template:

```bash
curl -s http://localhost:8080/api/v1/quick-entry-templates/<template_id>/execute \
  -H "authorization: Bearer $ACCESS_TOKEN" \
  -X POST
```

Create category budget:

```bash
curl -s http://localhost:8080/api/v1/category-budgets \
  -H 'content-type: application/json' \
  -H "authorization: Bearer $ACCESS_TOKEN" \
  -d '{"category_id":"<expense_category_id>","month":"2026-06","limit_minor":2000000}'
```

List category budget summaries:

```bash
curl -s 'http://localhost:8080/api/v1/category-budgets?month=2026-06' \
  -H "authorization: Bearer $ACCESS_TOKEN"
```

Create and receive payment for a receivable:

```bash
curl -s http://localhost:8080/api/v1/debts \
  -H 'content-type: application/json' \
  -H "authorization: Bearer $ACCESS_TOKEN" \
  -d '{"type":"receivable","counterparty_name":"Friend","wallet_id":"<wallet_id>","disbursement_category_id":"<expense_category_id>","payment_category_id":"<income_category_id>","principal_amount_minor":500000,"due_date":"2026-07-01","note":"Short loan"}'

curl -s http://localhost:8080/api/v1/debts/<debt_id>/pay \
  -H 'content-type: application/json' \
  -H "authorization: Bearer $ACCESS_TOKEN" \
  -d '{"amount_minor":200000,"note":"First repayment"}'
```

Create and pay down a payable:

```bash
curl -s http://localhost:8080/api/v1/debts \
  -H 'content-type: application/json' \
  -H "authorization: Bearer $ACCESS_TOKEN" \
  -d '{"type":"payable","counterparty_name":"Family","wallet_id":"<wallet_id>","disbursement_category_id":"<income_category_id>","payment_category_id":"<expense_category_id>","principal_amount_minor":1000000,"due_date":"2026-08-01"}'

curl -s http://localhost:8080/api/v1/debts/<debt_id>/pay \
  -H 'content-type: application/json' \
  -H "authorization: Bearer $ACCESS_TOKEN" \
  -d '{"amount_minor":250000}'
```

Create and pay an installment:

```bash
curl -s http://localhost:8080/api/v1/installments \
  -H 'content-type: application/json' \
  -H "authorization: Bearer $ACCESS_TOKEN" \
  -d '{"name":"Gym Membership","wallet_id":"<wallet_id>","category_id":"<expense_category_id>","total_amount_minor":900000,"monthly_amount_minor":300000,"tenor_months":3,"start_date":"2026-06-01","due_day":5}'

curl -s http://localhost:8080/api/v1/installments/<installment_id>/pay \
  -H "authorization: Bearer $ACCESS_TOKEN" \
  -X POST
```

Create and pay a subscription:

```bash
curl -s http://localhost:8080/api/v1/subscriptions \
  -H 'content-type: application/json' \
  -H "authorization: Bearer $ACCESS_TOKEN" \
  -d '{"name":"Google One","account_detail":"personal@example.com","wallet_id":"<wallet_id>","category_id":"<expense_category_id>","amount_minor":250000,"billing_cycle":"weekly","next_due_date":"2026-06-12"}'

curl -s http://localhost:8080/api/v1/subscriptions/<subscription_id>/pay \
  -H "authorization: Bearer $ACCESS_TOKEN" \
  -X POST
```

Create and manually run a recurring transaction:

```bash
curl -s http://localhost:8080/api/v1/recurring-transactions \
  -H 'content-type: application/json' \
  -H "authorization: Bearer $ACCESS_TOKEN" \
  -d '{"name":"Monthly internet","type":"expense","wallet_id":"<wallet_id>","category_id":"<expense_category_id>","amount_minor":350000,"frequency":"monthly","interval_count":1,"next_run_at":"2026-06-01T00:00:00Z"}'

curl -s http://localhost:8080/api/v1/recurring-transactions/<recurring_id>/run \
  -H "authorization: Bearer $ACCESS_TOKEN" \
  -X POST
```

## Money Representation

Amounts use `amount_minor` as integer minor units. For IDR, `50000` means Rp50,000. This avoids floating point rounding in balance changes.

## Transaction Balance Rules

- `income`: adds `amount_minor` to `wallet_id`
- `expense`: subtracts `amount_minor` from `wallet_id`
- `transfer`: subtracts `amount_minor + fee_minor` from `wallet_id`, adds `amount_minor` to `to_wallet_id`
- `adjustment`: applies signed `amount_minor` directly to `wallet_id`

`fee_minor` (optional, default `0`, `>= 0`) is a bank admin fee that only applies to `transfer`. The source wallet is charged `amount_minor + fee_minor` while the destination receives only `amount_minor`, so the sum of all wallet balances drops by exactly `fee_minor` — the fee is a real loss, keeping net worth correct. A non-zero `fee_minor` on a non-transfer type is rejected with `400`, and a negative `fee_minor` is rejected with `400`. Editing a transfer's fee, amount, or wallets, and deleting it, re-derive balances atomically (delete refunds `amount_minor + fee_minor` to the source, removes `amount_minor` from the destination). `fee_minor` is returned on every transaction response.

Create, update, delete, quick entry execution, and split bill execution use database transactions so wallet balances and transaction rows change atomically.

Transaction `tag_ids` must be valid UUIDs owned by the authenticated user. Duplicate tag IDs in a request are stored once, and transaction listing can filter by one owned tag with `tag_id=<id>`.

Shared wallet owners and joined members can see transactions recorded on the shared wallet in transaction lists, CSV export, and dashboard analytics. Joined members can create quick entry templates, debt records, installment trackers, subscription trackers, and recurring transaction rules for shared wallets; executing those templates, debt payments, tracker payments, or rules records transactions against the shared wallet. Shared-wallet analytics count each wallet transaction once even when multiple members have joined.

**Share roles (`wallet_shares.role`):** An invite carries a role, sent as the optional `role` field on `POST /api/v1/wallets/:id/invites` and defaulting to `member`:
- `member` — read + write: can view the wallet and record transactions against it (and create quick entries, debts, trackers, and recurring rules for it).
- `viewer` — read-only: can view the wallet, its transactions, reports, exports, and dashboard analytics, but every write path (transaction balance apply, quick entry, tracker, debt, recurring) is denied. `list`, `get`, and `members` surface the real role for each share.

The role is stored on `wallet_shares` and defaults to `member`, so every pre-existing share keeps its read+write behavior. The share lifecycle (`status`: pending/joined/rejected) is unchanged.

A **pending** (invited but not-yet-joined) invitee can see only that the wallet exists; the wallet's balance, member roster, and goal-pool total are withheld until the invite is accepted.

**Transaction permissions on shared wallets:**
- View: Anyone with wallet access (owner, member, or viewer) can view transactions
- Create: Owners and joined `member`-role users can create transactions; `viewer`-role users cannot
- Update/Delete: **Only the transaction creator** can update or delete their own transactions

Categories and tags are personal metadata owned by the transaction creator. When viewing shared wallet transactions, you may see categories from other users — this is intentional and reflects how the creator categorized their expense.

Category `parent_id` must point to a category owned by the authenticated user with the same category `type`. Category trees are limited to 3 levels and cyclic parent relationships are rejected.

Financial goal creation and invitation acceptance create goal wallets atomically. Goal wallet names include the goal ID suffix, so duplicate goal names can safely coexist. Rejected invitations are not returned as accessible goals, and `PUT /api/v1/goals/:id/members/:user_id/respond` only lets the authenticated member respond for their own `:user_id`. Once a goal invitation is `joined`, it cannot be changed back to `rejected` through the invitation-response endpoint.

**Goal Contribution Flow:** To contribute to a financial goal, create a `transfer` transaction with `to_wallet_id` set to the goal's wallet ID. The goal's `collected_amount_minor` automatically reflects the sum of its wallet balances. Withdrawals can be made by transferring funds out of the goal wallet.

Debt creation and debt payment endpoints also run atomically:

- `receivable` creation creates an expense transaction and decreases the wallet.
- `receivable` payment creates an income transaction and increases the wallet.
- `payable` creation creates an income transaction and increases the wallet.
- `payable` payment creates an expense transaction and decreases the wallet.

Debt `wallet_id` can point to a wallet owned by the authenticated user or a joined shared wallet. Debt categories remain owned by the authenticated user.

Debt statuses are `open`, `partial`, `paid_off`, and `cancelled`. Payment over the remaining amount is rejected. `DELETE /api/v1/debts/:id` soft-cancels tracking and keeps transaction history intact.

Split bill execution creates the user's personal expense and all receivable debts in one PostgreSQL transaction. If any split debt reference is invalid, the whole request rolls back and the wallet balance remains unchanged.

Installment and subscription payment endpoints also run atomically: the API creates an expense transaction, updates wallet balance, and advances tracker state in one PostgreSQL transaction.

Installment plans must be internally consistent: `total_amount_minor` must equal `monthly_amount_minor * tenor_months`. This prevents the payment lifecycle from charging more or less than the declared total.

Quick entry execution, installment payment, subscription payment, and manual recurring run endpoints accept an empty request body for one-click daily actions. Optional JSON bodies can still override fields such as payment date, note, wallet, category, or scheduled run time where the endpoint supports it.

Monthly subscription and recurring schedules clamp month-end dates to the target month's last day. For example, January 31 advances to February 28 or 29 instead of rolling into March.

Recurring transactions are executed atomically too. Each occurrence stores a unique `(rule_id, scheduled_for)` run record before creating the transaction, so scheduler races cannot double-charge the same scheduled occurrence.

All users share the scheduler, but one user's rules never hold up another's. On every tick each user with a due rule gets one occurrence, and then rounds repeat until `RECURRING_SCHEDULER_BATCH_SIZE` occurrences were attempted. When a rule fails (for example, its owner lost access to the shared wallet), its `next_run_at` stays the same and the scheduler tries it again after waiting as long as the occurrence is overdue, but at least a minute and at most an hour. While it is failing the owner sees it in `GET /api/v1/alerts`. Missed occurrences are recorded once the rule can run again, and editing a rule ends the wait, so it is tried again when its turn comes.

The native scheduler is controlled by:

- `RECURRING_SCHEDULER_ENABLED`
- `RECURRING_SCHEDULER_INTERVAL`
- `RECURRING_SCHEDULER_BATCH_SIZE`

### 📈 Reports
- `GET /api/v1/reports/income?month=YYYY-MM`
- `GET /api/v1/reports/expense?month=YYYY-MM`
- `GET /api/v1/reports/cashflow?month=YYYY-MM`
- `GET /api/v1/reports/debt?month=YYYY-MM`
- `GET /api/v1/reports/goal?month=YYYY-MM`
- `GET /api/v1/reports/overview?month=YYYY-MM`

### 📊 Dashboard & Analytics
- `GET /api/v1/dashboard/summary` - Get monthly financial overview.
- `GET /api/v1/dashboard/cashflow-trend?months=6` - Get income/expense trends over time. `months` must be between 1 and 12.
- `GET /api/v1/dashboard/expense-distribution?month=YYYY-MM` - Get breakdown of expenses by category.
- `GET /api/v1/dashboard/forecast?month=YYYY-MM` - Predict if spending will exceed budget based on daily average. Months with no budget remain `safe` instead of overbudget.

**Scope Note:** Dashboard analytics (Summary, Trend, Distribution, Forecast) display an **accessible view**, including member transactions in shared wallets. Category Budgets enforce a **personal view**, calculating limits only against expenses created personally by the budget owner. Member expenses in a shared wallet appear in the owner's dashboard but do not consume the owner's personal budget.

## API Documentation & Contract

For frontend, QA, and Postman integration, refer to the official API contract documentation:

- [API_CONTRACT.md](docs/API_CONTRACT.md)
- [FRONTEND_API_MAPPING.md](docs/FRONTEND_API_MAPPING.md)
- [QA_INTEGRATION_MATRIX.md](docs/QA_INTEGRATION_MATRIX.md)
- [SEED_DATA.md](docs/SEED_DATA.md)
- [INTEGRATION_PLAN.md](docs/INTEGRATION_PLAN.md)

Operations:

- [BACKUPS.md](docs/BACKUPS.md) — automated DB backups: nightly dump + weekly restore-verify (cron), fail-closed pre-deploy snapshot, retention, disaster-recovery steps
- [DEPLOYMENT_VPS_STEP_BY_STEP.md](docs/DEPLOYMENT_VPS_STEP_BY_STEP.md)
- [CI_CD_SETUP.md](docs/CI_CD_SETUP.md)

These docs strictly align with the exact backend handler request/response shapes. Please use them as the primary reference.
