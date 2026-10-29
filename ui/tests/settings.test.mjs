import { test } from "node:test";
import assert from "node:assert/strict";
import {
  definitionSpec,
  definitionValues,
  groupSpec,
  groupValues,
} from "../static/agent-form.js";

const original = () => ({
  agentGroupRef: { name: "team" },
  template: "generic",
  container: {
    image: "example/agent:v1",
    command: ["agent", "serve"],
    args: ["--message", "value with spaces", ""],
    resources: {
      requests: { cpu: "250m", memory: "256Mi", "example.com/device": "1" },
      limits: { memory: "1Gi" },
    },
    ports: [{ containerPort: 8080, name: "http", hostPort: 18080 }],
    readinessProbe: {
      httpGet: { path: "/ready", port: 8080 },
      initialDelaySeconds: 10,
    },
    imagePullSecrets: [{ name: "registry" }],
    envFrom: [{ configMapRef: { name: "config" } }],
    env: [
      {
        name: "FIELD",
        valueFrom: { fieldRef: { fieldPath: "metadata.name" } },
      },
      {
        name: "TOKEN",
        valueFrom: {
          secretKeyRef: { name: "credentials", key: "token", optional: false },
        },
      },
    ],
  },
  workspace: {
    volumeClaimTemplate: {
      accessModes: ["ReadWriteOnce"],
      storageClassName: "block",
      resources: { requests: { storage: "10Gi" }, limits: { storage: "20Gi" } },
      dataSource: {
        apiGroup: "snapshot.storage.k8s.io",
        kind: "VolumeSnapshot",
        name: "seed",
      },
    },
    mountPath: "/work",
  },
  modelProvider: {
    baseURL: "https://provider.example/v1",
    model: "model",
    apiKeySecretRef: { name: "provider", key: "key", optional: true },
  },
  security: { profile: "Restricted", runAsUser: 1000 },
});

test("saving an unchanged structured Agent form preserves the exact original spec", () => {
  const spec = original();
  const before = structuredClone(spec);
  assert.deepEqual(
    definitionSpec(definitionValues(spec), "team", spec),
    before,
  );
  assert.deepEqual(spec, before);
});

test("structured edits change owned fields and preserve probes, credentials, resource extensions and identity", () => {
  const spec = original();
  const form = {
    ...definitionValues(spec),
    image: "example/agent:v2",
    requestCPU: "500m",
    requestMemory: "",
    args: ["--message", "a b", ""],
    ports: [{ ...spec.container.ports[0], containerPort: "9090" }],
  };
  const updated = definitionSpec(form, "team", spec);
  assert.equal(updated.container.image, "example/agent:v2");
  assert.equal(updated.container.resources.requests.cpu, "500m");
  assert.equal(updated.container.resources.requests.memory, undefined);
  assert.equal(updated.container.resources.requests["example.com/device"], "1");
  assert.deepEqual(
    updated.container.readinessProbe,
    spec.container.readinessProbe,
  );
  assert.deepEqual(
    updated.container.imagePullSecrets,
    spec.container.imagePullSecrets,
  );
  assert.deepEqual(updated.container.env, spec.container.env);
  assert.deepEqual(updated.container.envFrom, spec.container.envFrom);
  assert.deepEqual(updated.container.args, ["--message", "a b", ""]);
  assert.equal(updated.container.ports[0].hostPort, 18080);
  assert.equal(updated.container.ports[0].containerPort, 9090);
  for (const key of ["security", "agentGroupRef", "workspace", "modelProvider"])
    assert.deepEqual(updated[key], spec[key]);
  assert.equal(spec.container.image, "example/agent:v1");
});

test("workspace and model provider removal are explicit and selective", () => {
  const spec = original();
  const updated = definitionSpec(
    { ...definitionValues(spec), workspaceEnabled: "", modelEnabled: "" },
    "team",
    spec,
  );
  assert.equal(updated.workspace, undefined);
  assert.equal(updated.modelProvider, undefined);
  assert.deepEqual(updated.container, spec.container);
  const changed = definitionSpec(
    { ...definitionValues(spec), secretKey: "another" },
    "team",
    spec,
  );
  assert.equal(changed.modelProvider.apiKeySecretRef.key, "another");
  assert.equal(changed.modelProvider.apiKeySecretRef.optional, true);
});

test("workspace config provisions a private PVC without an existing volume", () => {
  const spec = definitionSpec(
    {
      template: "generic",
      image: "example/agent:v1",
      workspaceEnabled: "on",
      workspaceSize: "10Gi",
      workspaceStorageClass: "block",
      workspaceAccessModes: "ReadWriteOnce",
      mountPath: "/workspace",
    },
    "team",
  );
  assert.deepEqual(spec.workspace, {
    volumeClaimTemplate: {
      resources: { requests: { storage: "10Gi" } },
      storageClassName: "block",
      accessModes: ["ReadWriteOnce"],
    },
    mountPath: "/workspace",
    readOnly: false,
  });
  assert.equal(spec.workspace.claimName, undefined);
});

test("private workspace edits preserve unexposed PVC fields and quantities", () => {
  const spec = original();
  const updated = definitionSpec(
    {
      ...definitionValues(spec),
      workspaceSize: "2k",
      workspaceStorageClass: "",
      mountPath: "/data",
    },
    "team",
    spec,
  );
  assert.equal(
    updated.workspace.volumeClaimTemplate.resources.requests.storage,
    "2k",
  );
  assert.equal(
    updated.workspace.volumeClaimTemplate.storageClassName,
    undefined,
  );
  assert.deepEqual(
    updated.workspace.volumeClaimTemplate.dataSource,
    spec.workspace.volumeClaimTemplate.dataSource,
  );
  assert.deepEqual(
    updated.workspace.volumeClaimTemplate.resources.limits,
    spec.workspace.volumeClaimTemplate.resources.limits,
  );
  assert.deepEqual(
    updated.workspace.volumeClaimTemplate.accessModes,
    spec.workspace.volumeClaimTemplate.accessModes,
  );
  assert.equal(updated.workspace.mountPath, "/data");
  assert.equal(spec.workspace.mountPath, "/work");
  for (const mountPath of ["/", "relative", "/data/../other", "/data//other"]) {
    assert.throws(() =>
      definitionSpec({ ...definitionValues(spec), mountPath }, "team", spec),
    );
  }
  assert.throws(() =>
    definitionSpec(
      { ...definitionValues(spec), workspaceSize: "0Gi" },
      "team",
      spec,
    ),
  );
});

test("editing an external template preserves runtime ownership and immutable pool references", () => {
  const spec = {
    agentGroupRef: { name: "team" },
    templateRef: { name: "custom" },
    agentContainer: "worker",
  };
  assert.deepEqual(definitionSpec(definitionValues(spec), "team", spec), spec);
  const changed = definitionSpec(
    { ...definitionValues(spec), templateRef: "other" },
    "team",
    spec,
  );
  assert.deepEqual(changed.templateRef, { name: "other" });
  assert.equal(changed.container, undefined);
  assert.throws(
    () =>
      definitionSpec(
        { ...definitionValues(spec), template: "generic" },
        "team",
        spec,
      ),
    /template source/,
  );
  assert.throws(
    () => definitionSpec(definitionValues(spec), "other-team", spec),
    /Agent Group/,
  );
});

test("invalid quantities, port numbers and provider settings fail before an update is submitted", () => {
  const spec = original();
  for (const value of ["-1", "NaN", "abc", "1 Gi"])
    assert.throws(
      () => definitionSpec({ requestCPU: value }, "team", spec),
      /quantity/,
    );
  assert.throws(
    () => definitionSpec({ ports: [{ containerPort: 0 }] }, "team", spec),
    /Ports/,
  );
  assert.throws(
    () =>
      definitionSpec(
        {
          ports: [
            { containerPort: 8000, name: "same" },
            { containerPort: 9000, name: "same" },
          ],
        },
        "team",
        spec,
      ),
    /Port names/,
  );
  assert.throws(
    () => definitionSpec({ secretKey: "" }, "team", spec),
    /Secret and key/,
  );
  assert.throws(
    () => definitionSpec({ baseURL: "file:///secret" }, "team", spec),
    /HTTP/,
  );
  assert.throws(
    () => definitionSpec({ mountPath: "relative" }, "team", spec),
    /mount path/,
  );
});

test("group form edits preserve namespace presence, custom quotas, network policy and newer policy fields", () => {
  const spec = {
    quota: {
      hard: {
        "count/agentinstances.arally.io": "20",
        "requests.cpu": "2",
        "example.com/device": "1",
      },
      scopes: ["NotTerminating"],
    },
    networkPolicy: { podSelector: {}, policyTypes: ["Ingress"], ingress: [] },
    limitRange: { limits: [{ type: "Container", default: { cpu: "1" } }] },
    allocationPaused: true,
  };
  assert.deepEqual(groupSpec(groupValues(spec), spec), spec);
  const edited = groupSpec(
    {
      ...groupValues(spec),
      quotaAgents: "0",
      quotaRequestCPU: "",
      podSecurity: "Baseline",
      namespace: "must-not-be-added",
    },
    spec,
  );
  assert.equal(edited.quota.hard["count/agentinstances.arally.io"], "0");
  assert.equal(edited.quota.hard["requests.cpu"], undefined);
  assert.equal(edited.quota.hard["example.com/device"], "1");
  assert.deepEqual(edited.quota.scopes, spec.quota.scopes);
  assert.deepEqual(edited.networkPolicy, spec.networkPolicy);
  assert.deepEqual(edited.limitRange, spec.limitRange);
  assert.equal(edited.allocationPaused, true);
  assert.equal(edited.namespace, undefined);
  assert.throws(() => groupSpec({ quotaAgents: "1.5" }, spec), /whole numbers/);
});

test("HTTP defaults can be configured or disabled while preserving other defaults", () => {
  const spec = {
    namespace: "agentrally-team",
    interactionDefaults: {
      httpRoute: {
        domain: "old.example",
        gatewayRef: {
          name: "gateway",
          namespace: "ingress",
          sectionName: "https",
        },
      },
    },
  };
  assert.deepEqual(groupSpec(groupValues(spec), spec), spec);
  const edited = groupSpec(
    { ...groupValues(spec), domain: "new.example" },
    spec,
  );
  assert.equal(edited.interactionDefaults.httpRoute.domain, "new.example");
  assert.deepEqual(
    edited.interactionDefaults.httpRoute.gatewayRef,
    spec.interactionDefaults.httpRoute.gatewayRef,
  );
  assert.equal(
    groupSpec({ ...groupValues(spec), httpEnabled: "" }, spec)
      .interactionDefaults,
    undefined,
  );
  assert.equal(edited.namespace, "agentrally-team");
  assert.throws(
    () => groupSpec({ httpEnabled: "on", gatewayNamespace: "ingress" }, {}),
    /Gateway name/,
  );
});

test("prewarming requires a probe and stateless storage while preserving probe tuning", () => {
  assert.throws(
    () =>
      definitionSpec(
        { image: "example/agent:v1", prewarmReplicas: "2" },
        "team",
      ),
    /readiness check/,
  );
  const spec = definitionSpec(
    {
      image: "example/agent:v1",
      probeKind: "http",
      probePort: "8080",
      probePath: "/ready",
      prewarmReplicas: "2",
    },
    "team",
  );
  assert.deepEqual(spec.prewarming, { replicas: 2 });
  assert.throws(
    () =>
      definitionSpec(
        { ...definitionValues(spec), probeKind: "none" },
        "team",
        spec,
      ),
    /readiness check/,
  );
  assert.deepEqual(spec.container.readinessProbe.httpGet, {
    port: 8080,
    path: "/ready",
  });
  spec.container.readinessProbe.periodSeconds = 17;
  const edited = definitionSpec(
    { ...definitionValues(spec), probePath: "/health" },
    "team",
    spec,
  );
  assert.equal(edited.container.readinessProbe.periodSeconds, 17);
  assert.equal(edited.container.readinessProbe.httpGet.path, "/health");
  const group = groupSpec({ prewarmReplicas: "2", prewarmBudget: "3" }, {});
  assert.deepEqual(group.prewarming, { replicas: 2, maxTotalReplicas: 3 });
});

test("optional disabled prewarming is not presented as a resource failure", async () => {
  const { resourceSummary, prewarmingSummary } = await import(
    "../static/presentation.js"
  );
  const resource = {
    metadata: { generation: 2 },
    spec: {},
    status: {
      conditions: [
        { type: "Ready", status: "True", observedGeneration: 2 },
        {
          type: "Prepared",
          status: "False",
          reason: "PrewarmingDisabled",
          observedGeneration: 2,
        },
      ],
      prewarming: {
        observedGeneration: 1,
        desiredReplicas: 7,
        readyReplicas: 7,
      },
    },
  };
  assert.doesNotMatch(resourceSummary(resource), /PrewarmingDisabled/);
  resource.spec.prewarming = { replicas: 2 };
  assert.match(resourceSummary(resource), /PrewarmingDisabled/);
  assert.doesNotMatch(prewarmingSummary(resource), />7</);
});
