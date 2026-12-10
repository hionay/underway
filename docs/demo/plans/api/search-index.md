---
status: active
repo: acme/api
prs: [41, 42, 44]
blocked_by: []
---
# Faster search index

## Why

Search on the admin dashboard takes 2 to 4 seconds on accounts with more than 50k records. Support gets a ticket about it most weeks, and the slow query also holds a connection long enough to trip the pool alarm at peak.

## Decisions

- Move search to a trigram index on `records.title` and `records.tags`. Postgres already runs it; no new service.
- Build the index concurrently in a migration of its own, so deploys don't lock the table.
- Keep the old `ILIKE` path behind a flag for one release, then delete it.

## Log
- 2026-12-02 Captured.
- 2026-12-04 Wrote Why and Decisions.
- 2026-12-05 #41 migration merged.
- 2026-12-08 #42 query rewrite merged.
- 2026-12-10 Opened #44: remove the ILIKE fallback.
