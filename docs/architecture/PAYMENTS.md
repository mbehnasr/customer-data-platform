# Payments — self-serve plan upgrades

**Goal:** let a workspace owner pay to move onto a paid plan without operator
involvement, turning the existing metered plans (M14 billing) into revenue.

Off by default; enable per deployment with `PAYMENTS_ENABLED`.

## Why prepaid periods (not subscriptions)

Regional gateways (Zarinpal and peers) do **one-time redirect payments**:
request a payment, redirect the buyer to the gateway, then verify the callback.
There is no stored card, so the platform sells **prepaid plan periods** — a
payment activates a plan until `plan_expires_at`, after which the tenant reverts
to `free` and is prompted to renew. This is a deliberate difference from a
Stripe-style subscription.

## Flow

```
owner → CreateCheckout ─▶ order(pending) ─▶ provider.StartPayment ─▶ redirect_url
                                                                        │
   browser pays at the gateway ◀───────────────────────────────────────┘
        │
        ▼  (gateway redirects back)
/billing/pay/callback?ref=… ─▶ provider.Verify ─▶ [tx] mark paid + ActivateTenantPlan(expiry) + audit ─▶ console
```

- **`CreateCheckout`** (`BillingService`): a tenant **owner** on their own
  workspace (or an operator). Creates a `pending` `payment_orders` row, calls the
  provider, returns the gateway `redirect_url`. Gated on `PAYMENTS_ENABLED`.
- **Callback** (`/billing/pay/callback`, unauthenticated like the OIDC callback):
  the unguessable order `ref` is the capability, and settlement is **re-verified**
  against the gateway. On success it activates the plan, marks the order paid,
  and writes an `audit_log` row (`plan.purchase`, actor `payment:<kind>`) — all in
  one transaction, guarded so a duplicate callback is a no-op.
- **Expiry**: the control-plane refresh loop sweeps `ExpireTenantPlans()`,
  reverting past-due tenants to `free`.

## Provider seam (`internal/payments`)

Mirrors `internal/channels`: one gateway = one `Provider`
(`StartPayment`/`Verify`), selected by `Build(Config)`.

- `zarinpal` — Zarinpal Payment Gateway v4 (`request.json` → authority →
  `StartPay/{authority}`; `verify.json`, `code 100/101` = paid).
- `mock` — redirects straight back to the callback and approves; lets the whole
  loop run without a merchant account (dev/e2e only).

Config from env: `PAYMENT_PROVIDER` (`zarinpal|mock`),
`PAYMENT_ZARINPAL_MERCHANT_ID`, `PAYMENT_SANDBOX`, `PAYMENT_CALLBACK_BASE_URL`,
`PAYMENT_RETURN_URL`.

## Pricing

`plans.price_minor` + `plans.currency` are the charge amount. Defaults mirror the
USD catalog price; an operator on a regional gateway sets `currency` (e.g. `irr`)
and real amounts. `payment_orders` snapshots the amount + currency at checkout.

## Verification status

- **Proven end to end (mock provider) on k3d:** owner checkout → callback verify
  → `growth` activated with `plan_expires_at` → order `paid` → audit row; the
  expiry sweep reverted an expired plan to `free`; a failed payment left the plan
  untouched.
- **Zarinpal adapter: contract unit tests only.** Its request/verify
  serialization is tested against an `httptest` stand-in, but it is **not** yet
  exercised against Zarinpal's real sandbox (no merchant credentials). Validate
  against the sandbox before taking real payments.

## Out of scope (follow-ups)

Renewal reminder emails/journeys (a journey on approaching `plan_expires_at`),
invoices/receipts, refunds, multi-currency catalog UI.
