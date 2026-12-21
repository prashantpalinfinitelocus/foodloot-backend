# Food Loot backend

Backend for **Coca-Cola Food Loot 2027**, a free loyalty programme: buy a promo pack, enter the code behind the label, collect coins, and spend them on food coupons from partner restaurants (QSRs). Bite and Feast are the everyday rewards; **Loot** is the Rs 9,999 bumper, unlocked at 54,600 Points.

Built in Go with a hexagonal (ports and adapters) architecture, PostgreSQL through GORM, and Gin over HTTP. Deployed like Thums Up: Cloud Build to Cloud Run behind the load balancer's `/backend/*` route.

| | |
|---|---|
| Source of truth | [PRD v6](https://zapgift.atlassian.net/wiki/spaces/CCFLRBP/pages/3717694026/23-11-26+TCCC+Food+Loot+PRD+v6) |
| API reference | [docs/api-reference.md](docs/api-reference.md), Swagger at `/backend/api/v1/swagger/index.html` |
| Postman | [docs/postman/food-loot.postman_collection.json](docs/postman/food-loot.postman_collection.json) |
| Tech doc | [docs/tech-doc.html](docs/tech-doc.html), architecture diagram, tables, full API collection (open in a browser) |
| Architecture | [docs/architecture.md](docs/architecture.md) |
| Deployment | [docs/deployment.md](docs/deployment.md) |

## Quick start

```bash
cp .env.example .env            # fill the secrets: openssl rand -hex 32, one per secret
make db-up                      # PostgreSQL in Docker
make run                        # API on :8080, schema migrates on start
make seed                       # optional: mock catalogue, coupons and demo users (9999222200 / 9999222201, OTP 808080)
open http://localhost:8080/backend/api/v1/swagger/index.html
```

For local work set `OTP_PROVIDER=log` (the OTP is printed in the log) or `OTP_FIXED_CODE=123456`, and `MIXCODE_PROVIDER=mock` (see [Mix Code](#mix-code)).

**OTP bypass numbers.** Outside production, `9999222200` and `9999222201` log in with the fixed OTP `808080` and no SMS is sent (like Thunderzone's test number). Change them with `OTP_BYPASS="mobile:otp,mobile:otp"`; in production the list is empty unless set explicitly. `make seed` also creates demo users for these numbers (Aarav with 7,620 coins and two wins, Priya with 56,000 coins so Loot is unlocked).

Set `BOOTSTRAP_ADMIN_EMAIL` and `BOOTSTRAP_ADMIN_PASSWORD` once to create the first super admin; it is skipped when any admin exists.

## Commands

| | |
|---|---|
| `make test` | all tests; integration tests skip without a database |
| `make test-unit` | domain rules and architecture checks, no database |
| `make test-integration` | use cases and HTTP API against PostgreSQL (`TEST_DSN=...`) |
| `make swagger` | regenerate `docs/swagger`, the API reference and the Postman collection |
| `make docker-up` | database and API in containers |
| `python3 scripts/e2e.py` | every endpoint against a running non-production server |

`go run ./cmd/api` takes `server` (default), `migrate` and `seed`.

## How it is organised

```
cmd/api                       entry point: server | migrate | seed
internal/domain               business rules; imports nothing from this module
internal/app                  use cases; depends on domain and the ports only
internal/app/port             interfaces the use cases need (repositories, Mix Code, SMS, push, tokens)
internal/adapter/postgres     GORM repositories and the transaction (unit of work)
internal/adapter/httpapi      Gin handlers, DTOs, middleware, router
internal/adapter/mixcode      real Mix Code client and an in-memory mock
internal/adapter/{sms,push,security}
internal/jobs                 periodic maintenance under advisory locks
internal/bootstrap            the one place that wires concrete adapters to use cases
internal/platform             config, logging, database connection
```

`internal/architecture_test.go` fails the build if a layer imports something it should not, so the dependency direction (adapters, then application, then domain) cannot erode silently.

## Rules the code guarantees

These come from PRD sections 2, 10, 17 and 18 and are covered by integration tests against a real PostgreSQL.

- A code adds coins **once, to one account**, even when two users race for it.
- A retried request (same `Idempotency-Key`) never double-counts a code or double-charges a claim.
- Coins are charged only when the coupon is issued, atomically; any failure leaves coins and stock untouched.
- A coupon is **never issued to two users**: the last coupon goes to exactly one of N simultaneous claims.
- Two valid codes per mobile number per day (IST), checked before the code is sent to Mix Code.
- Each new valid code earns 10 more Points than the last (10, 20, 30...), so 104 packs make exactly 54,600. The formula is never exposed by the API.
- Tiers unlock at Treat 30, Bite 100, Feast 280 and Loot 54,600 Points (2, 4, 7 and 104 packs); the table lives in `domain.TierUnlockPoints`. A reward's cost must sit in its tier's band: Treat 30-99, Bite 100-279, Feast 280-54,599, Loot exactly 54,600 (`GET /admin/options` returns `tiers[].min_points/max_points`); the rule applies when a reward is saved, existing rewards are not migrated.
- A reward shows to users only between its start and end dates. The admin list shows a computed `status`: paused, ended, scheduled, sold_out or live (in that priority). Treat and Bite rewards cap at 5 claims per user per month unless the reward sets its own `monthly_limit`.
- Partners carry an optional https `order_url`, returned as `order_url` in every partner object (and `partner_order_url` on My wins) for the voucher screen's "Order on <partner>" button.
- Loot: one per user, from the partner they choose, coupons totalling exactly Rs 9,999.
- Each voucher expires on the date in the QSR file (a row without one is rejected); nothing within seven days of expiry is handed out.
- Mix Code down means a clear error and the code is **not** used up. If Mix Code accepts a code but the database write fails, a recovery job credits it later.
- Mix Code slow (no answer within `MIXCODE_CONFIRM_AFTER`, default 6s) answers `result: "confirming"` with HTTP 200. The call finishes in the background and credits the Points once; the client polls `GET /codes/redeem/{Idempotency-Key}` until the result is no longer `confirming`.

## Vouchers, feeds and reports (admin)

- Voucher files: CSV, Excel (.xlsx) or JSON, up to 50,000 rows. Per row: one code, 8 to 12 characters, a valid future expiry date, no duplicate in the file or already uploaded, Loot sets complete and exactly Rs 9,999. Bad rows are skipped with row number and reason (`errors.csv`), good rows go live on publish. One file can name a reward per row; a partner's column layout is saved.
- QSR API links (`/admin/voucher-feeds`): an hourly advisory-locked job fetches each feed, skips codes already delivered and publishes the rest. The access key is encrypted at rest with `FEED_ENCRYPTION_KEY` (required in production) and never returned.
- Images (`POST /admin/uploads`, multipart field `file`): PNG, JPG, WebP or SVG up to 5 MB, identified from the bytes (SVG with scripts or `on*` handlers is refused). Stored in the GCS bucket `MEDIA_BUCKET` under `admin-uploads/<year>/<uuid>.<ext>` with Application Default Credentials; the response `url` (`MEDIA_PUBLIC_BASE`, default `https://storage.googleapis.com/<bucket>`) goes into a partner's `logo_url` or a reward's `image_url`. Both fields accept only an empty value or an https URL of at most 500 characters. Without `MEDIA_BUCKET` the endpoint answers 503 "image upload not configured".
- Clearing data: `DELETE /admin/rewards/{id}` removes the reward with its batches, coupons and claim records (409 while a user holds one of its coupons; `?force=true` overrides it only when `ALLOW_FORCE_DELETE=true`, a test-only switch refused in production; wallet ledger entries are kept). `DELETE /admin/partners/{id}` needs a partner with no rewards or voucher feed. `DELETE /admin/coupon-batches/{id}` works on staged or cancelled batches, never published ones. All are audit-logged.
- Overview to-do list (`/admin/dashboard/alerts`): a registry of rules in `internal/app/alerts.go`; a new kind is one rule in `DefaultAlertRules`.
- Download report (`/admin/reports/voucher`): the voucher-level Excel of PRD section 15, one row per voucher, user_id only.

## Mix Code

The programme **Coca-Cola Foodloot 2027** issues codes of exactly **10 characters** (`CODE_LENGTH`). The live client validates with `GET` and redeems with `PUT` against `/pcservices/rest/v7/pincodes/{code}.json`, using the programme ID and secret as Basic credentials. Credentials are valid on `https://mixcodes.coke.com`; the test host rejects them.

Set `MIXCODE_PROVIDER=http` with `MIXCODE_PROGRAM_ID` and `MIXCODE_PROGRAM_SECRET` for the real system. For tests use `MIXCODE_PROVIDER=mock`, where a code's prefix picks the verdict: `INVALID*` not found, `USED*` already redeemed, `NOTELIG*` not in the programme, `DOWN*` technical failure; anything else is accepted once.

## Open decisions from the PRD

Implemented as configurable or switchable, so no code change is needed when TCCC decides: streaks (admin switch), coin name (setting, default "sips"), Bite and Feast claim limits (per-reward daily and monthly limits), Loot split per QSR (face value times coupons per claim), low-stock label per QSR. Not built: WhatsApp and promotional SMS (owned by Coca-Cola CRM), emailed reports (the Excel and CSV reports are download endpoints), real Firebase delivery (a log sender stands in behind `port.PushSender`).
