#!/bin/bash
# Local newsletter E2E against a running TonkaGo instance with Mailpit:
# admin login, recipient class/objects with confirmed consents, an email
# document, preview + campaign start, pause/resume and the dispatcher
# sending through Mailpit. Synthetic data only (e2e-* prefix).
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
  local args=(-s -b "$JAR" -w '\n%{http_code}' -X "$method" "$API$path")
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
CLASS_ID=$(echo "$CLASSES" | jq -r ".[] | select(.key == \"$CLASS_KEY\") | .id")
[ -n "$CLASS_ID" ] || fail "class id not found"

CLASSES=$(api /classes)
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
DOCUMENT=$(api /documents POST "{\"site_id\":1,\"key\":\"$DOC_KEY-$STAMP\",\"type\":\"email\",\"template\":\"site/emails/newsletter.html\"}")
DOC_ID=$(echo "$DOCUMENT" | jq -r .id)
api "/documents/$DOC_ID/settings" PUT "{\"template\":\"site/emails/newsletter.html\",\"email_subject\":\"$SUBJECT\",\"email_from\":\"newsletter@tonkago.test\"}" >/dev/null
api "/documents/$DOC_ID/publish" POST '{}' >/dev/null
say "created and published email document $DOC_ID"

# --- preview ---
PREVIEW=$(api "/documents/$DOC_ID/newsletters/preview" POST "{\"class_id\":$CLASS_ID,\"email_field\":\"email\",\"data\":{}}")
RECIPIENTS=$(echo "$PREVIEW" | jq '.recipients | length')
DUPLICATES=$(echo "$PREVIEW" | jq '.duplicates | length')
FINGERPRINT=$(echo "$PREVIEW" | jq -r .fingerprint)
[ "$RECIPIENTS" = "2" ] || fail "preview recipients = $RECIPIENTS, want 2"
[ "$DUPLICATES" = "1" ] || fail "preview duplicates = $DUPLICATES, want 1"
say "preview: $RECIPIENTS recipients, $DUPLICATES duplicate(s)"

# --- stale fingerprint must be rejected ---
CODE=$(curl -s -b "$JAR" -o /dev/null -w '%{http_code}' -X POST "$API/documents/$DOC_ID/newsletters" \
  -H "X-CSRF-Token: $CSRF" -H 'Content-Type: application/json' \
  -d "{\"class_id\":$CLASS_ID,\"email_field\":\"email\",\"data\":{},\"fingerprint\":\"stale\"}")
[ "$CODE" = "409" ] || fail "stale fingerprint start -> $CODE, want 409"
say "stale fingerprint rejected with 409"

# --- start campaign, pause immediately, then resume ---
CAMPAIGN=$(api "/documents/$DOC_ID/newsletters" POST "{\"class_id\":$CLASS_ID,\"email_field\":\"email\",\"data\":{},\"fingerprint\":\"$FINGERPRINT\"}")
CAMPAIGN_ID=$(echo "$CAMPAIGN" | jq -r .id)
say "started campaign $CAMPAIGN_ID"
api "/newsletters/$CAMPAIGN_ID/pause" POST '{}' >/dev/null
STATUS=$(api "/newsletters/$CAMPAIGN_ID" | jq -r .status)
[ "$STATUS" = "paused" ] || fail "paused status = $STATUS"
say "campaign paused"
api "/newsletters/$CAMPAIGN_ID/resume" POST '{}' >/dev/null
say "campaign resumed"

# --- throttle spacing check (60/h default => ~60s) ---
sleep 2
THROTTLE=$(sql "SELECT COALESCE(GREATEST(0, extract(epoch FROM next_send_at - now())::int), 0) FROM newsletter_throttle")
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
echo "$BODY" | grep -q "/_tonkago/newsletter/unsubscribe?token=" || fail "unsubscribe link missing in mail body"
say "unsubscribe link present"

# --- campaign finished with all mails sent ---
STATUS=$(api "/newsletters/$CAMPAIGN_ID" | jq -r .status)
SENT=$(api "/newsletters/$CAMPAIGN_ID" | jq '[.deliveries[] | select(.status == "sent")] | length')
[ "$STATUS" = "completed" ] || fail "final status = $STATUS, want completed"
[ "$SENT" = "2" ] || fail "sent deliveries = $SENT, want 2"
say "campaign completed with $SENT sent deliveries"

say "E2E OK (campaign $CAMPAIGN_ID, document $DOC_ID)"
