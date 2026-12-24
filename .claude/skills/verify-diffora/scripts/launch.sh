#!/usr/bin/env bash
# Build diffora from this checkout and create an offline Acme fixture repo with a PR branch.
# Usage: launch.sh [run-dir]    Prints the env lines to eval: eval "$(launch.sh)"
set -euo pipefail
REPO=$(cd "$(dirname "$0")/../../../.." && pwd)
RUN=${1:-${TMPDIR:-/tmp}/diffora-verify/run-$(date +%Y%m%d-%H%M%S)}
while [[ $RUN == *//* ]]; do RUN=${RUN//\/\//\/}; done; RUN=${RUN%/}
mkdir -p "$RUN/bin" "$RUN/work" "$RUN/evidence"

(cd "$REPO" && go build -o "$RUN/bin/diffora" ./cmd/diffora) >&2
git -C "$REPO" rev-parse HEAD > "$RUN/bin/BUILT_FROM"
git -C "$REPO" status --porcelain -- cmd internal web/dist web/page | wc -l | tr -d ' ' > "$RUN/bin/DIRTY_FILES"

FX="$RUN/work/acme"
rm -rf "$FX"; mkdir -p "$FX"
g() { git -C "$FX" -c user.name=verify -c user.email=verify@example.invalid -c commit.gpgsign=false "$@"; }
w() { mkdir -p "$FX/$(dirname "$1")"; printf '%s\n' "$2" > "$FX/$1"; }
g init -q -b main

w .diffora/stations.yaml 'stations:
  - {id: checkout, name: Checkout, group: Shop, files: ["src/checkout/**"]}
  - {id: payments, name: Payments, group: Shop, files: ["src/payments/**"]}
  - {id: emails,   name: Emails,   group: Shop, files: ["src/emails/**"]}
  - {id: stripe,   name: Stripe,   group: External}

edges:
  - {from: checkout, to: payments, label: charges card}
  - {from: payments, to: stripe,   label: creates charge}
  - {from: checkout, to: emails,   label: sends receipt}

hide: [".diffora/**", "README.md", "src/__init__.py"]'
w README.md '# Acme shop (diffora verification fixture)'
w src/__init__.py ''
w src/checkout/__init__.py ''
w src/payments/__init__.py ''
w src/emails/__init__.py ''
w src/checkout/cart.py 'from src.payments.charge import charge_card
from src.emails.receipt import send_receipt


def place_order(cart, card):
    total = sum(item["price"] for item in cart)
    charge_card(card, total)
    send_receipt(card["email"], total)
    return total'
w src/payments/charge.py 'def charge_card(card, amount):
    return {"card": card["number"][-4:], "amount": amount}'
w src/emails/receipt.py 'def send_receipt(to, total):
    return f"sent {total} to {to}"'
g add -A; g commit -q -m "Acme shop"

g checkout -q -b pr
w src/payments/charge.py 'def charge_card(card, amount, currency="usd"):
    if amount <= 0:
        raise ValueError("amount must be positive")
    return {"card": card["number"][-4:], "amount": amount, "currency": currency}'
w src/payments/refund.py 'from src.payments.charge import charge_card


def refund(card, amount):
    return charge_card(card, -amount)'
w src/refunds/policy.py 'DAYS = 30'
g add -A; g commit -q -m "Add refunds and currency"

cat <<ENV | tee "$RUN/env"
export DV_RUN="$RUN"
export DV_BIN="$RUN/bin/diffora"
export DV_FX="$FX"
export DV_EVIDENCE="$RUN/evidence"
ENV
echo "launch: ready. Fixture $FX has branches main and pr (pr changes payments, adds unowned src/refunds/policy.py)" >&2
