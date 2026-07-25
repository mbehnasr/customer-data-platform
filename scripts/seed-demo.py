#!/usr/bin/env python3
"""Seeds a realistic demo workspace for product screenshots.

    python3 scripts/seed-demo.py

Marketing screenshots taken against the dev cluster show whatever test tenants
happen to exist ("NetPol Test", "e2e-1783524785") with one event and one
profile — which reads as a broken product. This creates a clean workspace with
plausible volume and signs in as a *tenant user*, so the console renders its
single-workspace view with no operator sidebar.

Everything here goes through the real ingestion and admin APIs; nothing is
written directly to a database.
"""
import json
import random
import time
import urllib.error
import urllib.request
import http.cookiejar

CP = "http://localhost:8090"
GW = "http://localhost:8080"
COMPANY = "Northwind Coffee"
EMAIL = "demo@northwind.coffee"
PASSWORD = "Terracotta-Demo-42"

random.seed(7)  # stable screenshots across runs

jar = http.cookiejar.CookieJar()
op = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(jar))


def post(url, body, headers=None):
    req = urllib.request.Request(
        url, data=json.dumps(body).encode(),
        headers={"content-type": "application/json", **(headers or {})})
    try:
        with op.open(req) as r:
            return json.loads(r.read() or b"{}")
    except urllib.error.HTTPError as e:
        detail = e.read().decode()[:200]
        print(f"  ! {url.rsplit('/', 1)[-1]}: {e.code} {detail}")
        return None


def rpc(path, body):
    return post(f"{CP}/{path}", body)


# --- workspace -------------------------------------------------------------
print(f"==> creating workspace {COMPANY!r}")
signup = post(f"{CP}/auth/signup", {"company": COMPANY, "email": EMAIL, "password": PASSWORD})
if signup is None:
    print("    (already exists — signing in)")
    post(f"{CP}/auth/tenant/login", {"email": EMAIL, "password": PASSWORD})
    me = post(f"{CP}/auth/me", {}) or {}
    tenant_id, api_key = me.get("tenantId"), None
else:
    tenant_id, api_key = signup.get("tenantId"), signup.get("apiKey")

if not api_key:
    src = rpc("cdp.admin.v1.AdminService/ListSources", {"tenantId": tenant_id})["sources"][0]
    api_key = rpc("cdp.admin.v1.AdminService/CreateApiKey", {"sourceId": src["id"]})["apiKey"]["secret"]
print(f"    tenant {tenant_id}")

# --- customers -------------------------------------------------------------
FIRST = ["ava", "noah", "mia", "liam", "zoe", "kai", "iris", "omar", "lena", "theo",
         "nina", "raj", "elsa", "hugo", "maya", "finn", "sara", "luca", "amir", "june"]
LAST = ["hart", "okafor", "silva", "novak", "chen", "meyer", "rossi", "khan", "dubois", "park"]
PLANS = ["free", "free", "free", "pro", "pro", "team"]

people = []
for i in range(240):
    f, l = random.choice(FIRST), random.choice(LAST)
    people.append({
        "user_id": f"{f}.{l}{i}",
        "email": f"{f}.{l}{i}@example.com",
        "name": f"{f.capitalize()} {l.capitalize()}",
        "plan": random.choice(PLANS),
        "city": random.choice(["Berlin", "Lisbon", "Toronto", "Austin", "Nairobi", "Osaka"]),
    })

print(f"==> identifying {len(people)} customers")
auth = {"authorization": f"Bearer {api_key}"}
for p in people:
    post(f"{GW}/cdp.ingest.v1.IngestService/Identify", {
        "userId": p["user_id"],
        "traits": {"email": p["email"], "name": p["name"], "plan": p["plan"], "city": p["city"]},
    }, auth)

# --- behaviour -------------------------------------------------------------
# A funnel that actually narrows, so the analytics screenshot is meaningful.
FUNNEL = ["page_viewed", "product_viewed", "add_to_cart", "checkout_started", "purchase"]
print("==> sending events")
sent = 0
batch = []
for p in people:
    depth = random.choices([1, 2, 3, 4, 5], weights=[18, 26, 22, 18, 16])[0]
    for step in FUNNEL[:depth]:
        for _ in range(random.randint(1, 3) if step == "page_viewed" else 1):
            props = {"source": random.choice(["web", "ios", "android"])}
            if step in ("add_to_cart", "checkout_started", "purchase"):
                props["cart_value"] = round(random.uniform(8, 120), 2)
            if step == "purchase":
                props["revenue"] = props["cart_value"]
                props["items"] = random.randint(1, 4)
            batch.append({"name": step, "userId": p["user_id"], "properties": props})
    if len(batch) >= 100:
        post(f"{GW}/cdp.ingest.v1.IngestService/Batch", {"events": batch}, auth)
        sent += len(batch)
        batch = []
if batch:
    post(f"{GW}/cdp.ingest.v1.IngestService/Batch", {"events": batch}, auth)
    sent += len(batch)
print(f"    {sent} events")

# --- modelling -------------------------------------------------------------
print("==> computed trait + segments")
rpc("cdp.admin.v1.AdminService/CreateComputedTrait", {
    "tenantId": tenant_id, "name": "total_spend", "eventName": "purchase",
    "aggregation": "TRAIT_AGGREGATION_SUM", "property": "revenue", "windowDays": 90})

segs = {}
for name, desc, definition in [
    ("High-value customers", "Spent over $100 in the last 90 days",
     {"traitConditions": [{"trait": "total_spend", "op": "TRAIT_OP_GT", "value": "100"}]}),
    ("Abandoned cart", "Added to cart but never purchased",
     {"eventConditions": [
         {"eventName": "add_to_cart", "minCount": 1, "withinDays": 30},
         {"eventName": "purchase", "minCount": 1, "withinDays": 30, "negate": True}]}),
    ("Pro plan", "Customers on the pro plan",
     {"traitConditions": [{"trait": "plan", "op": "TRAIT_OP_EQ", "value": "pro"}]}),
    ("New signups", "Everyone with an email on file",
     {"traitConditions": [{"trait": "email", "op": "TRAIT_OP_EXISTS"}]}),
]:
    r = rpc("cdp.segment.v1.SegmentService/CreateSegment",
            {"tenantId": tenant_id, "name": name, "description": desc, "definition": definition})
    if r:
        segs[name] = r["segment"]["id"]
print(f"    {len(segs)} segments")

# --- orchestration ---------------------------------------------------------
print("==> campaigns + journey")
if "Abandoned cart" in segs:
    rpc("cdp.campaign.v1.CampaignService/CreateCampaign", {
        "tenantId": tenant_id, "name": "Cart reminder", "segmentId": segs["Abandoned cart"],
        "trigger": "TRIGGER_ON_ENTER", "channel": "CHANNEL_EMAIL",
        "subject": "You left something behind",
        "body": "Hi {{.Traits.name}}, your cart is still waiting.", "cooldownHours": 24})
if "High-value customers" in segs:
    rpc("cdp.campaign.v1.CampaignService/CreateCampaign", {
        "tenantId": tenant_id, "name": "VIP thank-you", "segmentId": segs["High-value customers"],
        "trigger": "TRIGGER_ON_ENTER", "channel": "CHANNEL_EMAIL", "goalEvent": "purchase",
        "variants": [
            {"name": "A", "subject": "A little thank-you", "body": "Thanks {{.Traits.name}} — here's 10% off.", "weight": 50},
            {"name": "B", "subject": "You're a VIP", "body": "Hi {{.Traits.name}}, early access to new roasts.", "weight": 50}],
        "cooldownHours": 168})

if "New signups" in segs:
    rpc("cdp.journey.v1.JourneyService/CreateJourney", {
        "tenantId": tenant_id, "name": "Welcome & win-back", "segmentId": segs["New signups"],
        "trigger": "TRIGGER_ON_ENTER", "exitOnSegmentExit": True,
        "definitionJson": json.dumps({"start": "n1", "nodes": {
            "n1": {"type": "send", "channel": "email", "subject": "Welcome to Northwind",
                   "body": "Hi {{.Traits.name}}, thanks for joining.", "next": "n2"},
            "n2": {"type": "wait", "minutes": 2880, "next": "n3"},
            "n3": {"type": "branch", "trait": "total_spend", "op": "gte", "value": 100,
                   "then": "n4", "else": "n5"},
            "n4": {"type": "send", "channel": "email", "subject": "You're a VIP",
                   "body": "Early access to new roasts, on us."},
            "n5": {"type": "send", "channel": "sms",
                   "body": "Still deciding? Here's 10% off your first bag."}}})})

# --- make it live ----------------------------------------------------------
print("==> evaluating segments (fires campaigns → deliveries)")
time.sleep(6)  # let the processor drain
for name, sid in segs.items():
    r = rpc("cdp.segment.v1.SegmentService/EvaluateSegment", {"tenantId": tenant_id, "segmentId": sid})
    if r:
        print(f"    {name}: {r.get('memberCount', 0)} members")

print(f"\nDone. Sign in at the console as {EMAIL} / {PASSWORD}")
print(f"TENANT_ID={tenant_id}")
