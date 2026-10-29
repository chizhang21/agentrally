import { test } from "node:test";
import assert from "node:assert/strict";
import { instanceStorage, renderInstanceStorage } from "../static/storage.js";

const workspace = {
  mountPath: "/data",
  volumeClaimTemplate: {
    resources: { requests: { storage: "5Gi" } },
    accessModes: ["ReadWriteOnce"],
  },
};
const definition = {
  metadata: { name: "worker", uid: "definition-1", generation: 1 },
  spec: { workspace },
  status: {
    currentRevision: "revision-1",
    conditions: [{ type: "Ready", status: "True", observedGeneration: 1 }],
  },
};
const instance = (spec = {}, status = {}) => ({
  metadata: { namespace: "team" },
  spec: { definitionRef: { name: "worker" }, ...spec },
  status,
});

test("published defaults resolve storage without claiming allocation or mounting", () => {
  const view = instanceStorage(instance(), definition);
  assert.equal(view.kind, "private");
  assert.equal(view.source, "definition");
  assert.equal(view.workspace.mountPath, "/data");
  assert.equal(view.claimName, undefined);
  assert.equal(view.reported, false);
  assert.match(renderInstanceStorage(instance(), definition), /Not allocated/);
  assert.match(renderInstanceStorage(instance(), definition), /5Gi/);
  assert.equal(
    instanceStorage(instance(), { ...definition, spec: {} }).kind,
    "none",
  );
  assert.equal(
    instanceStorage(instance(), {
      ...definition,
      spec: { templateRef: { name: "custom" } },
    }).kind,
    "template",
  );
});

test("Operator workspace observations resolve reported PVCs", () => {
  for (const key of ["agentrally-workspace"]) {
    const view = instanceStorage(
      instance({}, { volumeClaims: { [key]: "actual-pvc" } }),
      definition,
    );
    assert.equal(view.claimName, "actual-pvc");
    assert.equal(view.reported, true);
  }
});

test("external PVC identity remains visible after execution cleanup and before allocation", () => {
  const spec = {
    workspace: {
      existingClaimRef: { name: "selected" },
      mountPath: "/home/agent",
      readOnly: true,
    },
  };
  const pending = instanceStorage(instance(spec), definition);
  assert.equal(pending.kind, "existing");
  assert.equal(pending.claimName, "selected");
  assert.equal(pending.reported, false);
  const retained = instanceStorage(
    instance(spec, { workspace: { claimName: "pinned", uid: "pvc-uid" } }),
    definition,
  );
  assert.equal(retained.claimName, "pinned");
  assert.equal(retained.reported, true);
});

test("unavailable revisions and replaced definitions never display latest defaults as accepted storage", () => {
  const accepted = {
    name: "worker",
    uid: "definition-1",
    revision: "old-revision",
  };
  assert.equal(
    instanceStorage(instance({}, { definition: accepted }), definition).kind,
    "unknown",
  );
  assert.equal(
    instanceStorage(instance({ revision: "old-revision" }), definition).kind,
    "unknown",
  );
  assert.equal(
    instanceStorage(
      instance(
        {},
        {
          definition: {
            ...accepted,
            revision: "revision-1",
            uid: "other-definition",
          },
        },
      ),
      definition,
    ).kind,
    "unknown",
  );
  assert.equal(
    instanceStorage(instance(), {
      ...definition,
      metadata: { ...definition.metadata, generation: 2 },
    }).kind,
    "unknown",
  );
  assert.equal(instanceStorage(instance(), undefined).kind, "unknown");
  assert.equal(
    instanceStorage(
      instance({ workspace }, { definition: accepted }),
      definition,
    ).source,
    "instance",
  );
});

test("PVC Bound is reported as storage state; missing observations stay unknown and native values are escaped", () => {
  const item = instance(
    { workspace: { ...workspace, mountPath: "/data/<img src=x>" } },
    { volumeClaims: { "agentrally-workspace": "pvc<script>" } },
  );
  const html = renderInstanceStorage(item, definition, {
    pvcs: [
      {
        name: "pvc<script>",
        spec: { storageClassName: "fast" },
        status: { phase: "Bound", capacity: { storage: "8Gi" } },
      },
    ],
  });
  assert.match(html, /Bound/);
  assert.match(html, /8Gi/);
  assert.match(html, /fast/);
  assert.ok(!html.includes("<img"));
  assert.ok(!html.includes("<script>"));
  assert.match(html, /&lt;img/);
  assert.match(
    renderInstanceStorage(item, definition, { pvcs: [] }),
    /Unknown/,
  );
  const other = renderInstanceStorage(
    instance({}, { volumeClaims: { cache: "cache-pvc" } }),
    { ...definition, spec: { templateRef: { name: "custom" } } },
  );
  assert.match(other, /cache-pvc/);
  assert.match(other, /SandboxTemplate/);
});

test("retained workspaces never promise execution-owned deletion or automatic recovery", () => {
  const item = instance({
    workspace: { ...workspace, persistence: { retentionSeconds: 0 } },
  });
  assert.equal(instanceStorage(item, definition).kind, "persistent");
  const rendered = renderInstanceStorage(item, definition);
  assert.match(rendered, /Workspace and data are retained/);
  assert.match(rendered, /no cleanup countdown is active/);
  assert.doesNotMatch(
    rendered,
    /Private PVC is deleted|Creates a new private PVC/,
  );
});
