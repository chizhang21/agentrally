import { test } from "node:test";
import assert from "node:assert/strict";
import { parseRoute, groupURL, instanceURL } from "../static/router.js";

test("native routes qualify names with their cluster and group", () => {
  const path = instanceURL("east", "demo", "agent.one");
  assert.equal(path, "/clusters/east/agent-groups/demo/instances/agent.one");
  assert.deepEqual(parseRoute(path), {
    kind: "instance",
    path,
    query: {},
    clusterId: "east",
    groupName: "demo",
    instanceName: "agent.one",
  });
  assert.equal(parseRoute(groupURL("west", "demo", "pvcs")).tab, "pvcs");
  assert.equal(parseRoute("/agent-groups").kind, "groups");
  assert.equal(parseRoute("/clusters/east/events").tab, "events");
  assert.deepEqual(parseRoute("/clusters/east/instances"), {
    kind: "cluster",
    path: "/clusters/east/instances",
    query: {},
    clusterId: "east",
    tab: "instances",
  });
});

test("removed and malformed routes stay unknown", () => {
  for (const path of [
    "/operations",
    "/agent-groups/old-id",
    "/clusters/east/agent-groups/demo/collaboration",
    "/clusters/east/agent-groups/demo/instances/agent/logs",
    "/clusters/east/agent-groups/demo/unknown",
  ])
    assert.equal(parseRoute(path).kind, "unknown", path);
});
