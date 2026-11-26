# go-data-exporter

[![ci](https://github.com/neslip/go-data-exporter/actions/workflows/ci.yml/badge.svg)](https://github.com/neslip/go-data-exporter/actions/workflows/ci.yml)

Multi-tenant exporter in Go that pulls paginated data from an operational API
and lands it in S3 as partitioned, gzip-compressed CSV for an analytics data
lake. Includes a bounded worker pool per tenant, retries with jitter, feature
flags per domain, a manifest written last, an Echo API, a CLI, and an
end-to-end run against LocalStack in CI.

All data is synthetic. This is an original reference implementation, not code
extracted from any company project.

## Flow

```mermaid
flowchart LR
    Trigger["POST /exports or CLI"] --> Jobs
    Jobs --> Pool["Worker pool, N tenants in parallel"]
    Pool -->|"cursor pagination + retries"| Source["Source API"]
    Pool -->|"stream rows"| CSV["gzip CSV in a temp file"]
    CSV -->|"PutObject + retries"| S3[("S3 / LocalStack")]
    Pool --> Manifest["_manifests/job.json, written last"]
    Manifest --> S3
```

Objects are laid out for partition pruning:

```
exports/orders/tenant=acme/dt=2026-01-01/exp_3f9c2a.csv.gz
exports/payments/tenant=acme/dt=2026-01-01/exp_3f9c2a.csv.gz
exports/_manifests/exp_3f9c2a.json
```

## What it demonstrates

- **Bounded parallelism**: tenants run in parallel up to `EXPORT_WORKERS`;
  domains within a tenant run sequentially, capping the load per tenant on the
  source. A test asserts the in-flight requests never exceed the pool size.
- **Constant memory**: rows stream into a gzip CSV temp file while a SHA-256 is
  computed on the fly; the file is uploaded with a known size and removed.
- **Resilience**: retries with exponential backoff and full jitter on 429, 5xx
  and network errors; 4xx are permanent. One failing tenant or domain does not
  fail the others: the job ends as `partial` and the manifest lists the errors.
- **Correct pagination**: opaque cursors, and a guard against a source that
  returns the same cursor twice (instead of looping forever).
- **Consumer-friendly output**: fixed column order per domain, header even for
  empty exports, and a manifest with row counts, sizes and checksums published
  only after every file. See [ADR 0002](docs/adr/0002-manifest-last.md).
- **Feature flags**: `EXPORT_<DOMAIN>_ENABLED=false` turns a domain off without
  a deploy.
- **Graceful shutdown**: SIGTERM cancels running jobs through `context`; they
  finish as `cancelled`.
- **Safe keys**: tenant IDs are validated before they become part of an S3 key
  or a file path.

See [ADR 0001](docs/adr/0001-worker-pool-per-tenant.md) for the concurrency design.

## Layout

```
cmd/api/                    Echo API: start and poll export jobs
cmd/exporter/               CLI for cron jobs and backfills
cmd/source-api/             Simulated paginated source with failure injection
internal/domain/            Schemas, jobs, status rules
internal/app/               Exporter (worker pool) and Jobs
internal/csvgz/             Streaming gzip CSV writer
internal/adapters/source/   HTTP client and deterministic data generator
internal/adapters/sink/     S3, local directory and in-memory sinks
internal/adapters/httpapi/  Echo handlers
internal/config/            Environment config and feature flags
internal/retry/             Backoff with full jitter
```

## Run

With Docker (LocalStack S3):

```bash
make docker-up      # localstack + source-api (10% failures) + exporter API
make e2e            # starts an export, waits, lists objects in S3
```

Without Docker (writes to `./out`):

```bash
make run-source     # terminal 1
make export         # terminal 2: CLI, prints a JSON summary
```

API:

```bash
curl -s localhost:8080/exports -H 'content-type: application/json' \
  -d '{"tenants":["acme","globex"],"domains":["orders","payments"]}'
curl -s localhost:8080/exports/<id>
```

## Test

```bash
make test     # unit tests with -race, including a fake S3 endpoint
make lint
```

## Configuration

See [`.env.example`](.env.example). Main variables: `SOURCE_URL`, `SINK`
(`s3` or `local`), `S3_BUCKET`, `S3_ENDPOINT`, `EXPORT_WORKERS`,
`EXPORT_PAGE_SIZE`, `EXPORT_<DOMAIN>_ENABLED`.

## License

MIT, see [LICENSE](LICENSE).
