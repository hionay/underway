---
status: ready
repo: acme/api
prs: []
blocked_by: []
---
# Billing export to CSV

## Why

Finance rebuilds the monthly invoice report by hand from three admin pages.

## Decisions

- One CSV per month from the invoices table, streamed, no background job.

## Log
- 2026-11-26 Captured.
