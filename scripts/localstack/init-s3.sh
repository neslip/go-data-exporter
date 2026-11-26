#!/usr/bin/env bash
# Runs inside LocalStack when it is ready: creates the data lake bucket.
set -euo pipefail
awslocal s3 mb s3://datalake
