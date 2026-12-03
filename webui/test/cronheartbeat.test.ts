// omega webui: the cron row's quiet mark - a fire in flight that stops reporting past its
// window paints the dot ORANGE and carries the age in the tooltip. Advisory only: no verb,
// no disable, no block reads it.
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import {
  FALLBACK_HEARTBEAT_TIMEOUT_S,
  cronDotLabel,
  cronDotLive,
  cronDotOf,
  cronRowState,
  cronHeartbeatAgeS,
  cronHeartbeatTimeoutS,
  cronQuiet,
  quietAge,
} from "../../harness/cron/ui/statusDot.ts";

const HB = "2026-11-11T09:00:00Z";
const at = (seconds: number) => Date.parse(HB) + seconds * 1000;

describe("cron quiet mark", () => {
  it("a live fire inside its window keeps the last outcome and pulses", () => {
    const job = { status: "ok", running: true, heartbeat: HB, heartbeat_timeout: 600 };
    assert.equal(cronDotOf(job, at(60)), "ok", "a reporting fire reads its outcome");
    assert.equal(cronDotLive(job, at(60)), true, "a reporting fire pulses");
    assert.equal(cronQuiet(job, at(60)), false);
  });

  it("a live fire past its window turns ORANGE", () => {
    const job = { status: "ok", running: true, heartbeat: HB, heartbeat_timeout: 600 };
    assert.equal(cronDotOf(job, at(601)), "stale", "one second past the window is stale");
    assert.equal(cronDotOf(job, at(600)), "ok", "exactly at the window is not yet stale");
    assert.equal(cronDotLive(job, at(601)), false, "a quiet fire keeps its orange, unanimated");
  });

  it("the orange outranks the last outcome, never leaks onto an idle row", () => {
    assert.equal(
      cronDotOf({ status: "error", running: true, heartbeat: HB, heartbeat_timeout: 600 }, at(900)),
      "stale",
      "a quiet fire is the state worth seeing, whatever the last fire did",
    );
    assert.equal(
      cronDotOf({ status: "ok", running: false, heartbeat: HB, heartbeat_timeout: 600 }, at(9000)),
      "ok",
      "a row that is not running never reads stale, however old its mark",
    );
  });

  it("no heartbeat yet is not stale - the row falls back to the server's default window", () => {
    const fresh = { status: "ok", running: true };
    assert.equal(cronHeartbeatAgeS({}, at(0)), null);
    assert.equal(cronQuiet(fresh, at(0)), false);
    assert.equal(cronDotOf(fresh, at(0)), "ok");
    assert.equal(
      cronHeartbeatTimeoutS({}),
      FALLBACK_HEARTBEAT_TIMEOUT_S,
      "a wire without the window uses the fallback",
    );
    assert.equal(cronHeartbeatTimeoutS({ heartbeat_timeout: 0 }), FALLBACK_HEARTBEAT_TIMEOUT_S);
    assert.equal(cronHeartbeatTimeoutS({ heartbeat_timeout: 45 }), 45, "the row's own window wins");
  });

  it("the tooltip carries the age and the window it crossed", () => {
    const job = { status: "ok", running: true, heartbeat: HB, heartbeat_timeout: 600 };
    const label = cronDotLabel(job, at(1050));
    assert.match(label, /running but quiet for 17m 30s/);
    assert.match(label, /no heartbeat past 10m 00s/);
  });

  it("the result line wears the same one word as the dot", () => {
    const job = { status: "ok", running: true, heartbeat: HB, heartbeat_timeout: 600 };
    assert.equal(cronRowState(job, at(60)), "live");
    assert.equal(cronRowState(job, at(1200)), "stale");
    assert.equal(
      cronRowState({ status: "error", heartbeat: HB }, at(1200)),
      "error",
      "an ended fire's old mark colors nothing",
    );
  });

  it("ages read the way an operator scans them", () => {
    assert.equal(quietAge(42), "42s");
    assert.equal(quietAge(425), "7m 05s");
    assert.equal(quietAge(4325), "1h 12m");
    assert.equal(cronHeartbeatAgeS({ heartbeat: HB }, at(-30)), 0, "a clock behind the server never paints orange");
  });
});
