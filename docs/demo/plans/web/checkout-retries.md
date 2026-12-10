---
status: active
repo: acme/web
prs: [39]
blocked_by: []
---
# Checkout retries

## Why

A payment provider timeout fails the whole checkout, and the customer sees a generic error. About 0.4% of orders hit it.

## Decisions

- Retry the authorize call twice with jitter; never retry capture.
- Show "still working" after 3 seconds instead of a spinner with no text.

## Log
- 2026-12-07 Captured.
- 2026-12-09 Opened #39.
