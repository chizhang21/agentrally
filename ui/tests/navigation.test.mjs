import { test } from "node:test";
import assert from "node:assert/strict";
import { parseRoute } from "../static/router.js";
import { navigationModel, switchScope } from "../static/navigation.js";

test("navigation identifies native details and connections without losing cluster scope", () => {
  for (const [path, expected] of [
    [
      "/clusters/east/agent-groups/demo/definitions/worker",
      "/definitions?cluster=east",
    ],
    [
      "/clusters/east/agent-groups/demo/instances/agent",
      "/instances?cluster=east",
    ],
    [
      "/clusters/east/agent-groups/demo/tool-gateway",
      "/tool-gateways?cluster=east",
    ],
    ["/clusters/east/events", "/clusters"],
  ]) {
    const model = navigationModel(parseRoute(path), { platformAdmin: true });
    const active = Object.values(model)
      .flat()
      .filter((item) => item.active);
    assert.deepEqual(
      active.map((item) => item.url),
      [expected],
    );
  }
  assert.equal(
    switchScope(parseRoute("/definitions?cluster=east"), "west"),
    "/definitions?cluster=west",
  );
  assert.equal(
    switchScope(
      parseRoute("/clusters/east/agent-groups/demo/instances/agent"),
      "",
    ),
    "/instances",
  );
});

test("members retain integration visibility while user administration is restricted", () => {
  const model = navigationModel(parseRoute("/authentication"), {});
  assert.equal(model.connections.length, 2);
  assert.equal(
    model.platform.some((item) => item.url === "/users"),
    false,
  );
  assert.equal(
    model.platform.find((item) => item.active).url,
    "/authentication",
  );
  assert.equal(parseRoute("/instances?cluster=../../west").kind, "unknown");
});
