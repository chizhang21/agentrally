import { test } from "node:test";
import assert from "node:assert/strict";
import { renderDiscoveryEvents } from "../static/discovery-events.js";

const report = (name, conditions, generation = 2) => ({
  metadata: { name, generation },
  status: { conditions },
});
const condition = (type, status, time, observedGeneration = 2) => ({
  type,
  status,
  lastTransitionTime: time,
  observedGeneration,
  reason: "ResourcesObserved",
  message: "Configuration observed",
});

test("discovery events sort transitions across reports with unknown times last", () => {
  const html = renderDiscoveryEvents([
    report("first", [
      condition("Older", "True", "2026-10-20T00:00:00Z"),
      condition("Undated", "True"),
    ]),
    report("second", [
      condition("Newer", "False", "2026-10-23T00:00:00Z"),
      condition("InvalidTime", "Unknown", "invalid"),
    ]),
  ]);
  assert.ok(html.indexOf("Newer") < html.indexOf("Older"));
  assert.ok(html.indexOf("Older") < html.indexOf("Undated"));
  assert.ok(html.indexOf("Older") < html.indexOf("InvalidTime"));
  assert.match(html, /class="status warn">Warning/);
  assert.match(html, /class="status good">Normal/);
  assert.match(html, /class="status neutral">Unknown/);
  assert.match(html, /CapabilityDiscovery\/second/);
  assert.match(html, /datetime="2026-10-23T00:00:00Z"/);
  assert.match(html, /not a complete event history/);
  assert.doesNotMatch(html, /Invalid Date/);
});

test("stale and missing-generation observations never become normal events", () => {
  for (const resource of [
    report("stale", [condition("RuntimeReady", "True", undefined, 1)]),
    { status: { conditions: [{ type: "DiscoveryReady", status: "True" }] } },
  ]) {
    const html = renderDiscoveryEvents([resource]);
    assert.match(html, /class="status neutral">Unknown/);
    assert.match(html, /Observed generation/);
    assert.doesNotMatch(html, />Normal</);
  }
});

test("event data is escaped and an empty snapshot explains missing updates", () => {
  const payload = '<img src=x onerror="alert(1)">';
  const html = renderDiscoveryEvents([
    report(payload, [
      { ...condition(payload, "False"), reason: payload, message: payload },
    ]),
  ]);
  assert.doesNotMatch(html, /<img|<script/);
  assert.match(html, /&lt;img/);
  for (const reports of [undefined, [], [report("empty", [])], [{}]]) {
    assert.match(renderDiscoveryEvents(reports), /No discovery events/);
  }
});
