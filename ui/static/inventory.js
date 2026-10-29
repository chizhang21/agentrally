import { conditionState } from "./agent-form.js";

// Aggregate only the group-scoped public API; backend membership checks still apply.
export async function loadGroups(api, clusters, signal) {
  const results = await Promise.all(
    clusters.map(async ({ id }) => {
      try {
        const response = await api.request(api.groupPath(id), { signal });
        return {
          items: response.items.map((view) => ({ ...view, clusterId: id })),
          issues: [],
        };
      } catch (error) {
        if (signal?.aborted || error.status === 401) throw error;
        return {
          items: [],
          issues: [{ clusterId: id, message: error.message }],
        };
      }
    }),
  );
  return {
    items: results.flatMap((result) => result.items),
    issues: results.flatMap((result) => result.issues),
  };
}

export async function loadInstances(
  api,
  groups,
  signal,
  resourceKind = "instances",
) {
  const results = await Promise.all(
    groups.map(async ({ resource, clusterId }) => {
      const groupName = resource.metadata.name;
      try {
        const response = await api.request(
          resourceKind === "definitions"
            ? api.definitionPath(clusterId, groupName)
            : api.instancePath(clusterId, groupName),
          { signal },
        );
        return {
          items: response.items.map((view) => ({ ...view, clusterId })),
          issues: [],
        };
      } catch (error) {
        if (signal?.aborted || error.status === 401) throw error;
        return {
          items: [],
          issues: [{ clusterId, groupName, message: error.message }],
        };
      }
    }),
  );
  return {
    items: results.flatMap((result) => result.items),
    issues: results.flatMap((result) => result.issues),
  };
}

export function summarizeCluster({
  groups = [],
  instances = [],
  groupIssues = [],
  instanceIssues = [],
}) {
  const states = {
    ready: 0,
    notReady: 0,
    unknown: 0,
    suspended: 0,
    deleting: 0,
  };
  for (const { resource } of instances) {
    if (resource.metadata.deletionTimestamp) states.deleting++;
    else if (conditionState(resource, "Suspended") === "True")
      states.suspended++;
    else {
      const ready = conditionState(resource);
      states[
        ready === "True" ? "ready" : ready === "False" ? "notReady" : "unknown"
      ]++;
    }
  }
  return {
    groups: {
      total: groups.length,
      ready: groups.filter(
        ({ resource }) =>
          !resource.metadata.deletionTimestamp &&
          conditionState(resource) === "True",
      ).length,
      complete: groupIssues.length === 0,
    },
    agents: {
      total: instances.length,
      states,
      complete: groupIssues.length === 0 && instanceIssues.length === 0,
    },
  };
}
