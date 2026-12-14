import { test } from "node:test";
import assert from "node:assert/strict";
import {
  instanceSpec,
  instanceValues,
  instanceState,
  upgradeSpec,
} from "../static/agent-form.js";
const original = () => ({
  agentGroupRef: { name: "team" },
  definitionRef: { name: "worker" },
  operatingMode: "Suspended",
  revision: "a".repeat(64),
  restartToken: "retain",
  lifecycle: { shutdownPolicy: "Retain" },
  provisioning: { warmPoolRef: { name: "pool" } },
  interaction: { type: "HTTPRoute", port: 8080 },
  workspace: {
    existingClaimRef: { name: "retained" },
    exclusive: true,
    mountPath: "/workspace",
    readOnly: false,
  },
});
test("instances reference definitions and configuration edits never change operating intent", () => {
  const source = original();
  assert.deepEqual(
    instanceSpec(instanceValues(source), "team", source),
    source,
  );
  const updated = instanceSpec(
    {
      ...instanceValues(source),
      revision: "b".repeat(64),
      operatingMode: "Running",
    },
    "team",
    source,
  );
  assert.equal(updated.operatingMode, "Suspended");
  for (const key of [
    "lifecycle",
    "provisioning",
    "interaction",
    "restartToken",
    "workspace",
  ])
    assert.deepEqual(updated[key], source[key]);
  const created = instanceSpec({ definitionName: "worker" }, "team");
  assert.equal(created.definitionRef.name, "worker");
  assert.equal(created.operatingMode, "Running");
  assert.equal(created.workspace, undefined);
  assert.equal(created.container, undefined);
  assert.equal(created.runtime, undefined);
  assert.equal(
    instanceSpec({ definitionName: "worker", createOnly: "on" }, "team")
      .operatingMode,
    "Suspended",
  );
  assert.throws(
    () => instanceSpec({ definitionName: "" }, "team"),
    /Agent template/,
  );
});
test("private overrides preserve native PVC fields and external references have a separate source", () => {
  const source = {
    agentGroupRef: { name: "team" },
    definitionRef: { name: "worker" },
    workspace: {
      mountPath: "/work",
      volumeClaimTemplate: {
        accessModes: ["ReadWriteOnce"],
        resources: {
          requests: { storage: "10Gi" },
          limits: { storage: "20Gi" },
        },
        dataSourceRef: {
          apiGroup: "snapshot.storage.k8s.io",
          kind: "VolumeSnapshot",
          name: "seed",
        },
      },
    },
  };
  assert.deepEqual(
    instanceSpec(instanceValues(source), "team", source),
    source,
  );
  const changed = instanceSpec(
    { ...instanceValues(source), workspaceSize: "15Gi" },
    "team",
    source,
  );
  assert.equal(
    changed.workspace.volumeClaimTemplate.resources.requests.storage,
    "15Gi",
  );
  assert.deepEqual(
    changed.workspace.volumeClaimTemplate.dataSourceRef,
    source.workspace.volumeClaimTemplate.dataSourceRef,
  );
  const external = instanceSpec(
    {
      ...instanceValues(source),
      workspaceSource: "existing",
      existingClaimName: "retained",
    },
    "team",
    source,
  );
  assert.deepEqual(external.workspace.existingClaimRef, { name: "retained" });
  assert.equal(external.workspace.volumeClaimTemplate, undefined);
  external.workspace.exclusive = true;
  const privateWorkspace = instanceSpec(
    {
      ...instanceValues(external),
      workspaceSource: "private",
      workspaceSize: "10Gi",
    },
    "team",
    external,
  ).workspace;
  assert.equal(privateWorkspace.existingClaimRef, undefined);
  assert.equal(privateWorkspace.exclusive, undefined);
  assert.equal(
    privateWorkspace.volumeClaimTemplate.resources.requests.storage,
    "10Gi",
  );
  assert.equal(external.workspace.exclusive, true);
  assert.equal(
    instanceSpec(
      { ...instanceValues(external), workspaceSource: "inherit" },
      "team",
      external,
    ).workspace,
    undefined,
  );
});
test("unallocated suspended instances are not reported as previously paused executions", () => {
  const instance = {
    metadata: { generation: 2 },
    spec: { operatingMode: "Suspended" },
    status: {
      conditions: [
        { type: "Suspended", status: "True", observedGeneration: 2 },
      ],
    },
  };
  assert.equal(instanceState(instance), "Not started");
  instance.status.sandboxName = "sandbox";
  instance.status.conditions = [];
  assert.equal(instanceState(instance), "Suspending");
  instance.status.conditions = [
    { type: "Suspended", status: "True", observedGeneration: 2 },
  ];
  assert.equal(instanceState(instance), "Suspended");
  instance.spec.operatingMode = "Running";
  instance.metadata.generation++;
  instance.status.timings = { suspendedAt: "2026-10-23T00:00:00Z" };
  assert.equal(instanceState(instance), "Resuming");
  instance.status.conditions.push({
    type: "Ready",
    status: "True",
    observedGeneration: 3,
  });
  assert.equal(instanceState(instance), "Running");
});

test("legacy retained workspaces are preserved but cannot be requested on new Agents", () => {
  const created = {
    agentGroupRef: { name: "team" },
    definitionRef: { name: "worker" },
    workspace: { persistence: { retentionSeconds: 86400 } },
  };
  assert.throws(
    () =>
      instanceSpec(
        { definitionName: "worker", workspaceSource: "persistent" },
        "team",
      ),
    /existing PVC/,
  );
  assert.deepEqual(
    instanceSpec(instanceValues(created), "team", created),
    created,
  );
  for (const change of [
    { workspaceSource: "inherit" },
    { workspaceSource: "existing", existingClaimName: "other" },
    { mountPath: "/other" },
    { retentionSeconds: "0" },
    { revision: "b".repeat(64) },
  ]) {
    assert.throws(
      () =>
        instanceSpec(
          { ...instanceValues(created), ...change },
          "team",
          created,
        ),
      /immutable/,
    );
  }
  assert.throws(
    () =>
      instanceSpec(
        { definitionName: "worker", workspaceSource: "persistent" },
        "team",
        { agentGroupRef: { name: "team" }, definitionRef: { name: "worker" } },
      ),
    /existing PVC/,
  );
  assert.throws(
    () => upgradeSpec({ spec: created }, "b".repeat(64)),
    /upgrades are unavailable/,
  );
  const plain = {
    spec: {
      agentGroupRef: { name: "team" },
      definitionRef: { name: "worker" },
      operatingMode: "Suspended",
    },
  };
  const upgraded = upgradeSpec(plain, "b".repeat(64));
  assert.equal(upgraded.revision, "b".repeat(64));
  assert.ok(upgraded.restartToken);
  assert.equal(upgraded.operatingMode, "Suspended");
  assert.equal(plain.spec.revision, undefined);
});
