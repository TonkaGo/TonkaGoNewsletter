#!/bin/bash
# Local newsletter E2E against a running TonkaGo instance with Mailpit:
# admin login, recipient class/objects with confirmed consents, an email
# document, preview, a scheduled and cancelled campaign, start,
# pause/resume and the dispatcher sending through Mailpit. Synthetic data only (e2e-* prefix).
#
# Requires: curl, jq, docker (for the consent rows in the local
# postgres). Env overrides:
#   TONKAGO_BASE        default http://localhost:8080
#   TONKAGO_E2E_USER    default e2e-admin
#   TONKAGO_E2E_PASS    default e2e-local-test-1
#   TONKAGO_MAILPIT_API default http://localhost:18025
#   TONKAGO_PG          default tonkago-postgres-1 (docker exec psql)
set -euo pipefail

BASE="${TONKAGO_BASE:-http://localhost:8080}"
API="$BASE/admin/api/v1"
NEWS="$BASE/admin/plugins/newsletter/api"
USER_NAME="${TONKAGO_E2E_USER:-e2e-admin2}"
PASSWORD="${TONKAGO_E2E_PASS:-e2e-local-test-1}"
MAILPIT="${TONKAGO_MAILPIT_API:-http://localhost:18025}"
PG_CONTAINER="${TONKAGO_PG:-tonkago-postgres-1}"

# The E2E run mutates the target instance (synthetic rows only);
# non-loopback targets need an explicit opt-out.
case "$BASE" in
  http://localhost:*|http://127.0.0.1:*|http://[::1]:*) ;;
  *)
    if [ "${TONKAGO_E2E_ALLOW_REMOTE:-}" != "1" ]; then
      echo "[newsletter-e2e] refusing non-loopback TONKAGO_BASE=$BASE (set TONKAGO_E2E_ALLOW_REMOTE=1 to override)" >&2
      exit 1
    fi
    ;;
esac

JAR=$(mktemp)
trap 'rm -f "$JAR"' EXIT
STAMP=$(date +%s)
EMAIL_FIRST="first$STAMP@tonkago.test"
EMAIL_SECOND="second$STAMP@tonkago.test"
EMAIL_THIRD="third$STAMP@tonkago.test"
CLASS_KEY="e2e_newsletter_recipient"
DOC_KEY="e2e-newsletter-mail"
SUBJECT="E2E Newsletter $STAMP"

say() { echo "[newsletter-e2e] $*"; }
fail() { echo "[newsletter-e2e] FAIL: $*" >&2; exit 1; }

sql() {
  docker exec "$PG_CONTAINER" psql -U tonkago -t -A -c "$1"
}

api() {
  local path=$1 method=${2:-GET} data=${3:-}
  case "$path" in http*) ;; *) path="$API$path" ;; esac
  local args=(-s -b "$JAR" -w '\n%{http_code}' -X "$method" "$path")
  if [ "$method" != "GET" ]; then
    args+=(-H "X-CSRF-Token: $CSRF" -H 'Content-Type: application/json')
    [ -n "$data" ] && args+=(-d "$data")
  fi
  local output
  output=$(curl "${args[@]}")
  local code=${output##*$'\n'}
  local body=${output%$'\n'*}
  if [ "$code" -lt 200 ] || [ "$code" -ge 300 ]; then
    fail "$method $path -> $code: $body"
  fi
  echo "$body"
}

# --- login ---
say "login as $USER_NAME"
LOGIN=$(curl -s -c "$JAR" -X POST "$API/auth/login" -H 'Content-Type: application/json' \
  -d "{\"username\":\"$USER_NAME\",\"password\":\"$PASSWORD\"}")
CSRF=$(echo "$LOGIN" | jq -r .csrf_token)
[ -n "$CSRF" ] && [ "$CSRF" != "null" ] || fail "login failed: $LOGIN"

# --- site domain (needed for the unsubscribe links) ---
DOMAINS=$(sql "SELECT domains FROM sites WHERE id = 1")
if [ "$DOMAINS" = "{}" ]; then
  say "setting site 1 domain to localhost"
  sql "UPDATE sites SET domains = ARRAY['localhost'] WHERE id = 1" >/dev/null
fi
DOMAINS=$(sql "SELECT domains FROM sites WHERE id = 1")
say "site domains: $DOMAINS"

# --- clean up previous local runs (synthetic data only) ---
sql "DELETE FROM objects WHERE key LIKE 'e2e-news-%'" >/dev/null
sql "DELETE FROM newsletter_consents WHERE consent_text = 'E2E local test consent'" >/dev/null
say "cleaned previous e2e data"

# --- class with a non-localized email field ---
CLASSES=$(api /classes)
if ! echo "$CLASSES" | jq -e ".[] | select(.key == \"$CLASS_KEY\")" >/dev/null; then
  say "creating class $CLASS_KEY"
  api /classes POST "{\"key\":\"$CLASS_KEY\",\"name\":\"E2ENewsletterEmpfaenger\",\"definition\":{\"fields\":[{\"name\":\"email\",\"type\":\"email\"}]}}" >/dev/null
fi
CLASSES=$(api /classes)
CLASS_ID=$(echo "$CLASSES" | jq -r ".[] | select(.key == \"$CLASS_KEY\") | .id")
[ -n "$CLASS_ID" ] || fail "class id not found"

# --- recipient objects (one duplicate pair) ---
for i in 1 2 3 4; do
  case $i in
    1) EMAIL="$EMAIL_FIRST" ;;
    2) EMAIL="$EMAIL_SECOND" ;;
    3) EMAIL="$EMAIL_THIRD" ;;
    4) EMAIL="$EMAIL_FIRST" ;;
  esac
  api /objects POST "{\"kind\":\"object\",\"key\":\"e2e-news-$STAMP-$i\",\"class\":\"$CLASS_KEY\",\"data\":{\"email\":\"$EMAIL\"}}" >/dev/null
done
say "created 4 recipient objects"

# --- confirmed consents (local test shortcut: written directly) ---
sql "INSERT INTO newsletter_consents (site_id, email, status, consent_text, confirmed_at)
     VALUES (1, '$EMAIL_FIRST', 'confirmed', 'E2E local test consent', now()),
            (1, '$EMAIL_SECOND', 'confirmed', 'E2E local test consent', now()),
            (1, '$EMAIL_THIRD', 'confirmed', 'E2E local test consent', now())" >/dev/null
say "confirmed 3 consents"

# --- newsletter email document ---
PARENT_ID=$(sql "SELECT COALESCE((SELECT root_document_id FROM sites WHERE id = 1),
  (SELECT id FROM documents WHERE site_id = 1 AND parent_id IS NULL ORDER BY id LIMIT 1))")
[ -n "$PARENT_ID" ] || fail "site 1 has no root document"
DOCUMENT=$(api /documents POST "{\"site_id\":1,\"parent_id\":$PARENT_ID,\"key\":\"$DOC_KEY-$STAMP\",\"type\":\"email\",\"template\":\"site/emails/newsletter.html\"}")
DOC_ID=$(echo "$DOCUMENT" | jq -r .id)
api "/documents/$DOC_ID/settings" PUT "{\"template\":\"site/emails/newsletter.html\",\"email_subject\":\"$SUBJECT\",\"email_from\":\"newsletter@tonkago.test\"}" >/dev/null
api "/documents/$DOC_ID/publish" POST '{}' >/dev/null
say "created and published email document $DOC_ID"

# --- preview ---
SELECTION="\"document_id\":$DOC_ID,\"class_id\":$CLASS_ID,\"email_field\":\"email\",\"data\":{}"
PREVIEW=$(api "$NEWS/preview" POST "{$SELECTION}")
RECIPIENTS=$(echo "$PREVIEW" | jq '.recipients | length')
DUPLICATES=$(echo "$PREVIEW" | jq '.duplicates | length')
FINGERPRINT=$(echo "$PREVIEW" | jq -r .fingerprint)
[ "$RECIPIENTS" = "2" ] || fail "preview recipients = $RECIPIENTS, want 2"
[ "$DUPLICATES" = "1" ] || fail "preview duplicates = $DUPLICATES, want 1"
say "preview: $RECIPIENTS recipients, $DUPLICATES duplicate(s)"

# --- stale fingerprint must be rejected ---
CODE=$(curl -s -b "$JAR" -o /dev/null -w '%{http_code}' -X POST "$NEWS/campaigns" \
  -H "X-CSRF-Token: $CSRF" -H 'Content-Type: application/json' \
  -d "{$SELECTION,\"fingerprint\":\"stale\"}")
[ "$CODE" = "409" ] || fail "stale fingerprint start -> $CODE, want 409"
say "stale fingerprint rejected with 409"

# --- schedule a campaign, then cancel it: it must never be sent ---
SEND_AT=$(date -u -d '+1 hour' +%Y-%m-%dT%H:%M:%SZ)
CANCELLED_ID=$(api "$NEWS/campaigns" POST "{$SELECTION,\"fingerprint\":\"$FINGERPRINT\",\"send_at\":\"$SEND_AT\"}" | jq -r .id)
STATUS=$(api "$NEWS/campaigns/$CANCELLED_ID" | jq -r .status)
[ "$STATUS" = "scheduled" ] || fail "scheduled status = $STATUS"
api "$NEWS/campaigns/$CANCELLED_ID/cancel" POST '{}' >/dev/null
STATUS=$(api "$NEWS/campaigns/$CANCELLED_ID" | jq -r '.status + " " + (.counts.cancelled | tostring)')
[ "$STATUS" = "cancelled 2" ] || fail "cancelled campaign = $STATUS"
say "campaign $CANCELLED_ID scheduled and cancelled"

# --- start campaign, pause immediately, then resume ---
CAMPAIGN=$(api "$NEWS/campaigns" POST "{$SELECTION,\"fingerprint\":\"$FINGERPRINT\"}")
CAMPAIGN_ID=$(echo "$CAMPAIGN" | jq -r .id)
say "started campaign $CAMPAIGN_ID"
api "$NEWS/campaigns/$CAMPAIGN_ID/pause" POST '{}' >/dev/null
STATUS=$(api "$NEWS/campaigns/$CAMPAIGN_ID" | jq -r .status)
[ "$STATUS" = "paused" ] || fail "paused status = $STATUS"
say "campaign paused"
api "$NEWS/campaigns/$CAMPAIGN_ID/resume" POST '{}' >/dev/null
say "campaign resumed"

# --- throttle spacing check (60/h default => ~60s) ---
for _ in $(seq 1 20); do
  THROTTLE=$(sql "SELECT extract(epoch FROM GREATEST(next_send_at, now()) - now())::int FROM newsletter_throttle")
  [ "$THROTTLE" -gt 0 ] && break
  sleep 1
done
[ "$THROTTLE" -gt 30 ] || fail "throttle spacing = ${THROTTLE}s, want about 60s"
say "throttle spacing after first claim: ${THROTTLE}s"
# Speed the second mail up: the dispatcher sends it on its next tick.
sql "UPDATE newsletter_throttle SET next_send_at = now()" >/dev/null

# --- wait for both mails in Mailpit ---
say "waiting for 2 mails in Mailpit (subject: $SUBJECT)"
FOUND=0
for _ in $(seq 1 30); do
  # Local speed-up: release the hourly throttle so the dispatcher sends
  # the remaining deliveries on its next tick (default rate is 60/h).
  sql "UPDATE newsletter_throttle SET next_send_at = now()" >/dev/null
  sleep 3
  FOUND=$(curl -s "$MAILPIT/api/v1/messages?limit=100" | jq "[.messages[]? | select(.Subject == \"$SUBJECT\")] | length")
  if [ "$FOUND" = "2" ]; then break; fi
done
[ "$FOUND" = "2" ] || fail "mails found = $FOUND, want 2"
say "2 mails received"

# --- unsubscribe link present in the rendered mail ---
MAIL_ID=$(curl -s "$MAILPIT/api/v1/messages?limit=100" | jq -r ".messages[] | select(.Subject == \"$SUBJECT\") | .ID" | head -1)
BODY=$(curl -s "$MAILPIT/api/v1/message/$MAIL_ID" | jq -r .HTML)
echo "$BODY" | grep -q "/b/newsletter/unsubscribe?token=" || fail "unsubscribe link missing in mail body"
say "unsubscribe link present"
HEADERS=$(curl -s "$MAILPIT/api/v1/message/$MAIL_ID/headers")
echo "$HEADERS" | jq -e '."List-Unsubscribe"[0] and ."List-Unsubscribe-Post"[0] and ."Message-Id"[0] and .Date[0]' >/dev/null \
  || fail "delivery headers missing: $HEADERS"
say "List-Unsubscribe, Message-ID and Date present"

# --- one-click unsubscribe like Gmail does it (no cookie, no token form) ---
LINK=$(echo "$HEADERS" | jq -r '."List-Unsubscribe"[0]' | tr -d '<>')
CODE=$(curl -s -o /dev/null -w '%{http_code}' -X POST -d 'List-Unsubscribe=One-Click' "$BASE/b/newsletter/unsubscribe?${LINK#*\?}")
[ "$CODE" = "200" ] || fail "one-click unsubscribe -> $CODE"
GONE=$(sql "SELECT count(*) FROM newsletter_consents WHERE consent_text = 'E2E local test consent' AND status = 'unsubscribed'")
[ "$GONE" = "1" ] || fail "unsubscribed consents = $GONE, want 1"
say "one-click unsubscribe works"

# --- campaign finished with all mails sent ---
STATUS=$(api "$NEWS/campaigns/$CAMPAIGN_ID" | jq -r .status)
SENT=$(api "$NEWS/campaigns/$CAMPAIGN_ID" | jq '[.deliveries[] | select(.status == "sent")] | length')
[ "$STATUS" = "completed" ] || fail "final status = $STATUS, want completed"
[ "$SENT" = "2" ] || fail "sent deliveries = $SENT, want 2"
say "campaign completed with $SENT sent deliveries"

say "E2E OK (campaign $CAMPAIGN_ID, document $DOC_ID)"
