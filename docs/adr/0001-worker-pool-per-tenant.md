# ADR 0001: Worker pool over tenants, sequential domains

## Status
Accepted

## Context
An export covers T tenants and D domains. Running all T x D pairs in parallel
finishes fastest on paper, but it hammers the source API (which also serves
production traffic) and makes memory and connection usage unpredictable.
Running everything sequentially is safe but too slow when tenants grow.

## Decision
- A fixed pool of `EXPORT_WORKERS` goroutines consumes tenants from a channel.
- Each worker exports the domains of its tenant one after another.
- At most `EXPORT_WORKERS` requests are in flight against the source at any
  time, regardless of how many tenants or domains there are.
- Each (tenant, domain) streams rows into a gzip CSV temp file, so memory does
  not depend on volume, and the upload has a known size.
- Errors are isolated per task: a failure is recorded in the task result and
  the worker moves on.
- Cancellation flows through `context`: the feeder stops handing out tenants,
  workers stop between domains, and in-flight requests are cancelled.

## Consequences
- Throughput scales linearly with workers until the source becomes the limit,
  and the knob is a single env var.
- A very large tenant can make its worker the long pole. Splitting large
  tenants by time range would be the next step if that becomes a problem.
- `TestWorkerPoolBoundsConcurrency` asserts the in-flight bound, and
  `TestCancellationStopsTheRun` asserts the run stops early.
