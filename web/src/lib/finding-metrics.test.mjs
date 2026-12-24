import assert from "node:assert/strict";
import test from "node:test";

import { findingMetricsComparison } from "./finding-metrics.ts";

const full = {
  generated_at: "2026-12-09T23:00:00Z",
  trend: [{ open: 0 }, { open: 0 }, { open: 3 }],
  data_quality: { missing_snapshot_days: 0 },
};

test("complete zero-activity days remain comparable", () => {
  assert.equal(findingMetricsComparison(full, full, 3).previous, full);
});

test("a padded, incomplete period suppresses deltas even with a valid closing snapshot", () => {
  const incomplete = { ...full, data_quality: { missing_snapshot_days: 1 } };
  for (const [current, previous, currentMissing, previousMissing] of [
    [incomplete, full, 1, 0],
    [full, incomplete, 0, 1],
    [incomplete, incomplete, 1, 1],
  ]) {
    assert.deepEqual(findingMetricsComparison(current, previous, 3), {
      current,
      previous: undefined,
      currentMissing,
      previousMissing,
    });
  }
});

test("older payloads without a coverage count distinguish missing snapshots from zero stock", () => {
  const legacy = { trend: [{ open: null }, { open: 0 }] };
  const result = findingMetricsComparison(full, legacy, 3);
  assert.equal(result.previousMissing, 2);
  assert.equal(result.previous, undefined);
});
