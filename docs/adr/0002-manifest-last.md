# ADR 0002: Publish a manifest after all files

## Status
Accepted

## Context
Data lake consumers (crawlers, ETL jobs, analysts) discover new data by
listing prefixes. If they read while an export is still running, they load a
partial dataset and nobody notices. S3 has no transactions across objects.

## Decision
Every job writes its data files first and a manifest last, at
`exports/_manifests/<job_id>.json`. The manifest lists each file with tenant,
domain, key, row count, size and SHA-256, plus the tasks that failed.

Consumers treat a job as visible only when its manifest exists, and can verify
each file against the checksum.

## Consequences
- Readers never act on half-finished exports.
- Partial exports are explicit: the manifest carries the errors, and the job
  status is `partial`.
- If the manifest cannot be written, the job fails even if every data file was
  uploaded, because consumers cannot use it.
- Orphaned files from failed jobs may remain; a lifecycle rule on the bucket
  can expire objects not referenced by any manifest.
