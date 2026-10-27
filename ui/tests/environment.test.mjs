import { test } from "node:test";
import assert from "node:assert/strict";
import {
  definitionSpec,
  environmentRows,
  environmentVariables,
  applyEnvironment,
} from "../static/agent-form.js";

test("configuration-owned environment names stay protected across Operator versions", () => {
  for (const prefix of ["ARALLY", "AGENTRALLY"]) {
    for (const name of [`${prefix}_MODEL_NAME`, `${prefix}_WORKSPACE_PATH`]) {
      assert.throws(
        () =>
          applyEnvironment(
            { container: {}, modelProvider: { model: "model" }, workspace: {} },
            [{ name, source: "value", value: "override" }],
          ),
        /managed by their configuration/,
      );
    }
  }
});

test("ordinary settings and credentials serialize to distinct native env sources", () => {
  const env = environmentVariables([
    { name: "MODE", source: "value", value: "production" },
    { name: "EMPTY", source: "value", value: "" },
    {
      name: "API_TOKEN",
      source: "secret",
      secretName: "credentials",
      secretKey: "token",
      value: "must-not-leak",
    },
  ]);
  assert.deepEqual(env, [
    { name: "MODE", value: "production" },
    { name: "EMPTY", value: "" },
    {
      name: "API_TOKEN",
      valueFrom: { secretKeyRef: { name: "credentials", key: "token" } },
    },
  ]);
  assert.doesNotMatch(JSON.stringify(env), /must-not-leak/);
});

test("creation merges form variables into runtime and preserves advanced env", () => {
  const spec = definitionSpec(
    {
      image: "agent:v2",
      container: {
        image: "agent:v1",
        env: [
          { name: "MODE", value: "old" },
          {
            name: "POD",
            valueFrom: { fieldRef: { fieldPath: "metadata.name" } },
          },
        ],
        envFrom: [{ configMapRef: { name: "defaults" } }],
      },
      environment: [
        { name: "MODE", source: "value", value: "new" },
        {
          name: "TOKEN",
          source: "secret",
          secretName: "credentials",
          secretKey: "token",
        },
      ],
    },
    "demo",
  );
  assert.deepEqual(spec.container.envFrom, [
    { configMapRef: { name: "defaults" } },
  ]);
  const env = spec.container.env;
  assert.equal(env.length, 3);
  assert.deepEqual(env[0].valueFrom, {
    fieldRef: { fieldPath: "metadata.name" },
  });
  assert.equal(env[1].value, "new");
  assert.equal(env[2].valueFrom.secretKeyRef.key, "token");
  assert.deepEqual(
    environmentVariables([
      { name: "app.mode", value: "prod" },
      { name: "1MODE", value: "native" },
    ]),
    [
      { name: "app.mode", value: "prod" },
      { name: "1MODE", value: "native" },
    ],
  );
});

test("editing roundtrips native references, optional Secrets, envFrom and other runtime settings", () => {
  const spec = {
    template: "generic",
    container: {
      image: "agent",
      command: ["agent", "serve"],
      envFrom: [{ configMapRef: { name: "defaults" } }],
      env: [
        {
          name: "KEEP",
          valueFrom: { configMapKeyRef: { name: "config", key: "key" } },
        },
        {
          name: "SECRET",
          valueFrom: {
            secretKeyRef: {
              name: "credentials",
              key: "token",
              optional: false,
            },
          },
        },
        { name: "REMOVE", value: "old" },
      ],
    },
  };
  const copy = structuredClone(spec);
  const rows = environmentRows(copy).filter((row) => row.name !== "REMOVE");
  applyEnvironment(copy, rows);
  const container = copy.container;
  assert.deepEqual(container.env, spec.container.env.slice(0, 2));
  assert.deepEqual(container.envFrom, [{ configMapRef: { name: "defaults" } }]);
  assert.deepEqual(copy.container.command, ["agent", "serve"]);
  assert.equal(copy.template, "generic");
  applyEnvironment(copy, []);
  assert.equal(container.env, undefined);
  assert.equal(spec.container.env.length, 3);
  assert.throws(
    () => applyEnvironment({ templateRef: { name: "external" } }, []),
    /SandboxTemplate/,
  );
});

test("invalid names, duplicate variables and incomplete Secret references fail before submission", () => {
  for (const name of ["", "BAD\nNAME", "变量", "BAD=VALUE"]) {
    assert.throws(
      () => environmentVariables([{ name, source: "value" }]),
      /names must be/,
    );
  }
  assert.throws(
    () => environmentVariables([{ name: "A" }, { name: "A" }]),
    /unique/,
  );
  assert.throws(
    () =>
      environmentVariables([
        { name: "TOKEN", source: "secret", secretName: "credentials" },
      ]),
    /Select a Secret and key/,
  );
  assert.throws(
    () =>
      definitionSpec(
        {
          image: "agent",
          model: "model",
          baseURL: "https://provider",
          secretName: "credentials",
          secretKey: "key",
          environment: [
            { name: "OPENAI_API_KEY", source: "value", value: "wrong" },
          ],
        },
        "demo",
      ),
    /managed by/,
  );
});

test("switching to a Secret discards the plain value and selects only inventory keys", async () => {
  const { EnvironmentEditor } = await import("../static/env-editor.js");
  const listeners = {};
  const host = {
    innerHTML: "",
    addEventListener(type, handler) {
      listeners[type] = handler;
    },
  };
  const editor = new EnvironmentEditor(host, [
    { name: "credentials", keys: ["token", "password"] },
  ]);
  listeners.click({
    target: { closest: () => ({ dataset: { envAction: "add" } }) },
  });
  const input = (field, value) =>
    listeners.input({
      target: { dataset: { envField: field, index: "0" }, value },
    });
  input("name", "TOKEN");
  input("value", "discard-me");
  input("source", "secret");
  input("secretName", "credentials");
  assert.equal(editor.rows[0].value, undefined);
  assert.equal(editor.rows[0].secretKey, "token");
  assert.doesNotMatch(host.innerHTML, /discard-me/);
  assert.deepEqual(environmentVariables(editor.rows), [
    {
      name: "TOKEN",
      valueFrom: { secretKeyRef: { name: "credentials", key: "token" } },
    },
  ]);
  listeners.click({
    target: {
      closest: () => ({ dataset: { envAction: "remove", index: "0" } }),
    },
  });
  assert.deepEqual(editor.rows, []);
});
