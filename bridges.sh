#!/usr/bin/env bash
# Prints fresh bridges for Russia, one per line. Needs curl, jq and internet access. Every day the bridges are different.
set -euo pipefail

curl -fsS --retry 3 --max-time 60 -H 'Content-Type: application/vnd.api+json' -d '{"country":"ru"}' \
  https://bridges.torproject.org/moat/circumvention/settings |
  jq -er '.settings[].bridges.bridge_strings[]'
