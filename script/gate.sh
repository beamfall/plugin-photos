#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

# >>> machine gate slot (CORE-1470)
# The full gate runs under core's machine-wide gate slot, so one full gate runs on the machine at a
# time across repositories. The cheap checks (this block's own contract test and gofmt) run first and
# stop a red gate before it queues. A waiting gate prints the holder and its queue position;
# BEAMFALL_GATE_SLOT_NOWAIT=1 exits 69 with GATE_SLOT_BUSY instead, and
# `python3 ../beamfall/script/gate-slot.py --status` shows the queue. A gate started under a slot
# holder re-enters without queueing. Without a core checkout (CORE_REPO, or ../beamfall) the gate says
# so and runs without the slot. Named steps and self-test runs do not queue.
if [ "${BEAMFALL_GATE_BODY:-}" = 1 ]; then
  unset BEAMFALL_GATE_BODY
elif { [ "$#" -eq 0 ] || [ "$1" = gate ]; } && [ "${BEAMFALL_GATE_SELF_TEST:-0}" != 1 ]; then
  echo "== machine gate slot contract =="
  script/gate_slot_test.sh
  echo "== gofmt =="
  fmt_out="$(gofmt -l .)"
  if [ -n "$fmt_out" ]; then
    echo "gofmt: files need formatting:"
    echo "$fmt_out"
    exit 1
  fi
  gate_core="${CORE_REPO:-${BEAMFALL_SERVER_REPO:-../beamfall}}"
  if [ -f "$gate_core/script/gate-slot.py" ]; then
    BEAMFALL_GATE_BODY=1 exec python3 "$gate_core/script/gate-slot.py" -- "$PWD/script/gate.sh" "$@"
  fi
  echo "gate: no core checkout at $gate_core (set CORE_REPO); running without the machine gate slot" >&2
fi
# <<< machine gate slot

run_gate() {
  echo "== gofmt =="
  fmt_out="$(gofmt -l .)"
  if [ -n "$fmt_out" ]; then
    echo "gofmt: files need formatting:"
    echo "$fmt_out"
    exit 1
  fi

  echo "== go vet =="
  go vet ./...

  echo "== test-depth contract + per-package coverage =="
  python3 .github/workflows/test_depth_gate.py check
  echo "== workflow least-authority policy (CORE-0502) =="
  python3 -I .github/workflows/workflow_policy.py

  echo "== golangci-lint =="
  golangci-lint run ./...

  echo "ALL GATES GREEN"
}

case "${1:-gate}" in
  gate)
    run_gate
    ;;
  race)
    go test -race -count=1 ./...
    ;;
  fuzz)
    fuzz_time="${FUZZ_TIME:-20s}"
    if [[ ! "$fuzz_time" =~ ^([1-9][0-9]*)(s|x)$ ]]; then
      echo "fuzz: FUZZ_TIME must be a positive whole-second or execution budget" >&2
      exit 1
    fi
    python3 .github/workflows/test_depth_gate.py contract
    go test -run '^$' -fuzz '^FuzzReadEXIF$' -fuzztime="$fuzz_time" ./internal/exif
    ;;
  *)
    echo "usage: $0 [gate|race|fuzz]" >&2
    exit 2
    ;;
esac
