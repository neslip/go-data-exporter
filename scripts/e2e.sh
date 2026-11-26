#!/usr/bin/env bash
# Starts an export through the API, waits for it and lists the objects in
# LocalStack. Expects `docker compose up` to be running.
set -euo pipefail

API="${API:-http://localhost:8080}"
TENANTS="${TENANTS:-acme,globex,initech}"

for _ in $(seq 1 60); do
  curl -sf "$API/healthz" >/dev/null && break
  sleep 2
done

BODY=$(jq -cn --arg t "$TENANTS" '{tenants: ($t | split(","))}')
ID=$(curl -sf -X POST "$API/exports" -H 'content-type: application/json' -d "$BODY" | jq -r .id)
echo "started job $ID"

STATUS=running
for _ in $(seq 1 120); do
  STATUS=$(curl -sf "$API/exports/$ID" | jq -r .status)
  [ "$STATUS" != "running" ] && break
  sleep 1
done

curl -sf "$API/exports/$ID" | jq '{status, manifest_key, tasks: [.tasks[] | {tenant, domain, rows, pages, error}]}'
docker compose exec -T localstack awslocal s3 ls --recursive s3://datalake/

if [ "$STATUS" != "succeeded" ]; then
  echo "export finished with status $STATUS" >&2
  exit 1
fi
