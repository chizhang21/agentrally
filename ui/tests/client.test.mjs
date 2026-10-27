import { test } from "node:test";
import assert from "node:assert/strict";
import { AgentRallyClient, APIError } from "../static/client.js";
import { definitionSpec } from "../static/agent-form.js";

test("native writes use CSRF and resourceVersion and are never replayed", async () => {
  let calls = 0;
  const client = new AgentRallyClient(async (path, options) => {
    calls++;
    assert.equal(path, "/v1/clusters/east/agent-groups/demo/instances/agent");
    assert.equal(options.headers["X-CSRF-Token"], "csrf");
    assert.equal(options.headers["Idempotency-Key"], undefined);
    assert.deepEqual(JSON.parse(options.body), {
      resourceVersion: "8",
      spec: { operatingMode: "Suspended" },
    });
    throw new Error("response lost");
  });
  client.csrfToken = "csrf";
  await assert.rejects(
    client.request(client.instancePath("east", "demo", "agent"), {
      method: "PUT",
      body: { resourceVersion: "8", spec: { operatingMode: "Suspended" } },
    }),
    /response lost/,
  );
  assert.equal(calls, 1);
});

test("native defaults leave security to the Operator and require complete references", () => {
  const spec = definitionSpec({ image: "agent:v1" }, "demo");
  assert.equal(spec.operatingMode, undefined);
  assert.equal(spec.template, "generic");
  assert.equal(spec.container.runtimeClassName, undefined);
  assert.equal(spec.security, undefined);
  assert.throws(
    () => definitionSpec({ image: "agent:v1", model: "partial" }, "demo"),
    /requires/,
  );
  assert.throws(() => definitionSpec({}, "demo"), /image/);
  assert.throws(
    () => definitionSpec({ image: "agent:v1", container: "[]" }, "demo"),
    /object/,
  );
});

test("external SandboxTemplates use only templateRef and keep template configuration external", () => {
  const spec = definitionSpec(
    { template: "external", templateRef: "custom", agentContainer: "worker" },
    "demo",
  );
  assert.deepEqual(spec.templateRef, { name: "custom" });
  assert.equal(spec.agentContainer, "worker");
  assert.equal(spec.container, undefined);
  assert.equal(spec.template, undefined);
  assert.throws(
    () => definitionSpec({ template: "external" }, "demo"),
    /SandboxTemplate/,
  );
  assert.throws(
    () =>
      definitionSpec(
        {
          template: "external",
          templateRef: "custom",
          environment: [{ name: "TOKEN", value: "value" }],
        },
        "demo",
      ),
    /SandboxTemplate/,
  );
});

test("native error codes and bound fetch receiver are retained", async () => {
  const previous = globalThis.fetch;
  globalThis.fetch = function () {
    assert.equal(this, globalThis);
    return Promise.resolve(
      new Response(
        JSON.stringify({
          error: { code: "CONFLICT", message: "Resource changed" },
        }),
        { status: 409 },
      ),
    );
  };
  try {
    await assert.rejects(
      new AgentRallyClient().request("/v1/clusters"),
      (error) =>
        error instanceof APIError &&
        error.status === 409 &&
        error.code === "CONFLICT",
    );
  } finally {
    globalThis.fetch = previous;
  }
});
