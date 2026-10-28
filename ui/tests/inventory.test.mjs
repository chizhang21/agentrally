import { test } from "node:test";
import assert from "node:assert/strict";
import { AgentRallyClient } from "../static/client.js";
import {
  loadGroups,
  loadInstances,
  summarizeCluster,
} from "../static/inventory.js";

const response = (items) => new Response(JSON.stringify({ items }));
const group = (name, clusterId = "east") => ({
  resource: { metadata: { name } },
  role: "Member",
  clusterId,
});
test("group inventory retains cluster identity and accessible results when another cluster fails", async () => {
  const api = new AgentRallyClient(async (path) => {
    if (path === "/v1/clusters/east/agent-groups")
      return response([group("team")]);
    assert.equal(path, "/v1/clusters/west/agent-groups");
    return new Response(
      JSON.stringify({ error: { message: "Cluster unavailable" } }),
      { status: 503 },
    );
  });
  const result = await loadGroups(api, [{ id: "east" }, { id: "west" }]);
  assert.equal(result.items.length, 1);
  assert.equal(result.items[0].clusterId, "east");
  assert.equal(result.items[0].role, "Member");
  assert.deepEqual(result.issues, [
    { clusterId: "west", message: "Cluster unavailable" },
  ]);
});

test("cluster agents preserve duplicate names and native AgentGroup references across namespaces", async () => {
  const api = new AgentRallyClient(async (path) => {
    const groupName = path.includes("/team-a/") ? "team-a" : "team-b";
    assert.equal(path, `/v1/clusters/east/agent-groups/${groupName}/instances`);
    return response([
      {
        resource: {
          metadata: { name: "agent", namespace: "unrelated-runtime-namespace" },
          spec: { agentGroupRef: { name: groupName } },
        },
      },
    ]);
  });
  const result = await loadInstances(api, [group("team-a"), group("team-b")]);
  assert.equal(result.items.length, 2);
  assert.deepEqual(
    result.items.map((view) => view.clusterId),
    ["east", "east"],
  );
  assert.deepEqual(
    result.items.map((view) => view.resource.spec.agentGroupRef.name),
    ["team-a", "team-b"],
  );
  assert.deepEqual(result.issues, []);
});

test("definition inventory calls the definitions API instead of showing live instances", async () => {
  const paths = [];
  const api = new AgentRallyClient(async (path) => {
    paths.push(path);
    return response([
      { resource: { kind: "AgentDefinition", metadata: { name: "template" } } },
    ]);
  });
  const result = await loadInstances(
    api,
    [group("team-a")],
    undefined,
    "definitions",
  );
  assert.deepEqual(paths, [
    "/v1/clusters/east/agent-groups/team-a/definitions",
  ]);
  assert.equal(result.items[0].resource.kind, "AgentDefinition");
});

test("one unready group does not hide agents in other groups or turn its failure into an empty success", async () => {
  const api = new AgentRallyClient(async (path) =>
    path.includes("/pending/")
      ? new Response(
          JSON.stringify({ error: { message: "Group is not ready" } }),
          { status: 409 },
        )
      : response([
          {
            resource: {
              metadata: { name: "agent" },
              spec: { agentGroupRef: { name: "ready" } },
            },
          },
        ]),
  );
  const result = await loadInstances(api, [group("pending"), group("ready")]);
  assert.equal(result.items.length, 1);
  assert.deepEqual(result.issues, [
    { clusterId: "east", groupName: "pending", message: "Group is not ready" },
  ]);
});

test("cancelled inventory requests do not report a misleading empty inventory", async () => {
  const controller = new AbortController();
  const api = new AgentRallyClient(async () => {
    controller.abort();
    throw new DOMException("Aborted", "AbortError");
  });
  await assert.rejects(loadGroups(api, [{ id: "east" }], controller.signal), {
    name: "AbortError",
  });
  await assert.rejects(loadInstances(api, [group("demo")], controller.signal), {
    name: "AbortError",
  });
});

test("overview readiness uses current observations and classifies suspended and deleting Agents separately", () => {
  const item = (status, options = {}) => ({
    resource: {
      metadata: {
        generation: options.generation || 1,
        ...(options.deleting
          ? { deletionTimestamp: "2026-10-20T12:00:00Z" }
          : {}),
      },
      spec: { operatingMode: options.suspended ? "Suspended" : "Running" },
      status: {
        conditions: status
          ? [
              { type: "Ready", status, observedGeneration: 1 },
              ...(options.observedSuspended !== undefined
                ? [
                    {
                      type: "Suspended",
                      status: options.observedSuspended ? "True" : "False",
                      observedGeneration: 1,
                    },
                  ]
                : []),
            ]
          : [],
      },
    },
  });
  const summary = summarizeCluster({
    groups: [
      item("True"),
      item("True", { generation: 2 }),
      item("True", { deleting: true }),
    ],
    instances: [
      item("True"),
      item("False"),
      item("True", { generation: 2 }),
      item(),
      item("False", { suspended: true, observedSuspended: true }),
      item("False", { suspended: true, observedSuspended: false }),
      item("False", { observedSuspended: true }),
      item("False", { observedSuspended: true, generation: 2 }),
      item("True", { deleting: true }),
    ],
  });
  assert.deepEqual(summary.groups, { total: 3, ready: 1, complete: true });
  assert.deepEqual(summary.agents, {
    total: 9,
    states: { ready: 1, notReady: 2, unknown: 3, suspended: 2, deleting: 1 },
    complete: true,
  });
});

test("overview preserves observed counts while marking incomplete inventory", () => {
  const input = {
    groups: [group("demo")],
    instances: [
      { resource: { metadata: { generation: 1 }, spec: {}, status: {} } },
    ],
  };
  const partial = summarizeCluster({
    ...input,
    instanceIssues: [{ message: "Group unavailable" }],
  });
  assert.equal(partial.groups.complete, true);
  assert.equal(partial.agents.complete, false);
  assert.equal(partial.agents.total, 1);
  assert.equal(partial.agents.states.unknown, 1);
  const missingGroups = summarizeCluster({
    ...input,
    groupIssues: [{ message: "Cluster unavailable" }],
  });
  assert.equal(missingGroups.groups.complete, false);
  assert.equal(missingGroups.agents.complete, false);
});

test("an empty complete inventory reports zero counts", () => {
  const summary = summarizeCluster({});
  assert.equal(summary.groups.total, 0);
  assert.equal(summary.groups.complete, true);
  assert.equal(summary.agents.total, 0);
  assert.equal(summary.agents.complete, true);
  assert.equal(
    Object.values(summary.agents.states).reduce((sum, count) => sum + count, 0),
    0,
  );
});
