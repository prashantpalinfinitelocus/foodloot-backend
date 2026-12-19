# Architecture

Food Loot follows **hexagonal architecture** (ports and adapters). The business rules sit in the middle and know nothing about HTTP, SQL or vendors. Everything that touches the outside world is an adapter that plugs into a port the core defines.

## The shape

```mermaid
flowchart LR
    subgraph IN[Inbound adapters]
        HTTP[Gin HTTP API<br/>handlers, DTOs, middleware]
        JOBS[Background jobs<br/>advisory-locked tickers]
        CLI[CLI<br/>server, migrate, seed]
    end

    subgraph CORE[Core]
        APP[Application<br/>use cases]
        PORTS{{Ports<br/>interfaces}}
        DOM[Domain<br/>rules and entities]
        APP --> DOM
        APP --> PORTS
    end

    subgraph OUT[Outbound adapters]
        PG[(PostgreSQL<br/>GORM repositories,<br/>unit of work)]
        MIX[Mix Code client]
        SMS[Infobip SMS]
        PUSH[Web push]
        SEC[JWT, bcrypt, clock, IDs]
    end

    HTTP --> APP
    JOBS --> APP
    CLI --> APP
    PORTS -.implemented by.-> PG
    PORTS -.implemented by.-> MIX
    PORTS -.implemented by.-> SMS
    PORTS -.implemented by.-> PUSH
    PORTS -.implemented by.-> SEC
    BOOT[bootstrap<br/>composition root] -.wires.-> HTTP
    BOOT -.wires.-> PG
```

## Dependency rule

Imports point inwards only. A test (`internal/architecture_test.go`) enforces it, so a violation fails CI.

| Layer | May import |
|---|---|
| `domain` | nothing in this module, and no framework |
| `app/port` | `domain` |
| `app` | `domain`, `app/port` |
| `adapter/postgres`, `mixcode`, `sms`, `push`, `security` | `domain`, `app/port` |
| `adapter/httpapi` | `domain`, `app`, `app/port` and its own `dto`, `middleware` |
| `jobs` | `domain`, `app`, `app/port` |
| `bootstrap`, `cmd` | everything (the only place that sees concrete adapters) |

The core also may not import `gorm`, `gin`, `pgx`, `jwt` or `net/http`.

## Why it is shaped this way

- **Use cases take a `Store`, not a database.** `Store.Atomic(ctx, fn)` runs `fn` with repositories bound to one transaction. A use case states what must be atomic; the Postgres adapter decides how.
- **Errors carry meaning, not transport.** The domain returns `*domain.Error{Kind, Code, Message}`. The HTTP adapter maps `Kind` to a status and sends `Code` to the client. Adding a transport (gRPC, a queue consumer) reuses the same errors.
- **Roles and rules are data.** The role matrix, tier rules, eligibility order and Loot invariants live in `domain` as small pure functions with table tests, so a policy change is one edit.
- **Every vendor is behind a one-method interface.** Swapping Infobip, Mix Code or the push provider touches one adapter and the composition root.

## Concurrency and correctness

| Guarantee | Mechanism |
|---|---|
| A code counts once, even across accounts | partial unique index on the code's keyed hash while an entry is `pending` or `valid`; the insert uses `ON CONFLICT DO NOTHING` so a held code is an outcome, not a failed transaction |
| Two valid codes a day cannot be exceeded by parallel taps | slots are reserved as `pending` rows under the user's wallet row lock before Mix Code is called |
| Coins never double-spend | every coin movement holds `SELECT ... FOR UPDATE` on the user's wallet row; a `CHECK (balance >= 0)` backs it up |
| The last coupon goes to one claimer | `SELECT ... FOR UPDATE SKIP LOCKED` picks coupons, so racers neither wait nor share one |
| A repeated tap changes nothing | `(user, Idempotency-Key)` is unique on claims and code entries; a replay returns the stored result |
| Mix Code accepted but the write failed | `mix_redeemed_at` is stored before crediting; the recovery job completes entries stuck `pending` |
| Mix Code is down | the pending row is released, the code is not used up, the user gets a retryable 503 |
| One Loot per user | partial unique index on `claims(user_id) WHERE tier = 'loot'` |
| Jobs never double-run across instances | `pg_try_advisory_lock` per job; all jobs are idempotent anyway |
| A deactivated admin loses access at once | admin role and active flag are read from the database on every request, not trusted from the token |

## Key flows

### Code entry

```mermaid
sequenceDiagram
    participant U as User
    participant API as HTTP adapter
    participant UC as CodeService
    participant DB as PostgreSQL
    participant MC as Mix Code

    U->>API: POST /codes/redeem {code}
    API->>UC: Redeem(user, code, key)
    UC->>UC: normalise, check length
    UC->>DB: tx1: lock wallet, count today's slots, insert pending (code hash)
    alt limit reached or code already held
        DB-->>UC: no slot / conflict
        UC-->>U: limit / used (nothing sent to Mix Code)
    else reserved
        UC->>MC: validate, then redeem
        alt Mix Code unreachable
            UC->>DB: release the pending row
            UC-->>U: 503, code not used up
        else rejected
            UC->>DB: mark invalid / used / ineligible
            UC-->>U: result, no coins
        else accepted
            UC->>DB: stamp mix_redeemed_at
            UC->>DB: tx2: credit 10 x n coins, streak, notifications, mark valid
            UC-->>U: valid, coins, balance
        end
    end
```

### Claim

```mermaid
sequenceDiagram
    participant U as User
    participant UC as ClaimService
    participant DB as PostgreSQL
    U->>UC: POST /rewards/{id}/claim (Idempotency-Key)
    UC->>DB: begin
    UC->>DB: lock wallet; look up the key (replay returns the stored claim)
    UC->>DB: recheck window, limits, stock, coins
    UC->>DB: pick coupon(s) FOR UPDATE SKIP LOCKED, mark issued
    UC->>DB: insert claim, debit coins, ledger line, queue notification
    UC->>DB: commit
    UC-->>U: coupon(s) and new balance
    Note over UC,DB: any failure rolls back everything: no coin, coupon or claim is left half-done
```

## Data model

```mermaid
erDiagram
    users ||--|| wallets : has
    users ||--o{ wallet_entries : ledger
    users ||--o{ code_redemptions : enters
    users ||--o{ claims : makes
    users ||--o| streaks : has
    users ||--o{ device_tokens : registers
    users ||--o{ notifications : receives
    partners ||--o{ rewards : offers
    rewards ||--o{ coupons : stocked_with
    coupon_batches ||--o{ coupons : stages
    claims ||--o{ coupons : issues
    coupon_removals ||--o{ coupons : removed_in
    admin_users ||--o{ audit_logs : acts

    users { uuid id PK "mobile unique" }
    wallets { bigint balance "CHECK >= 0" }
    code_redemptions { string code_hash "unique while pending or valid" }
    claims { string idempotency_key "unique per user" }
    coupons { string status "staged available issued expired removed" }
```

Wallet balance is the running total; `wallet_entries` is the immutable ledger (credit or debit, reason, balance after) behind the Earned and Spent tabs. The schema deliberately uses application-level references instead of foreign keys so the hot paths (code entry, claim) take no extra locks.

## Background jobs

Every instance runs the same tickers; an advisory lock lets one run each job at a time.

| Job | Every | What it does |
|---|---|---|
| notifications | 30 s | delivers queued push messages with retry and a three-attempt cap |
| redemption-recovery | 1 min | releases abandoned `pending` entries, credits ones Mix Code accepted |
| coupon-expiry | 10 min | moves lapsed coupons out of stock |
| come-back | 1 h | queues the weekly "come back" nudge (one a day per user at most) |
| otp-cleanup | 1 h | deletes OTP challenges older than a day |

On Cloud Run the service runs with CPU always allocated (`--no-cpu-throttling`) so these run between requests.

## Security notes

- OTPs and pack codes are stored as keyed HMACs (peppers in secrets). A database leak exposes no live code.
- User and admin JWTs use different secrets; a token of one kind is refused on the other's routes.
- Refresh tokens rotate; presenting a used one revokes the whole family.
- Admin login runs a dummy hash for unknown emails so response time does not reveal which exist.
- Passwords are bcrypt. Responses never contain raw coupon codes for TCCC viewers (the role has no permission for them).
- The API never logs bodies or query strings; mobiles are masked in logs.
- Production refuses to start with the log OTP sender, a fixed OTP, the Mix Code mock, short JWT secrets or equal user and admin secrets.

## Notification delivery: queue, worker and tracker

Notifications are rows in the `notifications` outbox, written in the same transaction as the event that caused them. A job picks the due ones every 30 s. What happens next depends on `NOTIFY_TRANSPORT`:

| Transport | Delivery |
|---|---|
| `inline` (default) | The API sends the push itself. Used locally. |
| `pubsub` | The API leases the row for 2 minutes (so no second dispatcher publishes it) and publishes only its ID to the `fl-notifications` topic. A push subscription calls `POST /pubsub/push` on the worker service (`api worker`), which reads the row, sends the push and saves the result. After 5 failed deliveries a message moves to `fl-notifications-dlq`. |

Both paths share one code path, so retries (a minute times the attempt number, three attempts) behave the same. The worker is idempotent: a redelivered message for a notification that is no longer pending is acknowledged and ignored.

Every attempt is recorded in `notification_deliveries` (attempt number, channel `inline` or `queue`, outcome `sent`, `retry`, `failed` or `skipped`, devices reached, last error). Admins read it with `GET /admin/notifications?status=` (needs the dashboard permission), newest first, each notification with its attempts.

