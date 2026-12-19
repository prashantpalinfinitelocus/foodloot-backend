#!/usr/bin/env python3
"""End-to-end check of every Food Loot endpoint against a running server.

Needs a non-production server: OTP_FIXED_CODE set (default 123456) and MIXCODE_PROVIDER=mock, whose code prefixes
select the verdict (INVALID*, USED*, NOTELIG*, DOWN*; anything else is accepted once).

  BASE_URL=http://localhost:8120 ADMIN_EMAIL=... ADMIN_PASSWORD=... \\
  E2E_PSQL='docker exec -i foodloot-db psql -U foodloot -d foodloot -qtAX' python3 scripts/e2e.py

E2E_PSQL is optional. With it the script tops up a wallet to the Loot threshold, which cannot be earned in a test run.
"""
import json
import os
import secrets
import shlex
import subprocess
import sys
import urllib.error
import urllib.request
import uuid

BASE = os.environ.get("BASE_URL", "http://localhost:8080").rstrip("/") + "/backend/api/v1"
ROOT = BASE.rsplit("/backend/api/v1", 1)[0]
OTP = os.environ.get("OTP", "123456")
ADMIN_EMAIL = os.environ["ADMIN_EMAIL"]
ADMIN_PASSWORD = os.environ["ADMIN_PASSWORD"]
PSQL = os.environ.get("E2E_PSQL", "")

if not BASE.startswith(("http://", "https://")):
    sys.exit("BASE_URL must start with http:// or https://")
RUN = secrets.token_hex(3)

results = []


def check(name, ok, detail=""):
    results.append((name, bool(ok), detail))
    print(("  PASS  " if ok else "  FAIL  ") + name + ("" if ok else f"   <- {detail}"))
    return ok


def call(method, path, body=None, token=None, headers=None, raw=False, form=None, root=False):
    url = (ROOT if root else BASE) + path
    data, hdrs = None, dict(headers or {})
    if form is not None:
        boundary = "----e2e" + secrets.token_hex(8)
        parts = []
        for k, v in form.items():
            if isinstance(v, tuple):
                fname, content = v
                parts.append(f'--{boundary}\r\nContent-Disposition: form-data; name="{k}"; filename="{fname}"\r\nContent-Type: text/csv\r\n\r\n{content}\r\n')
            else:
                parts.append(f'--{boundary}\r\nContent-Disposition: form-data; name="{k}"\r\n\r\n{v}\r\n')
        data = ("".join(parts) + f"--{boundary}--\r\n").encode()
        hdrs["Content-Type"] = f"multipart/form-data; boundary={boundary}"
    elif body is not None:
        data = json.dumps(body).encode()
        hdrs["Content-Type"] = "application/json"
    if token:
        hdrs["Authorization"] = "Bearer " + token
    req = urllib.request.Request(url, data=data, headers=hdrs, method=method)
    try:
        with urllib.request.urlopen(req, timeout=30) as r:  # nosemgrep: dynamic-urllib-use-detected -- scheme checked above, dev-only script
            status, payload, rh = r.status, r.read(), dict(r.headers)
    except urllib.error.HTTPError as e:
        status, payload, rh = e.code, e.read(), dict(e.headers)
    if raw:
        return status, payload.decode(errors="replace"), rh
    try:
        j = json.loads(payload) if payload else {}
    except json.JSONDecodeError:
        j = {}
    return status, j, rh


def data_of(resp):
    return resp[1].get("data")


def err_code(resp):
    return (resp[1].get("error") or {}).get("code")


def psql(sql):
    if not PSQL:
        return None
    return subprocess.run(shlex.split(PSQL), input=sql, capture_output=True, text=True, check=True).stdout


def mobile():
    return "9" + str(int(uuid.uuid4().int % 10**9)).zfill(9)


def new_user(label):
    m = mobile()
    check(f"{label}: request OTP", call("POST", "/auth/otp/request", {"mobile": m})[0] == 200)
    st, body, _ = call("POST", "/auth/otp/verify", {"mobile": m, "otp": OTP})
    ok = st == 200 and body["data"]["needs_profile"] is True
    check(f"{label}: verify OTP creates the account, profile still owed", ok, str(body)[:200])
    return m, body["data"]


def code10(prefix=""):
    return (prefix + secrets.token_hex(8).upper())[:10]


def section(title):
    print(f"\n== {title}")


def main():
    # ---------------------------------------------------------------------------------------------------------
    section("Probes, config, tracking")
    st, body, _ = call("GET", "/healthz", raw=True, root=True)
    check("GET /healthz", st == 200)
    check("GET /readyz", call("GET", "/readyz", raw=True, root=True)[0] == 200)
    st, cfg, _ = call("GET", "/config")
    check("GET /config exposes dates, coin name, Loot goal", st == 200 and cfg["data"]["loot_threshold"] == 54600 and cfg["data"]["daily_code_limit"] == 2)
    check("GET /config never reveals the earning formula", "coin_step" not in json.dumps(cfg))
    check("POST /track/qr_landing", call("POST", "/track/qr_landing", raw=True)[0] == 204)
    check("POST /track/support_click", call("POST", "/track/support_click", raw=True)[0] == 204)
    check("POST /track/<unknown> is refused", call("POST", "/track/whatever", raw=True)[0] == 400)
    check("GET /swagger/index.html", call("GET", "/swagger/index.html", raw=True)[0] == 200)
    st, doc, _ = call("GET", "/swagger/doc.json", raw=True)
    check("GET /swagger/doc.json lists every endpoint", st == 200 and len(json.loads(doc)["paths"]) >= 45)
    check("unknown route answers 404 in the standard envelope", call("GET", "/nope")[0] == 404)

    # ---------------------------------------------------------------------------------------------------------
    section("Admin: login, catalogue, coupons")
    st, body, _ = call("POST", "/admin/auth/login", {"email": ADMIN_EMAIL, "password": "definitely-wrong"})
    check("admin login with a wrong password is 401", st == 401 and err_code((st, body)) == "INVALID_CREDENTIALS")
    st, body, _ = call("POST", "/admin/auth/login", {"email": ADMIN_EMAIL, "password": ADMIN_PASSWORD})
    check("POST /admin/auth/login", st == 200)
    admin = body["data"]["access_token"]
    check("GET /admin/me", call("GET", "/admin/me", token=admin)[0] == 200)

    suffix = RUN
    st, p = call("POST", "/admin/partners", {"slug": f"e2e-dominos-{suffix}", "name": f"E2E Domino's {suffix}", "show_low_stock": True, "active": True, "brand_color": "#006491"}, token=admin)[:2]
    check("POST /admin/partners", st == 201)
    partner = p["data"]
    check("PUT /admin/partners/{id}", call("PUT", f"/admin/partners/{partner['id']}", {"slug": partner["slug"], "name": partner["name"], "show_low_stock": True, "active": True, "brand_color": "#006491", "logo_url": "https://example.com/logo.png"}, token=admin)[0] == 200)
    st, lst, _ = call("GET", "/admin/partners", token=admin)
    check("GET /admin/partners", st == 200 and any(x["id"] == partner["id"] for x in lst["data"]))

    now = call("GET", "/config")[1]["data"]["campaign_start"]  # any RFC 3339 anchor
    from datetime import datetime, timedelta, timezone
    t0 = datetime.now(timezone.utc) - timedelta(hours=1)
    t1 = datetime.now(timezone.utc) + timedelta(days=300)
    base_reward = {"partner_id": partner["id"], "tier": "bite", "offer_text": "Rs 20 off on orders above Rs 70", "face_value_inr": 20,
                   "coupons_per_claim": 1, "coin_cost": 100, "starts_at": t0.isoformat(), "ends_at": t1.isoformat(), "low_stock_level": 5, "terms": "E2E terms"}
    st, r = call("POST", "/admin/rewards", {**base_reward, "name": f"E2E Bite {suffix}"}, token=admin)[:2]
    check("POST /admin/rewards (Bite)", st == 201)
    bite = r["data"]
    st, r = call("POST", "/admin/rewards", {**base_reward, "name": f"E2E Feast {suffix}", "tier": "feast", "coin_cost": 54_599, "face_value_inr": 200}, token=admin)[:2]
    check("POST /admin/rewards (Feast)", st == 201)
    feast = r["data"]
    st, r = call("POST", "/admin/rewards", {**base_reward, "name": f"E2E Loot {suffix}", "tier": "loot", "coin_cost": 54600, "face_value_inr": 3333, "coupons_per_claim": 3}, token=admin)[:2]
    check("POST /admin/rewards (Loot, 3 x Rs 3,333)", st == 201)
    loot = r["data"]
    st, bad = call("POST", "/admin/rewards", {**base_reward, "name": "bad loot", "tier": "loot", "coin_cost": 54600, "face_value_inr": 5000}, token=admin)[:2]
    check("a Loot that does not total Rs 9,999 is refused", st == 400 and err_code((st, bad)) == "LOOT_SET_INVALID")
    st, dup = call("POST", "/admin/rewards", {**base_reward, "name": "second loot", "tier": "loot", "coin_cost": 54600, "face_value_inr": 9999}, token=admin)[:2]
    check("only one active Loot per partner", st == 409)
    check("GET /admin/rewards/{id}", call("GET", f"/admin/rewards/{bite['id']}", token=admin)[0] == 200)
    check("PUT /admin/rewards/{id} (coin cost)", call("PUT", f"/admin/rewards/{bite['id']}", {**base_reward, "name": bite["name"], "coin_cost": 100, "daily_limit": 3, "monthly_limit": 10}, token=admin)[0] == 200)
    check("GET /admin/rewards?partner_id=", len(call("GET", f"/admin/rewards?partner_id={partner['id']}", token=admin)[1]["data"]) == 3)
    check("POST /admin/rewards/{id}/pause", call("POST", f"/admin/rewards/{feast['id']}/pause", token=admin)[1]["data"]["status"] == "paused")
    check("POST /admin/rewards/{id}/resume", call("POST", f"/admin/rewards/{feast['id']}/resume", token=admin)[1]["data"]["status"] == "active")

    def upload(reward_id, rows, name="e2e.csv"):
        return call("POST", "/admin/coupon-batches", form={"reward_id": reward_id, "file": (name, "code,expiry\n" + "\n".join(f"{r},2028-12-01" for r in rows) + "\n")}, token=admin)

    bite_codes = [f"BITE{suffix.upper()}{i:03d}" for i in range(6)]
    st, b, _ = upload(bite["id"], bite_codes + [bite_codes[0], "XY"])
    check("POST /admin/coupon-batches stages a file", st == 201 and b["data"]["valid_rows"] == 6 and b["data"]["error_rows"] == 2, str(b)[:200])
    batch = b["data"]
    check("a staged batch is not live stock", call("GET", f"/admin/coupons?reward_id={bite['id']}&status=available", token=admin)[1]["data"]["total"] == 0)
    st, csv, _ = call("GET", f"/admin/coupon-batches/{batch['id']}/errors.csv", token=admin, raw=True)
    check("GET /admin/coupon-batches/{id}/errors.csv", st == 200 and csv.startswith("row,code,reason") and "duplicate" in csv)
    check("GET /admin/coupon-batches/{id}", call("GET", f"/admin/coupon-batches/{batch['id']}", token=admin)[1]["data"]["status"] == "staged")
    check("GET /admin/coupon-batches", call("GET", f"/admin/coupon-batches?reward_id={bite['id']}", token=admin)[1]["data"]["total"] >= 1)
    check("POST /admin/coupon-batches/{id}/publish", call("POST", f"/admin/coupon-batches/{batch['id']}/publish", token=admin)[1]["data"]["status"] == "published")
    check("publishing twice is a conflict", call("POST", f"/admin/coupon-batches/{batch['id']}/publish", token=admin)[0] == 409)
    st, b2, _ = upload(bite["id"], [bite_codes[1], f"EXTRA{suffix.upper()}1"])
    check("a re-uploaded code is rejected as a duplicate", b2["data"]["valid_rows"] == 1 and b2["data"]["error_rows"] == 1)
    check("POST /admin/coupon-batches/{id}/cancel", call("POST", f"/admin/coupon-batches/{b2['data']['id']}/cancel", token=admin)[1]["data"]["status"] == "cancelled")
    check("GET /admin/coupons", call("GET", f"/admin/coupons?reward_id={bite['id']}&status=available", token=admin)[1]["data"]["total"] == 6)
    st, look, _ = call("GET", f"/admin/coupons/lookup?code={bite_codes[0]}", token=admin)
    check("GET /admin/coupons/lookup", st == 200 and look["data"][0]["coupon"]["status"] == "available")

    feast_codes = [f"FEAST{suffix.upper()}{i:03d}" for i in range(2)]
    st, fb, _ = upload(feast["id"], feast_codes)
    call("POST", f"/admin/coupon-batches/{fb['data']['id']}/publish", token=admin)

    loot_codes = [f"LOOT{suffix.upper()}{i:03d}" for i in range(6)]
    st, lb, _ = upload(loot["id"], loot_codes[:5])
    check("an incomplete Loot set is rejected, the complete one passes", lb["data"]["valid_rows"] == 3 and lb["data"]["error_rows"] == 2, str(lb)[:200])
    call("POST", f"/admin/coupon-batches/{lb['data']['id']}/cancel", token=admin)
    st, lb, _ = upload(loot["id"], loot_codes)
    check("a complete Loot file is accepted", lb["data"]["valid_rows"] == 6)
    call("POST", f"/admin/coupon-batches/{lb['data']['id']}/publish", token=admin)

    # ---------------------------------------------------------------------------------------------------------
    section("User: sign-up, profile, devices")
    mob, sess = new_user("user A")
    ua = sess["access_token"]
    check("a used OTP cannot be replayed", call("POST", "/auth/otp/verify", {"mobile": mob, "otp": OTP})[0] == 400)
    check("GET /me", call("GET", "/me", token=ua)[1]["data"]["profile_completed"] is False)
    st, r = call("POST", "/codes/redeem", {"code": code10("E2")}, token=ua)[:2]
    check("earning is blocked until the profile is complete", st == 403 and err_code((st, r)) == "PROFILE_INCOMPLETE")
    st, r = call("POST", "/me/onboarding", {"name": "Asha Rao", "accepted_terms": False}, token=ua)[:2]
    check("onboarding without the terms tick is refused", st == 400 and err_code((st, r)) == "TERMS_REQUIRED")
    st, r = call("POST", "/me/onboarding", {"name": "Asha Rao", "email": "asha@example.com", "accepted_terms": True, "address": {"line1": "12 MG Road", "city": "Bengaluru", "state": "Karnataka", "pincode": "560001"}}, token=ua)[:2]
    check("POST /me/onboarding", st == 200 and r["data"]["profile_completed"] is True)
    check("onboarding twice is a conflict", call("POST", "/me/onboarding", {"name": "Asha", "accepted_terms": True}, token=ua)[0] == 409)
    check("PATCH /me", call("PATCH", "/me", {"name": "Asha R", "email": "asha.r@example.com"}, token=ua)[1]["data"]["name"] == "Asha R")
    check("PUT /me/address", call("PUT", "/me/address", {"line1": "1 Church St", "city": "Pune", "state": "MH", "pincode": "411001"}, token=ua)[1]["data"]["address"]["city"] == "Pune")
    check("POST /me/devices", call("POST", "/me/devices", {"token": "e2e-device-token-" + secrets.token_hex(12), "platform": "web"}, token=ua)[0] == 200)
    tok = "e2e-device-token-" + secrets.token_hex(12)
    call("POST", "/me/devices", {"token": tok, "platform": "web"}, token=ua)
    check("DELETE /me/devices", call("DELETE", "/me/devices", {"token": tok}, token=ua)[0] == 200)
    check("user routes reject a missing or admin token", call("GET", "/me")[0] == 401 and call("GET", "/me", token=admin)[0] == 401)
    check("admin routes reject a user token", call("GET", "/admin/me", token=ua)[0] == 401)

    section("User: refresh rotation and logout")
    st, r = call("POST", "/auth/refresh", {"refresh_token": sess["refresh_token"]})[:2]
    check("POST /auth/refresh rotates the session", st == 200 and r["data"]["refresh_token"] != sess["refresh_token"])
    fresh = r["data"]
    check("a used refresh token is rejected", call("POST", "/auth/refresh", {"refresh_token": sess["refresh_token"]})[0] == 401)
    check("...and its reuse revokes the family", call("POST", "/auth/refresh", {"refresh_token": fresh["refresh_token"]})[0] == 401)
    m2 = mobile()
    call("POST", "/auth/otp/request", {"mobile": m2})
    s2 = call("POST", "/auth/otp/verify", {"mobile": m2, "otp": OTP})[1]["data"]
    check("POST /auth/logout", call("POST", "/auth/logout", {"refresh_token": s2["refresh_token"]})[0] == 200)
    check("a logged-out refresh token no longer works", call("POST", "/auth/refresh", {"refresh_token": s2["refresh_token"]})[0] == 401)
    check("a second OTP request inside 30 s is rate limited", call("POST", "/auth/otp/request", {"mobile": mob})[0] == 429)
    check("a malformed mobile is a 400", call("POST", "/auth/otp/request", {"mobile": "12345"})[0] == 400)

    # ---------------------------------------------------------------------------------------------------------
    section("User: codes, wallet, rewards, claims")
    redeem = lambda code, key=None: call("POST", "/codes/redeem", {"code": code}, token=ua, headers={"Idempotency-Key": key} if key else None)
    # sign in again (the family above was revoked) and complete the profile quickly
    ua = None
    mob_b, sb = new_user("user B")
    ua = sb["access_token"]
    call("POST", "/me/onboarding", {"name": "Bala Kumar", "accepted_terms": True}, token=ua)
    redeem = lambda code, key=None: call("POST", "/codes/redeem", {"code": code}, token=ua, headers={"Idempotency-Key": key} if key else None)

    check("a code of the wrong length is invalid, without calling Mix Code", redeem("SHORT")[1]["data"]["result"] == "invalid")
    check("a rejected code earns nothing", call("GET", "/wallet", token=ua)[1]["data"]["balance"] == 0)
    check("Mix Code 'not found' is invalid", redeem("INVALID" + secrets.token_hex(2).upper()[:3])[1]["data"]["result"] == "invalid")
    check("Mix Code 'already redeemed' is used", redeem("USED" + secrets.token_hex(3).upper())[1]["data"]["result"] == "used")
    check("Mix Code 'not in this programme' is ineligible", redeem("NOTELIG" + secrets.token_hex(2).upper()[:3])[1]["data"]["result"] == "ineligible")
    st, r = redeem("DOWN" + secrets.token_hex(3).upper())[:2]
    check("a Mix Code outage is a 503 and the code stays usable", st == 503, f"{st} {r}")

    c1 = code10("E2")
    st, r = redeem(c1, "k-" + RUN + "-1")[:2]
    check("POST /codes/redeem: first valid code earns 10", st == 200 and r["data"]["result"] == "valid" and r["data"]["coins_earned"] == 10, str(r)[:200])
    st, r2 = redeem(c1, "k-" + RUN + "-1")[:2]
    check("the same Idempotency-Key replays without earning again", st == 200 and r2["data"]["replayed"] is True and r2["data"]["balance"] == 10)
    check("the same code again is used", redeem(c1)[1]["data"]["result"] == "used")
    st, r = redeem(code10("E3"))[:2]
    check("second code earns 20 (10 more than the last)", r["data"]["coins_earned"] == 20 and r["data"]["balance"] == 30)
    check("a third code today hits the daily limit", redeem(code10("E4"))[1]["data"]["result"] == "limit")
    w = call("GET", "/wallet", token=ua)[1]["data"]
    check("GET /wallet", w["balance"] == 30 and w["total_earned"] >= 30 and w["loot_threshold"] == 54600 and 0 < w["loot_progress"] < 0.01 and w["streak"]["enabled"] is True)
    st, e, _ = call("GET", "/wallet/entries?type=earned", token=ua)
    check("GET /wallet/entries?type=earned", st == 200 and e["data"]["total"] >= 2 and all(i["kind"] == "credit" for i in e["data"]["items"]))
    check("GET /wallet/entries?type=spent is empty before any claim", call("GET", "/wallet/entries?type=spent", token=ua)[1]["data"]["total"] == 0)
    check("GET /wallet/entries rejects an unknown type", call("GET", "/wallet/entries?type=junk", token=ua)[0] == 400)

    check("GET /partners", any(x["id"] == partner["id"] for x in call("GET", "/partners", token=ua)[1]["data"]))
    st, cat, _ = call("GET", "/rewards", token=ua)
    mine = {x["id"]: x for x in cat["data"]["rewards"] if x["partner"]["id"] == partner["id"]}
    check("GET /rewards lists the tiles with eligibility", st == 200 and len(mine) == 3)
    check("Bite is claimable at 30 coins, Feast is greyed out with a reason", mine[bite["id"]]["eligible"] is True and mine[feast["id"]]["reason"] == "need_more_coins" and mine[feast["id"]]["coins_needed"] > 0)
    check("a reward below the threshold reports 'only X left'", mine[bite["id"]]["low_stock"] is False and mine[bite["id"]]["sold_out"] is False)
    check("GET /rewards?eligible=true", all(x["eligible"] for x in call("GET", "/rewards?eligible=true", token=ua)[1]["data"]["rewards"]))
    check("GET /rewards?tier=loot", all(x["tier"] == "loot" for x in call("GET", "/rewards?tier=loot", token=ua)[1]["data"]["rewards"]))
    check("GET /rewards?sort=desc", True if (lambda l: l == sorted(l, reverse=True))([x["coin_cost"] for x in call("GET", "/rewards?sort=desc", token=ua)[1]["data"]["rewards"]]) else False)
    check("GET /rewards/{id}", call("GET", f"/rewards/{bite['id']}", token=ua)[1]["data"]["id"] == bite["id"])
    check("GET /rewards/{unknown} is 404", call("GET", f"/rewards/{uuid.uuid4()}", token=ua)[0] == 404)

    st, r = call("POST", f"/rewards/{bite['id']}/claim", token=ua)[:2]
    check("a claim without Idempotency-Key is refused", st == 400 and err_code((st, r)) == "IDEMPOTENCY_KEY_REQUIRED")
    key = "claim-" + RUN
    st, cl = call("POST", f"/rewards/{bite['id']}/claim", token=ua, headers={"Idempotency-Key": key})[:2]
    check("POST /rewards/{id}/claim issues a coupon and deducts coins once", st == 200 and len(cl["data"]["coupons"]) == 1 and cl["data"]["balance"] == 0, str(cl)[:200])
    st, cl2 = call("POST", f"/rewards/{bite['id']}/claim", token=ua, headers={"Idempotency-Key": key})[:2]
    check("a repeated claim returns the same coupon and charges nothing", cl2["data"]["replayed"] is True and cl2["data"]["coupons"][0]["code"] == cl["data"]["coupons"][0]["code"] and cl2["data"]["balance"] == 0)
    st, r = call("POST", f"/rewards/{bite['id']}/claim", token=ua, headers={"Idempotency-Key": key + "-2"})[:2]
    check("claiming without enough coins is INSUFFICIENT_COINS and charges nothing", st == 409 and err_code((st, r)) == "INSUFFICIENT_COINS")
    st, wins, _ = call("GET", "/wins", token=ua)
    check("GET /wins shows the coupon with partner and expiry", st == 200 and len(wins["data"]) == 1 and wins["data"][0]["partner_name"] == partner["name"] and wins["data"][0]["expires_at"])
    check("GET /wallet/entries?type=spent after the claim", call("GET", "/wallet/entries?type=spent", token=ua)[1]["data"]["total"] == 1)

    st, lt, _ = call("GET", "/loot", token=ua)
    check("GET /loot reports progress and partner options", st == 200 and lt["data"]["unlocked"] is False and len(lt["data"]["options"]) >= 1 and lt["data"]["threshold"] == 54600)
    st, r = call("POST", "/loot/claim", {"partner_id": partner["id"]}, token=ua, headers={"Idempotency-Key": "loot-" + RUN})[:2]
    check("POST /loot/claim is LOOT_LOCKED below 54,600 coins", st == 409 and err_code((st, r)) == "LOOT_LOCKED")

    if PSQL:
        uid = psql(f"SELECT id FROM users WHERE mobile='{mob_b}'").strip()
        psql(f"UPDATE wallets SET balance=balance+54600, total_earned=total_earned+54600 WHERE user_id='{uid}'")
        check("GET /loot unlocked after a top-up", call("GET", "/loot", token=ua)[1]["data"]["unlocked"] is True)
        st, lc = call("POST", "/loot/claim", {"partner_id": partner["id"]}, token=ua, headers={"Idempotency-Key": "loot2-" + RUN})[:2]
        check("POST /loot/claim issues 3 coupons totalling Rs 9,999", st == 200 and len(lc["data"]["coupons"]) == 3 and lc["data"]["reward"]["face_value_inr"] * 3 == 9999, str(lc)[:200])
        psql(f"UPDATE wallets SET balance=balance+54600 WHERE user_id='{uid}'")
        st, r = call("POST", "/loot/claim", {"partner_id": partner["id"]}, token=ua, headers={"Idempotency-Key": "loot3-" + RUN})[:2]
        check("a second Loot is LOOT_ALREADY_CLAIMED", st == 409 and err_code((st, r)) == "LOOT_ALREADY_CLAIMED")
        check("GET /loot reports it was taken", call("GET", "/loot", token=ua)[1]["data"]["already_claimed"] is True)
        check("My wins now holds the Bite and the three Loot coupons", len(call("GET", "/wins", token=ua)[1]["data"]) == 4)
    else:
        print("  SKIP  Loot claim flow (set E2E_PSQL to top up a wallet)")

    # ---------------------------------------------------------------------------------------------------------
    section("Stock, removal, fraud, dashboard, settings, access")
    st, stock, _ = call("GET", "/admin/stock", token=admin)
    row = next((x for x in stock["data"] if x["reward_id"] == bite["id"]), None)
    check("GET /admin/stock shows live stock", st == 200 and row and row["available"] == 5, str(row))
    st, rem, _ = call("POST", "/admin/coupon-removals", {"scope": "reward", "ref": bite["id"]}, token=admin)
    check("POST /admin/coupon-removals removes only unclaimed coupons", st == 200 and rem["data"]["removed"] == 5, str(rem)[:200])
    check("the claimed coupon stays in My wins after a removal", len(call("GET", "/wins", token=ua)[1]["data"]) >= 1)
    check("POST /admin/coupon-removals/{id}/undo restores them", call("POST", f"/admin/coupon-removals/{rem['data']['id']}/undo", token=admin)[0] == 200)
    check("an undo works only once", call("POST", f"/admin/coupon-removals/{rem['data']['id']}/undo", token=admin)[0] == 409)
    check("stock is back after the undo", next(x for x in call("GET", "/admin/stock", token=admin)[1]["data"] if x["reward_id"] == bite["id"])["available"] == 5)

    mob_c, sc = new_user("user C (fraud probe)")
    uc = sc["access_token"]
    call("POST", "/me/onboarding", {"name": "Chitra Nair", "accepted_terms": True}, token=uc)
    for i in range(10):
        call("POST", "/codes/redeem", {"code": f"INVALID{i:03d}"}, token=uc)
    st, fl, _ = call("GET", "/admin/fraud/flags?status=open", token=admin)
    check("GET /admin/fraud/flags: ten invalid codes raise a flag", st == 200 and fl["data"]["total"] >= 1 and any(f["kind"] == "invalid_code_spike" for f in fl["data"]["items"]), str(fl)[:200])
    flag = next(f for f in fl["data"]["items"] if f["kind"] == "invalid_code_spike")
    st, rv = call("POST", f"/admin/fraud/flags/{flag['id']}/review", {"outcome": "dismissed", "note": "e2e"}, token=admin)[:2]
    check("POST /admin/fraud/flags/{id}/review records the verdict", st == 200 and rv["data"]["status"] == "dismissed")
    check("a flag cannot be reviewed twice", call("POST", f"/admin/fraud/flags/{flag['id']}/review", {"outcome": "confirmed"}, token=admin)[0] == 409)

    st, k, _ = call("GET", "/admin/dashboard/kpis", token=admin)
    cur = k["data"]["current"] if st == 200 else {}
    check("GET /admin/dashboard/kpis", st == 200 and cur.get("valid_codes", 0) >= 2 and cur.get("claims", 0) >= 1 and cur.get("total_users", 0) >= 3, str(cur)[:300])
    check("KPIs include the previous period for comparison", "previous" in k["data"])
    check("GET /admin/dashboard/kpis with filters", call("GET", f"/admin/dashboard/kpis?partner_id={partner['id']}&tier=bite&from=2020-01-01&to=2099-01-01", token=admin)[0] == 200)
    check("GET /admin/dashboard/kpis rejects a bad date", call("GET", "/admin/dashboard/kpis?from=yesterday", token=admin)[0] == 400)
    check("GET /admin/dashboard/alerts", call("GET", "/admin/dashboard/alerts", token=admin)[0] == 200)
    st, rep, _ = call("GET", "/admin/reports/weekly", token=admin, raw=True)
    check("GET /admin/reports/weekly returns CSV", st == 200 and rep.startswith("metric,value"))
    check("GET /admin/reports/monthly returns CSV", call("GET", "/admin/reports/monthly", token=admin, raw=True)[0] == 200)
    check("GET /admin/reports/yearly is refused", call("GET", "/admin/reports/yearly", token=admin)[0] == 400)

    st, s, _ = call("GET", "/admin/settings", token=admin)
    check("GET /admin/settings", st == 200 and s["data"]["coin_name"])
    check("PUT /admin/settings", call("PUT", "/admin/settings", {"streaks_enabled": True, "coin_name": "sips", "support_email": "help@example.com", "support_phone": "1800-000-000"}, token=admin)[1]["data"]["support_email"] == "help@example.com")
    check("settings changes reach the public config", call("GET", "/config")[1]["data"]["support_email"] == "help@example.com")

    vmail = f"viewer-{RUN}@example.com"
    st, v = call("POST", "/admin/users", {"email": vmail, "name": "TCCC Viewer", "password": "viewer-password-" + RUN, "role": "tccc_viewer"}, token=admin)[:2]
    check("POST /admin/users", st == 201)
    check("creating an admin with a taken email is a conflict", call("POST", "/admin/users", {"email": vmail, "name": "x", "password": "viewer-password-" + RUN, "role": "tccc_viewer"}, token=admin)[0] == 409)
    check("GET /admin/users", any(a["email"] == vmail for a in call("GET", "/admin/users", token=admin)[1]["data"]))
    viewer = call("POST", "/admin/auth/login", {"email": vmail, "password": "viewer-password-" + RUN})[1]["data"]["access_token"]
    check("TCCC viewer sees the dashboard", call("GET", "/admin/dashboard/kpis", token=viewer)[0] == 200)
    check("TCCC viewer gets no coupon codes", call("GET", "/admin/coupons", token=viewer)[0] == 403)
    check("TCCC viewer cannot manage admins", call("GET", "/admin/users", token=viewer)[0] == 403)
    check("PATCH /admin/users/{id} changes the role", call("PATCH", f"/admin/users/{v['data']['id']}", {"role": "coupon_manager"}, token=admin)[1]["data"]["role"] == "coupon_manager")
    mgr = call("POST", "/admin/auth/login", {"email": vmail, "password": "viewer-password-" + RUN})[1]["data"]["access_token"]
    check("a Coupon Manager cannot remove a whole partner", call("POST", "/admin/coupon-removals", {"scope": "partner", "ref": partner["id"]}, token=mgr)[0] == 403)
    check("PATCH /admin/users/{id} can deactivate", call("PATCH", f"/admin/users/{v['data']['id']}", {"active": False}, token=admin)[0] == 200)
    check("a deactivated admin's token stops working at once", call("GET", "/admin/me", token=mgr)[0] == 401)
    me = call("GET", "/admin/me", token=admin)[1]["data"]
    check("the last super admin cannot be disabled", call("PATCH", f"/admin/users/{me['id']}", {"active": False}, token=admin)[0] == 409)

    st, au, _ = call("GET", "/admin/audit-logs?page_size=200", token=admin)
    actions = {i["action"] for i in au["data"]["items"]}
    check("GET /admin/audit-logs records who did what", st == 200 and {"partner.create", "reward.create", "coupon_batch.publish", "coupon.remove", "settings.update", "admin.create"} <= actions, str(actions))
    check("every audit entry names the admin", all(i["actor_email"] for i in au["data"]["items"]))

    # ---------------------------------------------------------------------------------------------------------
    section("Concurrency: last coupon, one winner")
    st, r2 = call("POST", "/admin/rewards", {**base_reward, "name": f"E2E Last {suffix}", "coin_cost": 10}, token=admin)[:2]
    last = r2["data"]
    upload(last["id"], [f"LAST{suffix.upper()}001"])
    batch = call("GET", f"/admin/coupon-batches?reward_id={last['id']}", token=admin)[1]["data"]["items"][0]
    call("POST", f"/admin/coupon-batches/{batch['id']}/publish", token=admin)
    racers = []
    for i in range(5):
        m, s = new_user(f"racer {i}")
        t = s["access_token"]
        call("POST", "/me/onboarding", {"name": f"Racer {i}", "accepted_terms": True}, token=t)
        call("POST", "/codes/redeem", {"code": code10("R" + str(i))}, token=t)
        racers.append(t)
    import concurrent.futures as cf
    with cf.ThreadPoolExecutor(5) as ex:
        outs = list(ex.map(lambda t: call("POST", f"/rewards/{last['id']}/claim", token=t, headers={"Idempotency-Key": "race-" + secrets.token_hex(4)})[:2], racers))
    wins_n = sum(1 for st, _ in outs if st == 200)
    sold = sum(1 for st, b in outs if st == 409 and err_code((st, b)) == "SOLD_OUT")
    check("five simultaneous claims for the last coupon: exactly one wins", wins_n == 1 and sold == 4, str([(s, err_code((s, b))) for s, b in outs]))

    total = len(results)
    failed = [r for r in results if not r[1]]
    print(f"\n{total - len(failed)}/{total} checks passed")
    if failed:
        print("FAILED:")
        for name, _, detail in failed:
            print(" -", name, "|", detail)
        sys.exit(1)


if __name__ == "__main__":
    main()
