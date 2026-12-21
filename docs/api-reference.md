# Food Loot API reference

Version 1.0. Generated from the Swagger spec by `scripts/gen_api_docs.py`; do not edit by hand.

Base path: `/backend/api/v1`. Every response is `{"success": bool, "data": ..., "error": {"code", "message"}}`. Branch on `error.code`.
Authentication: send `Authorization: Bearer <token>`. User tokens come from `/auth/otp/verify`, admin tokens from `/admin/auth/login`.

## Contents

- **Admin: Access**: 6 endpoints
- **Admin: Coupons**: 11 endpoints
- **Admin: Dashboard**: 5 endpoints
- **Admin: Fraud**: 2 endpoints
- **Admin: Notifications**: 1 endpoint
- **Admin: Catalogue**: 13 endpoints
- **Admin: Settings**: 2 endpoints
- **Admin: Voucher feeds**: 4 endpoints
- **Auth**: 4 endpoints
- **Codes**: 3 endpoints
- **Public**: 5 endpoints
- **Rewards**: 6 endpoints
- **Loot**: 2 endpoints
- **Profile**: 6 endpoints
- **Notifications**: 2 endpoints
- **Ops**: 1 endpoint
- **Wallet**: 2 endpoints

Total: 75 endpoints.

## Admin: Access

| Method | Path | Auth | Summary |
|---|---|---|---|
| GET | `/backend/api/v1/admin/audit-logs` | Bearer | Who did what, when |
| POST | `/backend/api/v1/admin/auth/login` | none | Admin login |
| GET | `/backend/api/v1/admin/me` | Bearer | Who am I (admin) |
| GET | `/backend/api/v1/admin/users` | Bearer | List admin users (super admin) |
| POST | `/backend/api/v1/admin/users` | Bearer | Create an admin user (super admin) |
| POST | `/backend/api/v1/admin/users/{id}/update` | Bearer | Update an admin user (super admin) |

### GET `/admin/audit-logs`

**Who did what, when**

| Parameter | In | Type | Required | Description |
|---|---|---|---|---|
| `actor_id` | query | string |  | Filter by admin |
| `entity_type` | query | string |  | Filter by entity type |
| `entity_id` | query | string |  | Filter by one record, e.g. a reward id |
| `page` | query | integer |  | Page, from 1 |
| `page_size` | query | integer |  | Items per page |

| Status | Meaning |
|---|---|
| 200 | OK |

### POST `/admin/auth/login`

**Admin login**

Request body (`dto.AdminLoginRequest`):

| Field | Type | Required | Notes |
|---|---|---|---|
| `email` | string | yes |  |
| `password` | string | yes |  |

```json
{
  "email": "ops@infinitelocus.com",
  "password": "string"
}
```

| Status | Meaning |
|---|---|
| 200 | OK |
| 401 | Unauthorized |

### GET `/admin/me`

**Who am I (admin)**

| Status | Meaning |
|---|---|
| 200 | OK |

### GET `/admin/users`

**List admin users (super admin)**

| Status | Meaning |
|---|---|
| 200 | OK |

### POST `/admin/users`

**Create an admin user (super admin)**

Request body (`dto.CreateAdminRequest`):

| Field | Type | Required | Notes |
|---|---|---|---|
| `email` | string | yes |  |
| `name` | string | yes |  |
| `password` | string | yes |  |
| `role` | string (super_admin | coupon_manager | fraud_reviewer | tccc_viewer) | yes |  |

```json
{
  "email": "string",
  "name": "string",
  "password": "string",
  "role": "string"
}
```

| Status | Meaning |
|---|---|
| 201 | Created |
| 409 | Conflict |

### POST `/admin/users/{id}/update`

**Update an admin user (super admin)**

Change role, active flag, name or password. The last active super admin cannot be demoted or disabled.

| Parameter | In | Type | Required | Description |
|---|---|---|---|---|
| `id` | path | string | yes | Admin ID |

Request body (`dto.UpdateAdminRequest`):

| Field | Type | Required | Notes |
|---|---|---|---|
| `active` | boolean |  |  |
| `name` | string |  |  |
| `password` | string |  |  |
| `role` | string (super_admin | coupon_manager | fraud_reviewer | tccc_viewer) |  |  |

```json
{
  "active": false,
  "name": "string",
  "password": "string",
  "role": "string"
}
```

| Status | Meaning |
|---|---|
| 200 | OK |

## Admin: Coupons

| Method | Path | Auth | Summary |
|---|---|---|---|
| GET | `/backend/api/v1/admin/coupon-batches` | Bearer | List coupon batches |
| POST | `/backend/api/v1/admin/coupon-batches` | Bearer | Upload a voucher file (stages it; nothing goes live yet) |
| GET | `/backend/api/v1/admin/coupon-batches/{id}` | Bearer | One coupon batch with its row errors |
| POST | `/backend/api/v1/admin/coupon-batches/{id}/cancel` | Bearer | Cancel a staged batch |
| POST | `/backend/api/v1/admin/coupon-batches/{id}/delete` | Bearer | Delete a staged or cancelled coupon batch |
| GET | `/backend/api/v1/admin/coupon-batches/{id}/errors.csv` | Bearer | Download a batch's rejected rows as CSV |
| POST | `/backend/api/v1/admin/coupon-batches/{id}/publish` | Bearer | Publish a staged batch |
| POST | `/backend/api/v1/admin/coupon-removals` | Bearer | Remove unclaimed coupons |
| POST | `/backend/api/v1/admin/coupon-removals/{id}/undo` | Bearer | Undo a coupon removal (within 7 days) |
| GET | `/backend/api/v1/admin/coupons` | Bearer | Search coupons |
| GET | `/backend/api/v1/admin/coupons/lookup` | Bearer | Look up a coupon by code |

### GET `/admin/coupon-batches`

**List coupon batches**

| Parameter | In | Type | Required | Description |
|---|---|---|---|---|
| `reward_id` | query | string |  | Filter by reward |
| `page` | query | integer |  | Page, from 1 |
| `page_size` | query | integer |  | Items per page |

| Status | Meaning |
|---|---|
| 200 | OK |

### POST `/admin/coupon-batches`

**Upload a voucher file (stages it; nothing goes live yet)**

CSV, Excel (.xlsx, first sheet) or JSON, up to 50,000 rows. Columns are matched by the partner's saved layout, then by common headers:
code, expiry, and optionally reward (id or name), value (Rs) and set (Loot set label). Every row is checked: one code per row, 8-12 characters,
a valid expiry date at least 7 days away (a missing expiry is rejected, never defaulted; one expiring within 7 days is an error row), no duplicate in the file or already uploaded for the partner,
and Loot sets that are complete and add up to exactly Rs 9,999. Bad rows are skipped and listed with row number and reason (also as errors.csv);
good rows are staged. Review, then publish or cancel. Send reward_id for a one-reward file, or only partner_id when the file names the reward on each row.
Optional layout is a JSON object such as {"code":"Voucher No","expiry":"Valid Till"}; it is used for this file and saved on the partner.

| Parameter | In | Type | Required | Description |
|---|---|---|---|---|
| `reward_id` | formData | string |  | Reward the vouchers belong to |
| `partner_id` | formData | string |  | Partner, when the file names the reward on each row |
| `layout` | formData | string |  | JSON map of field to column header, saved on the partner |
| `file` | formData | file | yes | CSV, XLSX or JSON file, up to 20 MB |

| Status | Meaning |
|---|---|
| 201 | Created |
| 400 | Bad Request |

### GET `/admin/coupon-batches/{id}`

**One coupon batch with its row errors**

| Parameter | In | Type | Required | Description |
|---|---|---|---|---|
| `id` | path | string | yes | Batch ID |

| Status | Meaning |
|---|---|
| 200 | OK |

### POST `/admin/coupon-batches/{id}/cancel`

**Cancel a staged batch**

| Parameter | In | Type | Required | Description |
|---|---|---|---|---|
| `id` | path | string | yes | Batch ID |

| Status | Meaning |
|---|---|
| 200 | OK |

### POST `/admin/coupon-batches/{id}/delete`

**Delete a staged or cancelled coupon batch**

409 for a published batch.

| Parameter | In | Type | Required | Description |
|---|---|---|---|---|
| `id` | path | string | yes | Batch ID |

| Status | Meaning |
|---|---|
| 200 | OK |
| 409 | Conflict |

### GET `/admin/coupon-batches/{id}/errors.csv`

**Download a batch's rejected rows as CSV**

| Parameter | In | Type | Required | Description |
|---|---|---|---|---|
| `id` | path | string | yes | Batch ID |

| Status | Meaning |
|---|---|
| 200 | OK |

### POST `/admin/coupon-batches/{id}/publish`

**Publish a staged batch**

Vouchers go live, each valid until the expiry date from the QSR file.

| Parameter | In | Type | Required | Description |
|---|---|---|---|---|
| `id` | path | string | yes | Batch ID |

| Status | Meaning |
|---|---|
| 200 | OK |
| 409 | Conflict |

### POST `/admin/coupon-removals`

**Remove unclaimed coupons**

By code, batch, reward or partner. Claimed coupons are never touched. Removing a whole partner needs a super admin. Undo within 7 days.

Request body (`dto.RemovalRequest`):

| Field | Type | Required | Notes |
|---|---|---|---|
| `ref` | string | yes |  |
| `scope` | string (code | batch | reward | partner) | yes |  |

```json
{
  "ref": "string",
  "scope": "string"
}
```

| Status | Meaning |
|---|---|
| 200 | OK |
| 403 | Forbidden |

### POST `/admin/coupon-removals/{id}/undo`

**Undo a coupon removal (within 7 days)**

| Parameter | In | Type | Required | Description |
|---|---|---|---|---|
| `id` | path | string | yes | Removal ID |

| Status | Meaning |
|---|---|
| 200 | OK |
| 409 | Conflict |

### GET `/admin/coupons`

**Search coupons**

| Parameter | In | Type | Required | Description |
|---|---|---|---|---|
| `reward_id` | query | string |  | Reward |
| `partner_id` | query | string |  | Partner |
| `batch_id` | query | string |  | Batch |
| `status` | query | string (staged | available | reserved | issued | expired | removed) |  | Status |
| `page` | query | integer |  | Page, from 1 |
| `page_size` | query | integer |  | Items per page |

| Status | Meaning |
|---|---|
| 200 | OK |

### GET `/admin/coupons/lookup`

**Look up a coupon by code**

The code is matched ignoring case and surrounding spaces.
Reward, batch, upload date and uploader, expiry, status and, if issued, the masked mobile, issue time, Points paid and Claim ID,
with a history of status events (staged = uploaded, available = published, issued, removed, expired) in time order. Use at the restaurant is not tracked.

| Parameter | In | Type | Required | Description |
|---|---|---|---|---|
| `code` | query | string | yes | Coupon code |

| Status | Meaning |
|---|---|
| 200 | OK |

## Admin: Dashboard

| Method | Path | Auth | Summary |
|---|---|---|---|
| GET | `/backend/api/v1/admin/dashboard/alerts` | Bearer | The Overview to-do list |
| GET | `/backend/api/v1/admin/dashboard/kpis` | Bearer | KPI dashboard with change vs the previous period |
| GET | `/backend/api/v1/admin/reports/voucher` | Bearer | Download the voucher-level Excel report |
| GET | `/backend/api/v1/admin/reports/{period}` | Bearer | Weekly or monthly KPI report as CSV |
| GET | `/backend/api/v1/admin/stock` | Bearer | Live coupon stock per reward |

### GET `/admin/dashboard/alerts`

**The Overview to-do list**

Items raised automatically, ordered Urgent, then Keep an eye on, then Done today (the group field): stock running out ("runs out in N days" at the current
claim rate), a voucher file that failed checks, a sold-out reward, vouchers expiring within 14 days, a reward waiting for details (card image or terms),
a reward whose end date is near, and a QSR API link that has not synced. Each item has a title, detail and an action {label, target}.

| Status | Meaning |
|---|---|
| 200 | OK |

### GET `/admin/dashboard/kpis`

**KPI dashboard with change vs the previous period**

Defaults to the last 7 days. Dates are IST days (YYYY-MM-DD) or RFC 3339 times; "to" is exclusive.

| Parameter | In | Type | Required | Description |
|---|---|---|---|---|
| `from` | query | string |  | Start |
| `to` | query | string |  | End (exclusive) |
| `partner_id` | query | string |  | Narrow reward and claim figures to a partner |
| `tier` | query | string (bite | feast | loot) |  | Narrow to a tier |
| `reward_id` | query | string |  | Narrow to a reward |

| Status | Meaning |
|---|---|
| 200 | OK |

### GET `/admin/reports/voucher`

**Download the voucher-level Excel report**

One .xlsx file, one sheet, one row per voucher, 18 columns (Brand, Region, Tier, Reward ID, Reward, Points cost, Voucher code, Loot set ID, Batch,
Date uploaded, Uploaded by, Status, user_id, Claim ID, Date claimed, Points paid, Date of expiry, Date removed), sorted by brand, reward and upload date.
A voucher is included if it was uploaded, claimed, expired or removed in the period. Dates are IST, DD-MM-YYYY. Claimed vouchers show the internal
user_id only, never a phone, name, email or address. The file name is FoodLoot_Vouchers_<from>_<to>.xlsx. The file holds live codes: it is confidential.

| Parameter | In | Type | Required | Description |
|---|---|---|---|---|
| `period` | query | string (last_7_days | last_30_days | campaign | custom) | yes | Period |
| `from` | query | string |  | First day, YYYY-MM-DD IST (custom) |
| `to` | query | string |  | Last day, inclusive, YYYY-MM-DD IST (custom) |
| `partner_id` | query | string |  | Brand |
| `region` | query | string (all | south_west | north_east) |  | Region group; All India rewards are included |
| `tier` | query | string (treat | bite | feast | loot) |  | Tier |
| `reward_id` | query | string |  | Reward |
| `status` | query | string (available | reserved | issued | expired | removed) |  | Voucher status |

| Status | Meaning |
|---|---|
| 200 | OK |
| 400 | Bad Request |

### GET `/admin/reports/{period}`

**Weekly or monthly KPI report as CSV**

| Parameter | In | Type | Required | Description |
|---|---|---|---|---|
| `period` | path | string (weekly | monthly) | yes | weekly or monthly |

| Status | Meaning |
|---|---|
| 200 | OK |

### GET `/admin/stock`

**Live coupon stock per reward**

| Status | Meaning |
|---|---|
| 200 | OK |

## Admin: Fraud

| Method | Path | Auth | Summary |
|---|---|---|---|
| GET | `/backend/api/v1/admin/fraud/flags` | Bearer | Fraud flags for review |
| POST | `/backend/api/v1/admin/fraud/flags/{id}/review` | Bearer | Record the outcome of a fraud flag |

### GET `/admin/fraud/flags`

**Fraud flags for review**

| Parameter | In | Type | Required | Description |
|---|---|---|---|---|
| `status` | query | string (open | confirmed | dismissed) |  | Filter |
| `page` | query | integer |  | Page, from 1 |
| `page_size` | query | integer |  | Items per page |

| Status | Meaning |
|---|---|
| 200 | OK |

### POST `/admin/fraud/flags/{id}/review`

**Record the outcome of a fraud flag**

| Parameter | In | Type | Required | Description |
|---|---|---|---|---|
| `id` | path | string | yes | Flag ID |

Request body (`dto.ReviewRequest`):

| Field | Type | Required | Notes |
|---|---|---|---|
| `note` | string |  |  |
| `outcome` | string (confirmed | dismissed) | yes |  |

```json
{
  "note": "string",
  "outcome": "string"
}
```

| Status | Meaning |
|---|---|
| 200 | OK |

## Admin: Notifications

| Method | Path | Auth | Summary |
|---|---|---|---|
| GET | `/backend/api/v1/admin/notifications` | Bearer | Notification delivery tracker |

### GET `/admin/notifications`

**Notification delivery tracker**

Notifications newest first, each with its delivery attempts (channel, outcome, devices reached, error).

| Parameter | In | Type | Required | Description |
|---|---|---|---|---|
| `status` | query | string |  | pending, sent, failed or skipped |
| `page` | query | integer |  | Page, from 1 |
| `page_size` | query | integer |  | Items per page |

| Status | Meaning |
|---|---|
| 200 | OK |

## Admin: Catalogue

| Method | Path | Auth | Summary |
|---|---|---|---|
| GET | `/backend/api/v1/admin/options` | Bearer | Option lists for admin filters and forms |
| GET | `/backend/api/v1/admin/partners` | Bearer | List partners |
| POST | `/backend/api/v1/admin/partners` | Bearer | Add a partner (QSR) |
| PUT | `/backend/api/v1/admin/partners/{id}` | Bearer | Edit a partner, including whether users see "Only X left" |
| POST | `/backend/api/v1/admin/partners/{id}/delete` | Bearer | Delete a partner that has no rewards |
| GET | `/backend/api/v1/admin/rewards` | Bearer | List rewards |
| POST | `/backend/api/v1/admin/rewards` | Bearer | Add a reward |
| GET | `/backend/api/v1/admin/rewards/{id}` | Bearer | One reward |
| PUT | `/backend/api/v1/admin/rewards/{id}` | Bearer | Edit a reward (coin cost, limits, terms, dates) |
| POST | `/backend/api/v1/admin/rewards/{id}/delete` | Bearer | Delete a reward with its coupon batches, coupons and claims |
| POST | `/backend/api/v1/admin/rewards/{id}/pause` | Bearer | Pause a reward (users see it as unavailable) |
| POST | `/backend/api/v1/admin/rewards/{id}/resume` | Bearer | Resume a paused reward |
| POST | `/backend/api/v1/admin/uploads` | Bearer | Upload an image for a partner logo or reward card |

### GET `/admin/options`

**Option lists for admin filters and forms**

Tiers with their unlock Points, region groups, reward statuses, voucher statuses and report periods, so the UI hardcodes none of them.

| Status | Meaning |
|---|---|
| 200 | OK |

### GET `/admin/partners`

**List partners**

| Status | Meaning |
|---|---|
| 200 | OK |

### POST `/admin/partners`

**Add a partner (QSR)**

Request body (`dto.PartnerRequest`):

| Field | Type | Required | Notes |
|---|---|---|---|
| `active` | boolean |  |  |
| `brand_color` | string |  |  |
| `coupon_file_layout` | object |  |  |
| `logo_url` | string |  |  |
| `name` | string | yes |  |
| `order_url` | string |  | OrderURL is the https link the voucher screen's "Order on <partner>" button opens. |
| `show_low_stock` | boolean |  |  |
| `slug` | string | yes |  |

```json
{
  "active": false,
  "brand_color": "string",
  "coupon_file_layout": {},
  "logo_url": "string",
  "name": "Domino's",
  "order_url": "https://www.dominos.co.in/order",
  "show_low_stock": false,
  "slug": "dominos"
}
```

| Status | Meaning |
|---|---|
| 201 | Created |

### PUT `/admin/partners/{id}`

**Edit a partner, including whether users see "Only X left"**

| Parameter | In | Type | Required | Description |
|---|---|---|---|---|
| `id` | path | string | yes | Partner ID |

Request body (`dto.PartnerRequest`):

| Field | Type | Required | Notes |
|---|---|---|---|
| `active` | boolean |  |  |
| `brand_color` | string |  |  |
| `coupon_file_layout` | object |  |  |
| `logo_url` | string |  |  |
| `name` | string | yes |  |
| `order_url` | string |  | OrderURL is the https link the voucher screen's "Order on <partner>" button opens. |
| `show_low_stock` | boolean |  |  |
| `slug` | string | yes |  |

```json
{
  "active": false,
  "brand_color": "string",
  "coupon_file_layout": {},
  "logo_url": "string",
  "name": "Domino's",
  "order_url": "https://www.dominos.co.in/order",
  "show_low_stock": false,
  "slug": "dominos"
}
```

| Status | Meaning |
|---|---|
| 200 | OK |

### POST `/admin/partners/{id}/delete`

**Delete a partner that has no rewards**

409 while the partner still has rewards or a voucher feed.

| Parameter | In | Type | Required | Description |
|---|---|---|---|---|
| `id` | path | string | yes | Partner ID |

| Status | Meaning |
|---|---|
| 200 | OK |
| 409 | Conflict |

### GET `/admin/rewards`

**List rewards**

| Parameter | In | Type | Required | Description |
|---|---|---|---|---|
| `partner_id` | query | string |  | Filter by partner |

| Status | Meaning |
|---|---|
| 200 | OK |

### POST `/admin/rewards`

**Add a reward**

A Loot reward must total Rs 9,999 (face value x coupons per claim) and cost 54,600 Points (every reward's cost must sit in its tier's band, see GET /admin/options tiers[].min_points and max_points). Changes apply to new claims only.

Request body (`dto.RewardRequest`):

| Field | Type | Required | Notes |
|---|---|---|---|
| `coin_cost` | integer | yes |  |
| `coupons_per_claim` | integer | yes |  |
| `daily_limit` | integer |  |  |
| `ends_at` | string | yes |  |
| `face_value_inr` | integer | yes |  |
| `image_url` | string |  | ImageURL is the card image (JPG, 1200 x 800). Until it and the terms are set the reward shows on Overview as waiting for details. |
| `low_stock_level` | integer |  |  |
| `minimum_order` | string |  |  |
| `monthly_limit` | integer |  |  |
| `name` | string | yes |  |
| `offer_text` | string | yes |  |
| `partner_id` | string | yes |  |
| `regions` | array of string |  | Regions is where the reward is offered: all, south_west and/or north_east. Empty means all. |
| `sort_order` | integer |  |  |
| `starts_at` | string | yes |  |
| `subtitle` | string |  |  |
| `terms` | string |  |  |
| `tier` | string (treat | bite | feast | loot) | yes |  |

```json
{
  "coin_cost": 100,
  "coupons_per_claim": 1,
  "daily_limit": 0,
  "ends_at": "string",
  "face_value_inr": 20,
  "image_url": "string",
  "low_stock_level": 100,
  "minimum_order": "Rs 399 before taxes",
  "monthly_limit": 0,
  "name": "Rs 20 off",
  "offer_text": "Rs 20 off on orders above Rs 70",
  "partner_id": "string",
  "regions": [
    "string"
  ],
  "sort_order": 0,
  "starts_at": "string",
  "subtitle": "+ Rs 100 Paytm cashback",
  "terms": "string",
  "tier": "string"
}
```

| Status | Meaning |
|---|---|
| 201 | Created |
| 400 | Bad Request |

### GET `/admin/rewards/{id}`

**One reward**

| Parameter | In | Type | Required | Description |
|---|---|---|---|---|
| `id` | path | string | yes | Reward ID |

| Status | Meaning |
|---|---|
| 200 | OK |

### PUT `/admin/rewards/{id}`

**Edit a reward (coin cost, limits, terms, dates)**

| Parameter | In | Type | Required | Description |
|---|---|---|---|---|
| `id` | path | string | yes | Reward ID |

Request body (`dto.RewardRequest`):

| Field | Type | Required | Notes |
|---|---|---|---|
| `coin_cost` | integer | yes |  |
| `coupons_per_claim` | integer | yes |  |
| `daily_limit` | integer |  |  |
| `ends_at` | string | yes |  |
| `face_value_inr` | integer | yes |  |
| `image_url` | string |  | ImageURL is the card image (JPG, 1200 x 800). Until it and the terms are set the reward shows on Overview as waiting for details. |
| `low_stock_level` | integer |  |  |
| `minimum_order` | string |  |  |
| `monthly_limit` | integer |  |  |
| `name` | string | yes |  |
| `offer_text` | string | yes |  |
| `partner_id` | string | yes |  |
| `regions` | array of string |  | Regions is where the reward is offered: all, south_west and/or north_east. Empty means all. |
| `sort_order` | integer |  |  |
| `starts_at` | string | yes |  |
| `subtitle` | string |  |  |
| `terms` | string |  |  |
| `tier` | string (treat | bite | feast | loot) | yes |  |

```json
{
  "coin_cost": 100,
  "coupons_per_claim": 1,
  "daily_limit": 0,
  "ends_at": "string",
  "face_value_inr": 20,
  "image_url": "string",
  "low_stock_level": 100,
  "minimum_order": "Rs 399 before taxes",
  "monthly_limit": 0,
  "name": "Rs 20 off",
  "offer_text": "Rs 20 off on orders above Rs 70",
  "partner_id": "string",
  "regions": [
    "string"
  ],
  "sort_order": 0,
  "starts_at": "string",
  "subtitle": "+ Rs 100 Paytm cashback",
  "terms": "string",
  "tier": "string"
}
```

| Status | Meaning |
|---|---|
| 200 | OK |

### POST `/admin/rewards/{id}/delete`

**Delete a reward with its coupon batches, coupons and claims**

Refused with 409 while any coupon of the reward is claimed by a user, or a voucher feed delivers to it. force=true removes the claims too, but only when the server runs with ALLOW_FORCE_DELETE=true (test environments); otherwise 403.

| Parameter | In | Type | Required | Description |
|---|---|---|---|---|
| `id` | path | string | yes | Reward ID |
| `force` | query | boolean |  | Also delete claims by users (test environments only) |

| Status | Meaning |
|---|---|
| 200 | OK |
| 403 | Forbidden |
| 409 | Conflict |

### POST `/admin/rewards/{id}/pause`

**Pause a reward (users see it as unavailable)**

| Parameter | In | Type | Required | Description |
|---|---|---|---|---|
| `id` | path | string | yes | Reward ID |

| Status | Meaning |
|---|---|
| 200 | OK |

### POST `/admin/rewards/{id}/resume`

**Resume a paused reward**

| Parameter | In | Type | Required | Description |
|---|---|---|---|---|
| `id` | path | string | yes | Reward ID |

| Status | Meaning |
|---|---|
| 200 | OK |

### POST `/admin/uploads`

**Upload an image for a partner logo or reward card**

Multipart field "file": PNG, JPG, WebP or SVG up to 5 MB. The real content type is checked from the bytes, not the file name; SVG with scripts or event handlers is refused.
Returns the public URL to paste into a partner's logo_url or a reward's image_url. Answers 503 when no media bucket is configured (MEDIA_BUCKET).

| Parameter | In | Type | Required | Description |
|---|---|---|---|---|
| `file` | formData | file | yes | PNG, JPG, WebP or SVG, up to 5 MB |

| Status | Meaning |
|---|---|
| 201 | Created |
| 400 | Bad Request |
| 503 | Service Unavailable |

## Admin: Settings

| Method | Path | Auth | Summary |
|---|---|---|---|
| GET | `/backend/api/v1/admin/settings` | Bearer | Programme settings |
| PUT | `/backend/api/v1/admin/settings` | Bearer | Change programme settings (super admin) |

### GET `/admin/settings`

**Programme settings**

| Status | Meaning |
|---|---|
| 200 | OK |

### PUT `/admin/settings`

**Change programme settings (super admin)**

The streaks switch, the coin's name and the support channels shown to users.

Request body (`dto.SettingsRequest`):

| Field | Type | Required | Notes |
|---|---|---|---|
| `coin_name` | string | yes |  |
| `streaks_enabled` | boolean |  |  |
| `support_email` | string |  |  |
| `support_phone` | string |  |  |
| `support_url` | string |  |  |

```json
{
  "coin_name": "sips",
  "streaks_enabled": false,
  "support_email": "string",
  "support_phone": "string",
  "support_url": "string"
}
```

| Status | Meaning |
|---|---|
| 200 | OK |

## Admin: Voucher feeds

| Method | Path | Auth | Summary |
|---|---|---|---|
| GET | `/backend/api/v1/admin/voucher-feeds` | Bearer | QSR API links with when each last synced |
| POST | `/backend/api/v1/admin/voucher-feeds` | Bearer | Register a QSR API link for vouchers |
| POST | `/backend/api/v1/admin/voucher-feeds/{id}/delete` | Bearer | Remove a QSR API link (vouchers it already delivered stay live) |
| POST | `/backend/api/v1/admin/voucher-feeds/{id}/sync` | Bearer | Check a QSR API link now instead of waiting for the hourly job |

### GET `/admin/voucher-feeds`

**QSR API links with when each last synced**

| Status | Meaning |
|---|---|
| 200 | OK |

### POST `/admin/voucher-feeds`

**Register a QSR API link for vouchers**

A feed URL plus access key, checked every hour for new vouchers (PRD section 14). New codes are checked like a file's and the good ones go live at once;
codes already delivered are skipped, so repeat checks add nothing. The key is stored encrypted and is never returned. The URL must be https.

Request body (`dto.FeedRequest`):

| Field | Type | Required | Notes |
|---|---|---|---|
| `access_key` | string | yes |  |
| `name` | string |  |  |
| `partner_id` | string | yes |  |
| `reward_id` | string |  |  |
| `url` | string | yes |  |

```json
{
  "access_key": "string",
  "name": "Domino's API",
  "partner_id": "string",
  "reward_id": "string",
  "url": "https://api.partner.example/vouchers"
}
```

| Status | Meaning |
|---|---|
| 201 | Created |

### POST `/admin/voucher-feeds/{id}/delete`

**Remove a QSR API link (vouchers it already delivered stay live)**

| Parameter | In | Type | Required | Description |
|---|---|---|---|---|
| `id` | path | string | yes | Feed ID |

| Status | Meaning |
|---|---|
| 200 | OK |

### POST `/admin/voucher-feeds/{id}/sync`

**Check a QSR API link now instead of waiting for the hourly job**

Returns the feed with its new last_synced_at, or last_error if the check failed.

| Parameter | In | Type | Required | Description |
|---|---|---|---|---|
| `id` | path | string | yes | Feed ID |

| Status | Meaning |
|---|---|
| 200 | OK |

## Auth

| Method | Path | Auth | Summary |
|---|---|---|---|
| POST | `/backend/api/v1/auth/logout` | none | Log out |
| POST | `/backend/api/v1/auth/otp/request` | none | Send a login OTP |
| POST | `/backend/api/v1/auth/otp/verify` | none | Verify the OTP and sign in |
| POST | `/backend/api/v1/auth/refresh` | none | Exchange a refresh token for a new session |

### POST `/auth/logout`

**Log out**

Request body (`dto.RefreshRequest`):

| Field | Type | Required | Notes |
|---|---|---|---|
| `refresh_token` | string | yes |  |

```json
{
  "refresh_token": "string"
}
```

| Status | Meaning |
|---|---|
| 200 | OK |

### POST `/auth/otp/request`

**Send a login OTP**

Starts login or sign-up. Limits: one request per 30 seconds and five per hour per number.

Request body (`dto.OTPRequest`):

| Field | Type | Required | Notes |
|---|---|---|---|
| `mobile` | string | yes |  |

```json
{
  "mobile": "9876543210"
}
```

| Status | Meaning |
|---|---|
| 200 | OK |
| 400 | Bad Request |
| 429 | Too Many Requests |
| 503 | Service Unavailable |

### POST `/auth/otp/verify`

**Verify the OTP and sign in**

Creates the account on first success. needs_profile is true until the first-time name and terms step is done.

Request body (`dto.OTPVerifyRequest`):

| Field | Type | Required | Notes |
|---|---|---|---|
| `mobile` | string | yes |  |
| `otp` | string | yes |  |

```json
{
  "mobile": "9876543210",
  "otp": "123456"
}
```

| Status | Meaning |
|---|---|
| 200 | OK |
| 400 | Bad Request |
| 429 | Too Many Requests |

### POST `/auth/refresh`

**Exchange a refresh token for a new session**

Refresh tokens rotate: each works once. Presenting a used one revokes the whole family.

Request body (`dto.RefreshRequest`):

| Field | Type | Required | Notes |
|---|---|---|---|
| `refresh_token` | string | yes |  |

```json
{
  "refresh_token": "string"
}
```

| Status | Meaning |
|---|---|
| 200 | OK |
| 401 | Unauthorized |

## Codes

| Method | Path | Auth | Summary |
|---|---|---|---|
| GET | `/backend/api/v1/codes/allowance` | Bearer | Today's code allowance |
| POST | `/backend/api/v1/codes/redeem` | Bearer | Enter a pack code |
| GET | `/backend/api/v1/codes/redeem/{key}` | Bearer | Where a code entry stands (poll after "confirming") |

### GET `/codes/allowance`

**Today's code allowance**

Valid codes used today (limit two, IST), rejected attempts left today (limit five) and, when the five are used up, when code entry reopens (24 hours after the fifth).

| Status | Meaning |
|---|---|
| 200 | OK |

### POST `/codes/redeem`

**Enter a pack code**

Checks the code with Mix Code and credits Points once. Result is valid, invalid, used, ineligible, limit (one valid code a day or nine a month, IST; limit_type says which),
locked (five rejected attempts in an IST day block code entry for 24 hours) or confirming. Wrong, mistyped, malformed, expired, non-Food Loot
and already-used codes each count as one rejected attempt (tries_left counts down; the fifth sets blocked_until). Service errors, confirming and
a repeat of the same request do not count. A burst over 10 requests a minute per user answers 429. confirming (HTTP 200) means Mix Code is slow: the code is not used up, the Points are added
as soon as it answers, and the client polls GET /codes/redeem/{key} with the same Idempotency-Key until the result is no longer confirming.
A technical failure answers 503 and leaves the code usable. Send an Idempotency-Key to make retries safe.

| Parameter | In | Type | Required | Description |
|---|---|---|---|---|
| `Idempotency-Key` | header | string |  | Makes a retried request count once |

Request body (`dto.RedeemRequest`):

| Field | Type | Required | Notes |
|---|---|---|---|
| `code` | string | yes |  |

```json
{
  "code": "AB12-CD34-EF"
}
```

| Status | Meaning |
|---|---|
| 200 | OK |
| 400 | Bad Request |
| 403 | Forbidden |
| 503 | Service Unavailable |

### GET `/codes/redeem/{key}`

**Where a code entry stands (poll after "confirming")**

Send the Idempotency-Key of the original POST /codes/redeem as {key}. Returns the same shape: confirming while Mix Code has not answered,
then valid (with the Points and new balance) or the rejection. A technical failure answers 503 and the code is usable again. 404 if no entry has that key.

| Parameter | In | Type | Required | Description |
|---|---|---|---|---|
| `key` | path | string | yes | Idempotency-Key used on the original request |

| Status | Meaning |
|---|---|
| 200 | OK |
| 404 | Not Found |
| 503 | Service Unavailable |

## Public

| Method | Path | Auth | Summary |
|---|---|---|---|
| GET | `/backend/api/v1/config` | none | Public campaign configuration |
| GET | `/backend/api/v1/content` | none | All CMS content |
| GET | `/backend/api/v1/content/{key}` | none | One CMS content block |
| GET | `/backend/api/v1/media` | none | CMS media assets |
| POST | `/backend/api/v1/track/{event}` | none | Count a client event for the dashboard |

### GET `/config`

**Public campaign configuration**

What the site needs before login: dates, the coin's name, the Loot goal and support channels. It never includes the earning formula.

| Status | Meaning |
|---|---|
| 200 | OK |

### GET `/content`

**All CMS content**

Campaign copy, partner content and FAQs from the CMS in one call. The site reads this instead of the CMS. A block that cannot be loaded is listed in "unavailable" and left out.

| Status | Meaning |
|---|---|
| 200 | OK |
| 503 | Service Unavailable |

### GET `/content/{key}`

**One CMS content block**

| Parameter | In | Type | Required | Description |
|---|---|---|---|---|
| `key` | path | string (campaign | partners | faqs) | yes | Content block |

| Status | Meaning |
|---|---|
| 200 | OK |
| 404 | Not Found |
| 503 | Service Unavailable |

### GET `/media`

**CMS media assets**

Every file in the CMS media library (images and other uploads) with absolute URLs, newest first. The site reads this instead of the CMS.

| Status | Meaning |
|---|---|
| 200 | OK |
| 503 | Service Unavailable |

### POST `/track/{event}`

**Count a client event for the dashboard**

Accepts qr_landing and support_click. Nothing personal is read or stored; GA4 carries the rest of the funnel.

| Parameter | In | Type | Required | Description |
|---|---|---|---|---|
| `event` | path | string (qr_landing | support_click) | yes | Event name |

| Status | Meaning |
|---|---|
| 204 | No Content |
| 400 | Bad Request |

## Rewards

| Method | Path | Auth | Summary |
|---|---|---|---|
| GET | `/backend/api/v1/home/partners` | Bearer | Partners with this user's offers |
| GET | `/backend/api/v1/partners` | Bearer | Reward partners (QSRs) |
| GET | `/backend/api/v1/rewards` | Bearer | Reward catalogue |
| GET | `/backend/api/v1/rewards/{id}` | Bearer | One reward |
| POST | `/backend/api/v1/rewards/{id}/claim` | Bearer | Claim a reward |
| GET | `/backend/api/v1/wins` | Bearer | My wins |

### GET `/home/partners`

**Partners with this user's offers**

Every active partner with its offer count, how many the user can claim now, and its first offers, for the Home brand tiles.

| Parameter | In | Type | Required | Description |
|---|---|---|---|---|
| `offers_per_partner` | query | integer |  | Offers returned per partner, 1 to 20 |

| Status | Meaning |
|---|---|
| 200 | OK |

### GET `/partners`

**Reward partners (QSRs)**

| Status | Meaning |
|---|---|
| 200 | OK |

### GET `/rewards`

**Reward catalogue**

Every reward with whether this user can claim it now. Greyed-out tiles carry a reason (need_more_coins, sold_out, limit_reached, paused...).

| Parameter | In | Type | Required | Description |
|---|---|---|---|---|
| `partner_id` | query | string |  | Filter by partner |
| `tier` | query | string (treat | bite | feast | loot) |  | Filter by tier |
| `eligible` | query | boolean |  | Only rewards claimable now |
| `search` | query | string |  | Brand name search, case-insensitive; query is accepted as an alias |
| `sort` | query | string (points_asc | points_desc | value_asc | value_desc) |  | Sort order; empty means value_asc (Value: low to high). asc and desc are accepted as points_asc and points_desc |
| `page` | query | integer |  | Page number, from 1 |
| `page_size` | query | integer |  | Items per page, 1 to 200 |

| Status | Meaning |
|---|---|
| 200 | OK |

### GET `/rewards/{id}`

**One reward**

| Parameter | In | Type | Required | Description |
|---|---|---|---|---|
| `id` | path | string | yes | Reward ID |

| Status | Meaning |
|---|---|
| 200 | OK |
| 404 | Not Found |

### POST `/rewards/{id}/claim`

**Claim a reward**

Rechecks Points, limits and stock, issues the coupon, then deducts Points, all in one step.
Failures leave Points and stock untouched. Repeating the same Idempotency-Key returns the same coupon and charges nothing more.

| Parameter | In | Type | Required | Description |
|---|---|---|---|---|
| `Idempotency-Key` | header | string | yes | One key per claim attempt |
| `id` | path | string | yes | Reward ID |

| Status | Meaning |
|---|---|
| 200 | OK |
| 400 | Bad Request |
| 409 | SOLD_OUT, INSUFFICIENT_COINS, CLAIM_LIMIT_REACHED, REWARD_UNAVAILABLE |

### GET `/wins`

**My wins**

One page of claimed coupons with code and expiry date, newest first. There is no separate expired screen.

| Parameter | In | Type | Required | Description |
|---|---|---|---|---|
| `page` | query | integer |  | Page number, from 1 |
| `page_size` | query | integer |  | Items per page, 1 to 200 |

| Status | Meaning |
|---|---|
| 200 | OK |

## Loot

| Method | Path | Auth | Summary |
|---|---|---|---|
| GET | `/backend/api/v1/loot` | Bearer | The Loot page |
| POST | `/backend/api/v1/loot/claim` | Bearer | Claim the Loot from a partner |

### GET `/loot`

**The Loot page**

Progress towards the Rs 9,999 Loot and the partner options the user can choose from.

| Status | Meaning |
|---|---|
| 200 | OK |

### POST `/loot/claim`

**Claim the Loot from a partner**

Unlocks at 54,600 Points. One per user, from the partner they pick. The coupons total exactly Rs 9,999.

| Parameter | In | Type | Required | Description |
|---|---|---|---|---|
| `Idempotency-Key` | header | string | yes | One key per claim attempt |

Request body (`dto.LootClaimRequest`):

| Field | Type | Required | Notes |
|---|---|---|---|
| `partner_id` | string | yes |  |

```json
{
  "partner_id": "string"
}
```

| Status | Meaning |
|---|---|
| 200 | OK |
| 409 | LOOT_LOCKED, LOOT_ALREADY_CLAIMED, SOLD_OUT, REWARD_UNAVAILABLE |

## Profile

| Method | Path | Auth | Summary |
|---|---|---|---|
| GET | `/backend/api/v1/me` | Bearer | My profile |
| PUT | `/backend/api/v1/me/address` | Bearer | Save my delivery address (for physical vouchers) |
| GET | `/backend/api/v1/me/answers` | Bearer | The user's answers to the profile taste questions |
| PUT | `/backend/api/v1/me/answers` | Bearer | Save answers to the profile taste questions |
| POST | `/backend/api/v1/me/onboarding` | Bearer | Complete the first-time profile |
| POST | `/backend/api/v1/me/update` | Bearer | Edit my name and email |

### GET `/me`

**My profile**

| Status | Meaning |
|---|---|
| 200 | OK |
| 401 | Unauthorized |

### PUT `/me/address`

**Save my delivery address (for physical vouchers)**

Request body (`dto.AddressDTO`):

| Field | Type | Required | Notes |
|---|---|---|---|
| `city` | string |  |  |
| `line1` | string |  |  |
| `line2` | string |  |  |
| `pincode` | string |  |  |
| `state` | string |  |  |

```json
{
  "city": "Bengaluru",
  "line1": "12 MG Road",
  "line2": "string",
  "pincode": "560001",
  "state": "Karnataka"
}
```

| Status | Meaning |
|---|---|
| 200 | OK |

### GET `/me/answers`

**The user's answers to the profile taste questions**

| Status | Meaning |
|---|---|
| 200 | OK |

### PUT `/me/answers`

**Save answers to the profile taste questions**

Any subset of the questions; an answer sent again replaces the earlier one.

Request body (`dto.AnswersRequest`):

| Field | Type | Required | Notes |
|---|---|---|---|
| `answers` | object | yes |  |

```json
{
  "answers": {}
}
```

| Status | Meaning |
|---|---|
| 200 | OK |

### POST `/me/onboarding`

**Complete the first-time profile**

Name and the terms tick are compulsory; email and address are optional. Allowed once.

Request body (`dto.OnboardingRequest`):

| Field | Type | Required | Notes |
|---|---|---|---|
| `accepted_terms` | boolean |  |  |
| `address` | dto.AddressDTO |  |  |
| `email` | string |  |  |
| `name` | string | yes |  |

```json
{
  "accepted_terms": true,
  "address": {
    "city": "Bengaluru",
    "line1": "12 MG Road",
    "line2": "string",
    "pincode": "560001",
    "state": "Karnataka"
  },
  "email": "asha@example.com",
  "name": "Asha Rao"
}
```

| Status | Meaning |
|---|---|
| 200 | OK |
| 400 | Bad Request |
| 409 | Conflict |

### POST `/me/update`

**Edit my name and email**

Request body (`dto.UpdateProfileRequest`):

| Field | Type | Required | Notes |
|---|---|---|---|
| `email` | string |  |  |
| `name` | string | yes |  |

```json
{
  "email": "asha@example.com",
  "name": "Asha Rao"
}
```

| Status | Meaning |
|---|---|
| 200 | OK |
| 400 | Bad Request |

## Notifications

| Method | Path | Auth | Summary |
|---|---|---|---|
| POST | `/backend/api/v1/me/devices` | Bearer | Register a web push token |
| POST | `/backend/api/v1/me/devices/remove` | Bearer | Remove a web push token |

### POST `/me/devices`

**Register a web push token**

Declining notifications never blocks anything: simply do not call this.

Request body (`dto.DeviceRequest`):

| Field | Type | Required | Notes |
|---|---|---|---|
| `platform` | string |  |  |
| `token` | string | yes |  |

```json
{
  "platform": "web",
  "token": "string"
}
```

| Status | Meaning |
|---|---|
| 200 | OK |

### POST `/me/devices/remove`

**Remove a web push token**

Request body (`dto.DeviceRequest`):

| Field | Type | Required | Notes |
|---|---|---|---|
| `platform` | string |  |  |
| `token` | string | yes |  |

```json
{
  "platform": "web",
  "token": "string"
}
```

| Status | Meaning |
|---|---|
| 200 | OK |

## Ops

| Method | Path | Auth | Summary |
|---|---|---|---|
| POST | `/backend/api/v1/ops/users/reset-daily-limit` | Bearer | Reset a user's code limits for today |

### POST `/ops/users/reset-daily-limit`

**Reset a user's code limits for today**

Operations only. Gives the user with this mobile number a fresh day: one valid code, five rejected attempts and no 24 hour block. Entries and Points stay on record; they just stop counting towards today's limits. The monthly cap of nine still counts them.

Request body (`dto.ResetDailyLimitRequest`):

| Field | Type | Required | Notes |
|---|---|---|---|
| `mobile` | string | yes |  |

```json
{
  "mobile": "9876543210"
}
```

| Status | Meaning |
|---|---|
| 200 | OK |
| 401 | Unauthorized |
| 404 | Not Found |

## Wallet

| Method | Path | Auth | Summary |
|---|---|---|---|
| GET | `/backend/api/v1/wallet` | Bearer | My wallet and progress to the Loot |
| GET | `/backend/api/v1/wallet/entries` | Bearer | Earned or Spent history |

### GET `/wallet`

**My wallet and progress to the Loot**

| Status | Meaning |
|---|---|
| 200 | OK |

### GET `/wallet/entries`

**Earned or Spent history**

| Parameter | In | Type | Required | Description |
|---|---|---|---|---|
| `type` | query | string (earned | spent) |  | earned or spent; omit for both |
| `page` | query | integer |  | Page, from 1 |
| `page_size` | query | integer |  | Items per page, up to 200 |

| Status | Meaning |
|---|---|
| 200 | OK |
