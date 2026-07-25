#!/usr/bin/env python3
"""Migration parity check — proves the platform holds the data a migration was
supposed to bring over.

A migration isn't done when events flow; it's done when the *numbers agree*.
This compares an expected manifest (built from the source tool's export, or a
dual-send window) against what actually landed in a tenant, and exits non-zero
on drift. See docs/architecture/MIGRATION_COMPAT.md §6.

  CONTROLPLANE=http://localhost:8090 \
  python3 scripts/migration-parity.py --tenant <id> --expected expected.json [--tolerance 0]

expected.json (every section optional — only what you provide is checked):

  {
    "events":   { "page_viewed": 1200, "purchase": 340 },   // per-name totals
    "profiles": 240,                                          // unified profiles
    "traits":   { "user-42": { "email": "u42@example.com", "plan": "pro" } },
    "segments": { "High-value customers": 7 }                // requires evaluation
  }

--tolerance is a percentage (default 0 = exact). Counts pass when
|actual-expected| <= tolerance% of expected; useful for dual-send windows where
a few in-flight events differ. Trait checks are always exact for the keys given.
"""
import argparse
import http.cookiejar
import json
import os
import sys
import urllib.error
import urllib.request

CP = os.environ.get("CONTROLPLANE", "http://localhost:8090")
EMAIL = os.environ.get("CDP_EMAIL", "admin@cdp.local")
PASSWORD = os.environ.get("CDP_PASSWORD", "admin")

jar = http.cookiejar.CookieJar()
_opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(jar))


def rpc(path: str, body: dict) -> dict:
    req = urllib.request.Request(
        f"{CP}/{path}", data=json.dumps(body).encode(),
        headers={"content-type": "application/json"})
    try:
        with _opener.open(req) as r:
            return json.loads(r.read() or b"{}")
    except urllib.error.HTTPError as e:
        raise SystemExit(f"RPC {path} failed: {e.code} {e.read().decode()[:200]}")


# --- comparison helpers ----------------------------------------------------

class Report:
    def __init__(self):
        self.failed = 0

    def line(self, ok: bool, label: str, detail: str):
        mark = "OK  " if ok else "FAIL"
        if not ok:
            self.failed += 1
        print(f"    {mark} {label:<28} {detail}")


def within(actual: int, expected: int, tol_pct: float) -> bool:
    if expected == 0:
        return actual == 0
    return abs(actual - expected) <= (tol_pct / 100.0) * expected


def drift(actual: int, expected: int) -> str:
    if expected == 0:
        return ""
    d = (actual - expected) / expected * 100
    return f" ({d:+.1f}%)" if d else ""


# --- checks ----------------------------------------------------------------

def check_events(rep: Report, tenant: str, expected: dict, tol: float):
    print("==> events (per name)")
    catalog = rpc("cdp.admin.v1.AdminService/ListEventSchemas", {"tenantId": tenant}).get("schemas", [])
    seen = {s["eventName"]: int(s.get("seenCount", 0) or 0) for s in catalog}
    for name, exp in expected.items():
        actual = seen.get(name, 0)
        rep.line(within(actual, int(exp), tol), name,
                 f"expected {exp}  actual {actual}{drift(actual, int(exp))}")


def check_profiles(rep: Report, tenant: str, expected: int, tol: float):
    print("==> profiles")
    resp = rpc("cdp.admin.v1.AdminService/ListProfiles", {"tenantId": tenant, "limit": 1})
    actual = int(resp.get("total", 0) or 0)
    rep.line(within(actual, int(expected), tol), "profiles",
             f"expected {expected}  actual {actual}{drift(actual, int(expected))}")


def check_traits(rep: Report, tenant: str, spec: dict):
    print("==> traits (spot check)")
    for user_id, want in spec.items():
        prof = rpc("cdp.admin.v1.AdminService/GetProfile",
                   {"tenantId": tenant, "userId": user_id}).get("profile")
        if not prof:
            rep.line(False, user_id, "profile not found")
            continue
        have = json.loads(prof.get("traitsJson", "{}") or "{}")
        mismatches = [k for k, v in want.items() if str(have.get(k)) != str(v)]
        if mismatches:
            rep.line(False, user_id, "mismatch on " + ", ".join(mismatches)
                     + f"  (have {json.dumps({k: have.get(k) for k in want})})")
        else:
            rep.line(True, user_id, "matches " + ", ".join(want))


def check_segments(rep: Report, tenant: str, expected: dict, tol: float):
    print("==> segments (evaluated member counts)")
    segs = {s["name"]: int(s.get("memberCount", 0) or 0)
            for s in rpc("cdp.segment.v1.SegmentService/ListSegments", {"tenantId": tenant}).get("segments", [])}
    for name, exp in expected.items():
        actual = segs.get(name)
        if actual is None:
            rep.line(False, name, "segment not found")
            continue
        rep.line(within(actual, int(exp), tol), name,
                 f"expected {exp}  actual {actual}{drift(actual, int(exp))}")


def main():
    ap = argparse.ArgumentParser(description="Migration parity check")
    ap.add_argument("--tenant", required=True, help="tenant id")
    ap.add_argument("--expected", required=True, help="path to expectations JSON")
    ap.add_argument("--tolerance", type=float, default=0.0, help="percent drift allowed on counts")
    args = ap.parse_args()

    expected = json.load(open(args.expected))
    rpc("auth/login", {"email": EMAIL, "password": PASSWORD})

    print(f"Parity check — tenant {args.tenant}, tolerance {args.tolerance}%\n")
    rep = Report()
    if "events" in expected:
        check_events(rep, args.tenant, expected["events"], args.tolerance)
    if "profiles" in expected:
        check_profiles(rep, args.tenant, expected["profiles"], args.tolerance)
    if "traits" in expected:
        check_traits(rep, args.tenant, expected["traits"])
    if "segments" in expected:
        check_segments(rep, args.tenant, expected["segments"], args.tolerance)

    print()
    if rep.failed == 0:
        print("PARITY OK — the platform matches the expected dataset.")
        sys.exit(0)
    print(f"PARITY FAILED — {rep.failed} check(s) drifted. Investigate before cutover.")
    sys.exit(1)


if __name__ == "__main__":
    main()
