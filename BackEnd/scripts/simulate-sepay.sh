#!/usr/bin/env bash
set -euo pipefail

# Local SePay incoming webhook simulator for Phase 4 testing & demo.
# Usage:
#   ./BackEnd/scripts/simulate-sepay.sh --scenario valid --ref HMSXXXXXXXXXX --amount 1000000
#   ./BackEnd/scripts/simulate-sepay.sh --scenario duplicate --ref HMSXXXXXXXXXX --amount 1000000 --tx-id 90001
#   ./BackEnd/scripts/simulate-sepay.sh --scenario late --ref HMSXXXXXXXXXX --amount 1000000
#   ./BackEnd/scripts/simulate-sepay.sh --scenario mismatch --ref HMSXXXXXXXXXX --amount 500000
#   ./BackEnd/scripts/simulate-sepay.sh --scenario invalid-key --ref HMSXXXXXXXXXX --amount 1000000

SCENARIO="valid"
REF=""
AMOUNT="1000000"
BASE_URL="${API_BASE_URL:-http://localhost:8080}"
SECRET="${SEPAY_WEBHOOK_SECRET:-dev-sepay-secret}"
ACCOUNT="${SEPAY_RECEIVING_ACCOUNT:-0123456789}"
TX_ID=""

while [[ $# -gt 0 ]]; do
  case "$1" in
    --scenario) SCENARIO="$2"; shift 2 ;;
    --ref)      REF="$2"; shift 2 ;;
    --amount)   AMOUNT="$2"; shift 2 ;;
    --url)      BASE_URL="$2"; shift 2 ;;
    --secret)   SECRET="$2"; shift 2 ;;
    --account)  ACCOUNT="$2"; shift 2 ;;
    --tx-id)    TX_ID="$2"; shift 2 ;;
    *)
      echo "Unknown argument: $1" >&2
      exit 1
      ;;
  esac
done

if [[ -z "$TX_ID" ]]; then
  TX_ID="$(date +%s)01"
fi

AUTH_HEADER="Apikey ${SECRET}"
TRANSFER_AMOUNT="$AMOUNT"
CONTENT="Thanh toan dat phong ${REF}"
CODE="${REF}"

case "$SCENARIO" in
  valid|late)
    ;;
  duplicate)
    ;;
  mismatch)
    CONTENT="Thanh toan lech tien ${REF}"
    ;;
  invalid-key)
    AUTH_HEADER="Apikey wrong-secret-key"
    ;;
  *)
    echo "Unsupported scenario: $SCENARIO (use valid|duplicate|late|mismatch|invalid-key)" >&2
    exit 1
    ;;
esac

TX_DATE="$(date '+%Y-%m-%d %H:%M:%S')"
PAYLOAD=$(cat <<EOF
{
  "id": ${TX_ID},
  "gateway": "Vietcombank",
  "transactionDate": "${TX_DATE}",
  "accountNumber": "${ACCOUNT}",
  "transferType": "in",
  "transferAmount": ${TRANSFER_AMOUNT},
  "content": "${CONTENT}",
  "code": "${CODE}"
}
EOF
)

send_once() {
  echo ">>> POST ${BASE_URL}/api/v1/webhooks/sepay (scenario=${SCENARIO}, tx_id=${TX_ID}, ref=${REF}, amount=${TRANSFER_AMOUNT})"
  curl -sS -i -X POST "${BASE_URL}/api/v1/webhooks/sepay" \
    -H "Content-Type: application/json" \
    -H "Authorization: ${AUTH_HEADER}" \
    -d "${PAYLOAD}"
  echo ""
}

send_once
if [[ "$SCENARIO" == "duplicate" ]]; then
  echo ">>> Sending duplicate webhook with identical provider tx id (${TX_ID})..."
  send_once
fi
