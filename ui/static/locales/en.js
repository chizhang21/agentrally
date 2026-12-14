// Current platform messages; preserve native resource data as supplied.
export default {
  Bound: "Bound",
  Pending: "Pending",
  Lost: "Lost",
  "Mount configuration": "Mount configuration",
  "PVC allocation": "PVC allocation",
  "Configuration revisions": "Configuration revisions",
  "Persistent storage": "Persistent storage",
  "Persistent storage default": "Persistent storage default",
  "Mount preview": "Mount preview",
  "Storage type": "Storage type",
  "Automatic private PVC": "Automatic private PVC",
  "Configuration source": "Configuration source",
  "Configuration unavailable": "Configuration unavailable",
  "No persistent workspace configured": "No persistent workspace configured",
  "Container mount path": "Container mount path",
  "Mount access": "Mount access",
  "Read and write": "Read and write",
  "Mount read only": "Mount read only",
  "Requested capacity": "Requested capacity",
  "Provisioned capacity": "Provisioned capacity",
  "PVC namespace": "PVC namespace",
  "PVC status": "PVC status",
  "PVC StorageClass": "PVC StorageClass",
  "PVC access mode": "PVC access mode",
  "Allocation observation": "Allocation observation",
  "PVC reference reported by Operator": "PVC reference reported by Operator",
  "No allocation reported": "No allocation reported",
  "Created on allocation": "Created on allocation",
  "Not allocated": "Not allocated",
  "Unable to read PVC details: {message}":
    "Unable to read PVC details: {message}",
  "The accepted or selected template revision is unavailable here. The latest template's storage settings may differ; its mount path is not shown.":
    "The accepted or selected template revision is unavailable here. The latest template's storage settings may differ; its mount path is not shown.",
  "Configure a private workspace in the Agent template, or select an existing PVC on the Agent. Files in the container filesystem may be lost when execution is replaced.":
    "Configure a private workspace in the Agent template, or select an existing PVC on the Agent. Files in the container filesystem may be lost when execution is replaced.",
  "Storage and mount paths are managed in the referenced SandboxTemplate. Reported PVC names do not identify their container mount paths.":
    "Storage and mount paths are managed in the referenced SandboxTemplate. Reported PVC names do not identify their container mount paths.",
  "Write files that must persist under {path}. Files elsewhere in the container are outside this workspace.":
    "Write files that must persist under {path}. Files elsewhere in the container are outside this workspace.",
  "Suspend / resume": "Suspend / resume",
  "Keeps the same PVC; lifetime and cleanup policies still apply.":
    "Keeps the same PVC; lifetime and cleanup policies still apply.",
  "Restart (replace execution)": "Restart (replace execution)",
  "Reuses the existing PVC and its data.":
    "Reuses the existing PVC and its data.",
  "Creates a new private PVC. Data in the previous execution's PVC is not carried over.":
    "Creates a new private PVC. Data in the previous execution's PVC is not carried over.",
  "Execution cleanup / Agent deletion": "Execution cleanup / Agent deletion",
  "Existing PVC is retained and remains externally managed.":
    "Existing PVC is retained and remains externally managed.",
  "Private PVC is deleted with its execution. Expiry cleanup follows the lifecycle policy.":
    "Private PVC is deleted with its execution. Expiry cleanup follows the lifecycle policy.",
  "Other template volumes": "Other template volumes",
  "Only the selected directory is persistent. Match the mount path to where your Agent saves its files.":
    "Only the selected directory is persistent. Match the mount path to where your Agent saves its files.",
  "Single-node read/write (ReadWriteOnce)":
    "Single-node read/write (ReadWriteOnce)",
  "Multi-node read/write (ReadWriteMany)":
    "Multi-node read/write (ReadWriteMany)",
  "Multi-node read only (ReadOnlyMany)": "Multi-node read only (ReadOnlyMany)",
  "Single-Pod read/write (ReadWriteOncePod)":
    "Single-Pod read/write (ReadWriteOncePod)",
  Status: "Status",
  Active: "Active",
  "Former member": "Former member",
  "The credential Secret changed; edit and save the tool source to bind it again":
    "The credential Secret changed; edit and save the tool source to bind it again",
  "Gateway configuration is syncing; retry shortly":
    "Gateway configuration is syncing; retry shortly",
  "Tool source unavailable or configuration is still syncing; retry the connection test":
    "Tool source unavailable or configuration is still syncing; retry the connection test",
  "Tool gateway connection unavailable": "Tool gateway connection unavailable",
  "Tool gateway metrics unavailable": "Tool gateway metrics unavailable",
  "The selected Secret key is unavailable":
    "The selected Secret key is unavailable",
  "Tool gateway": "Tool gateway",
  "Tool gateway is not enabled for this installation.":
    "Tool gateway is not enabled for this installation.",
  "MCP endpoint": "MCP endpoint",
  "Agents use a calling key. Your console login does not grant tool access.":
    "Agents use a calling key. Your console login does not grant tool access.",
  "Disable tool gateway": "Disable tool gateway",
  "Enable tool gateway": "Enable tool gateway",
  "Tool sources": "Tool sources",
  "MCP server URL": "MCP server URL",
  "Allowed tools": "Allowed tools",
  Authentication: "Authentication",
  "No tools allowed": "No tools allowed",
  "Test and select tools": "Test and select tools",
  "Add tool source": "Add tool source",
  "Edit tool source": "Edit tool source",
  "Remove tool source": "Remove tool source",
  "Gateway activity": "Gateway activity",
  "Tool call attempts": "Tool call attempts",
  "HTTP errors": "HTTP errors",
  "Average request duration": "Average request duration",
  "Current gateway process counters; these reset when the gateway restarts. HTTP errors do not include tool results marked as errors.":
    "Current gateway process counters; these reset when the gateway restarts. HTTP errors do not include tool results marked as errors.",
  "Calling keys": "Calling keys",
  Principal: "Principal",
  Expires: "Expires",
  Revoked: "Revoked",
  Revoke: "Revoke",
  "No calling keys issued.": "No calling keys issued.",
  "Issue calling key": "Issue calling key",
  "New tool requests will be denied. Running calls may finish.":
    "New tool requests will be denied. Running calls may finish.",
  "Only explicitly allowed tools can be discovered and called.":
    "Only explicitly allowed tools can be discovered and called.",
  "Remove {name} and deny subsequent calls to its tools?":
    "Remove {name} and deny subsequent calls to its tools?",
  "Allowed origins: {origins}": "Allowed origins: {origins}",
  "Bearer token": "Bearer token",
  "API key (X-API-Key)": "API key (X-API-Key)",
  "Save the source, then test the connection and select its tools. No tools are exposed automatically.":
    "Save the source, then test the connection and select its tools. No tools are exposed automatically.",
  "Not currently advertised by the source":
    "Not currently advertised by the source",
  "Select allowed tools": "Select allowed tools",
  "Connection succeeded. Select tools to expose to this AgentGroup.":
    "Connection succeeded. Select tools to expose to this Agent Group.",
  "No tools advertised by the source.": "No tools advertised by the source.",
  "Calling principal": "Calling principal",
  "Current account": "Current account",
  "Keys expire after 30 days unless you choose an earlier or later date, up to 366 days.":
    "Keys expire after 30 days unless you choose an earlier or later date, up to 366 days.",
  "Calling key created": "Calling key created",
  "Copy this key now. It will not be shown again.":
    "Copy this key now. It will not be shown again.",
  "Calling key": "Calling key",
  Done: "Done",
  "Revoke calling key": "Revoke calling key",
  "Subsequent requests using this key will be denied.":
    "Subsequent requests using this key will be denied.",
  "No tool sources configured.": "No tool sources configured.",
  "Latest published revision {revision}":
    "Latest published revision {revision}",
  "Accepted revision {revision}": "Accepted revision {revision}",
  "Selected revision {revision}": "Selected revision {revision}",
  "Edit reusable configuration in AgentDefinition. Restart replaces execution; external PVCs are retained and private workspaces may be replaced.":
    "Edit reusable configuration in Agent template. Restart replaces execution; external PVCs are retained and private workspaces may be replaced.",
  "External PVCs are retained across execution changes; private workspaces belong to the execution.":
    "External PVCs are retained across execution changes; private workspaces belong to the execution.",
  "Definition updates publish a new revision. Existing instances keep their accepted revision until explicit replacement.":
    "Definition updates publish a new revision. Existing instances keep their accepted revision until explicit replacement.",
  "An instance pins a published definition revision. Definition updates apply on explicit restart when no revision is selected.":
    "An instance pins a published definition revision. Definition updates apply on explicit restart when no revision is selected.",
  "Revision must be a published 64-character hash":
    "Revision must be a published 64-character hash",
  "Select a workspace source": "Select a workspace source",
  "Select an existing PVC": "Select an existing PVC",
  "Select an AgentDefinition": "Select an Agent template",
  "Existing PVC (retained)": "Existing PVC (retained)",
  "Private workspace": "Private workspace",
  "Use definition default": "Use definition default",
  "Workspace source": "Workspace source",
  Expired: "Expired",
  Resuming: "Resuming",
  Suspending: "Suspending",
  Starting: "Starting",
  "Not started": "Not started",
  Start: "Start",
  "Create without starting": "Create without starting",
  "Latest on allocation": "Latest on allocation",
  "Accepted revision": "Accepted revision",
  "Selected revision": "Selected revision",
  "Published revision (optional)": "Published revision (optional)",
  "Published revision": "Published revision",
  "Instance settings": "Instance settings",
  "Definition settings": "Definition settings",
  "Delete AgentDefinition": "Delete Agent template",
  "Edit AgentDefinition": "Edit Agent template",
  "Create AgentDefinition": "Create Agent template",
  AgentDefinitions: "Agent templates",
  AgentDefinition: "Agent template",
  "Add argument": "Add argument",
  "Add command": "Add command",
  "Add port": "Add port",
  "Agent settings": "Agent settings",
  Argument: "Argument",
  Arguments: "Arguments",
  "CPU limit": "CPU limit",
  "CPU request": "CPU request",
  "CPU: 250m or 1. Memory: 256Mi or 1Gi. Leave blank to use cluster defaults.":
    "CPU: 250m or 1. Memory: 256Mi or 1Gi. Leave blank to use cluster defaults.",
  Command: "Command",
  "Compute resources": "Compute resources",
  "ConfigMap reference: {name} / {key}": "ConfigMap reference: {name} / {key}",
  "Container port": "Container port",
  "Container resource: {resource}": "Container resource: {resource}",
  "Container settings": "Container settings",
  "Domain suffix": "Domain suffix",
  "Each row is one program or argument. Spaces are preserved; no shell parsing is applied.":
    "Each row is one program or argument. Spaces are preserved; no shell parsing is applied.",
  "Enable HTTPRoute defaults": "Enable HTTPRoute defaults",
  "Enable model provider": "Enable model provider",
  "Enter a Gateway name when setting its namespace or listener":
    "Enter a Gateway name when setting its namespace or listener",
  "Enter a program or argument in each row":
    "Enter a program or argument in each row",
  "Enter an HTTP or HTTPS provider URL": "Enter an HTTP or HTTPS provider URL",
  "Existing ingress and egress rules are preserved. Manage these rules through Kubernetes.":
    "Existing ingress and egress rules are preserved. Manage these rules through Kubernetes.",
  "Gateway listener": "Gateway listener",
  "Gateway name": "Gateway name",
  "Gateway namespace": "Gateway namespace",
  "Group settings": "Group settings",
  "HTTPRoute defaults": "HTTPRoute defaults",
  "Image pull policy": "Image pull policy",
  "Leave a limit blank to remove that limit. Other quota rules are preserved.":
    "Leave a limit blank to remove that limit. Other quota rules are preserved.",
  "Managed reference": "Managed reference",
  "Maximum workspace volumes": "Maximum workspace volumes",
  "Memory limit": "Memory limit",
  "Memory request": "Memory request",
  Model: "Model",
  "Model connection": "Model connection",
  "Model provider": "Model provider",
  "Network policy": "Network policy",
  "Network ports": "Network ports",
  "Pod field: {field}": "Pod field: {field}",
  "Port name": "Port name",
  "Port names must be unique lowercase names of up to 15 characters":
    "Port names must be unique lowercase names of up to 15 characters",
  "Ports must be whole numbers between 1 and 65535":
    "Ports must be whole numbers between 1 and 65535",
  Protocol: "Protocol",
  "Provider base URL": "Provider base URL",
  "Remove port": "Remove port",
  "Remove row": "Remove row",
  "Resource counts must be non-negative whole numbers":
    "Resource counts must be non-negative whole numbers",
  "Resource quotas": "Resource quotas",
  "Select a valid Pod security level": "Select a valid Pod security level",
  "Select a valid built-in template": "Select a valid built-in template",
  "Select a valid operating mode": "Select a valid operating mode",
  "Select a valid port protocol": "Select a valid port protocol",
  "Shared HTTP access": "Shared HTTP access",
  "Startup command": "Startup command",
  "Storage quota": "Storage quota",
  "The AgentGroup cannot be changed": "The Agent Group cannot be changed",
  "The mount path must start with /": "The mount path must start with /",
  "The template source cannot be changed while editing":
    "The template source cannot be changed while editing",
  "Total CPU limits": "Total CPU limits",
  "Total CPU requests": "Total CPU requests",
  "Total memory limits": "Total memory limits",
  "Total memory requests": "Total memory requests",
  "Unlisted Kubernetes settings are preserved when you save.":
    "Unlisted Kubernetes settings are preserved when you save.",
  "Use Restart after saving runtime changes to apply them to a new execution.":
    "Use Restart after saving runtime changes to apply them to a new execution.",
  "Use a non-negative quantity, such as 250m, 1, 256Mi or 1Gi":
    "Use a non-negative quantity, such as 250m, 1, 256Mi or 1Gi",
  "Use image default": "Use image default",
  Workspace: "Workspace",
  "Workspace mount": "Workspace mount",
  "Partial inventory": "Partial inventory",
  "{count} ready": "{count} ready",
  "Visible to your account": "Visible to your account",
  "Ready Agents": "Ready Agents",
  "Current readiness": "Current readiness",
  "Desired operating mode": "Desired operating mode",
  "Suspended and deleting Agents are counted separately. Other Agents use their current readiness.":
    "Suspended and deleting Agents are counted separately. Other Agents use their current readiness.",
  "No Agents to summarize yet.": "No Agents to summarize yet.",
  "Agent inventory is unavailable.": "Agent inventory is unavailable.",
  "Cluster connection": "Cluster connection",
  "Cluster ID": "Cluster ID",
  "Inventory coverage": "Inventory coverage",
  "Complete visible inventory": "Complete visible inventory",
  "Connection status reflects access to the cluster API.":
    "Connection status reflects access to the cluster API.",
  "View capabilities": "View capabilities",
  "Operating summary": "Operating summary",
  "Counts cover loaded resources; some resources could not be read.":
    "Counts cover loaded resources; some resources could not be read.",
  "View Agents": "View Agents",
  "Resource summary for this cluster. Counts include resources visible to your account.":
    "Resource summary for this cluster. Counts include resources visible to your account.",
  Agents: "Agents",
  Cluster: "Cluster",
  "Pod security": "Pod security",
  "AgentGroups you can access across configured clusters.":
    "Agent Groups you can access across configured clusters.",
  "Unable to load {scope}: {message}": "Unable to load {scope}: {message}",
  "Agent inventory is unavailable. Check the AgentGroup messages above.":
    "Agent inventory is unavailable. Check the Agent Group messages above.",
  "AgentGroup: {name}": "Agent Group: {name}",
  "Try a different Agent name, AgentGroup, image or template.":
    "Try a different Agent name, Agent Group, image or template.",
  "Search Agents or groups": "Search Agents or groups",
  "Close navigation": "Close navigation",
  "Image / template": "Image / template",
  "No matching AgentInstances": "No matching Agents",
  "Try a different instance name, image or template.":
    "Try a different instance name, image or template.",
  "Clear search": "Clear search",
  "Observed generation {observed} / current {current}":
    "Observed generation {observed} / current {current}",
  Namespace: "Namespace",
  AgentGroups: "Agent Groups",
  AgentGroup: "Agent Group",
  Actions: "Actions",
  "Add member": "Add member",
  Administrator: "Administrator",
  "After signing in with a temporary password, set your own password.":
    "After signing in with a temporary password, set your own password.",
  "Already have an account?": "Already have an account?",
  "Ask an administrator to create an account and add you to a AgentGroup.":
    "Ask an administrator to create an account and add you to an Agent Group.",
  "Back to console": "Back to console",
  "Back to sign in": "Back to sign in",
  Breadcrumbs: "Breadcrumbs",
  Cancel: "Cancel",
  Capabilities: "Capabilities",
  "Change password": "Change password",
  "Change role": "Change role",
  Close: "Close",
  Clusters: "Clusters",
  "Confirm new password": "Confirm new password",
  "Confirm password": "Confirm password",
  Connection: "Connection",
  "Console information": "Console information",
  "Create AgentGroup": "Create Agent Group",
  "Create account": "Create account",
  "Create an account to manage your own Agents.":
    "Create an account to manage your own Agents.",
  "Create user": "Create user",
  "Current password": "Current password",
  Delete: "Delete",
  "Delete AgentGroup": "Delete Agent Group",
  Deleting: "Deleting",
  "Detail sections": "Detail sections",
  Details: "Details",
  Disable: "Disable",
  Disabled: "Disabled",
  "Eligible nodes": "Eligible nodes",
  Enable: "Enable",
  Enabled: "Enabled",
  Image: "Image",
  Language: "Language",
  "Main navigation": "Main navigation",
  "Manage your Agents, configuration and workspaces.":
    "Manage your Agents, configuration and workspaces.",
  Management: "Management",
  Member: "Member",
  Members: "Members",
  "Mount path": "Mount path",
  Name: "Name",
  "Need an account?": "Need an account?",
  "Need an account? Contact an administrator.":
    "Need an account? Contact an administrator.",
  "New password": "New password",
  "New passwords do not match": "New passwords do not match",
  "No resources yet": "No resources yet",
  "Not ready": "Not ready",
  Online: "Online",
  Overview: "Overview",
  Owner: "Owner",
  "Page not found": "Page not found",
  Password: "Password",
  "Passwords do not match": "Passwords do not match",
  "Platform management": "Platform management",
  "Platform role": "Platform role",
  Ready: "Ready",
  Reason: "Reason",
  "Registration is closed": "Registration is closed",
  Remove: "Remove",
  "Remove member": "Remove member",
  "Request failed ({status})": "Request failed ({status})",
  "Reset password": "Reset password",
  "Resource not found": "Resource not found",
  "Resources appear here after creation.":
    "Resources appear here after creation.",
  Role: "Role",
  Running: "Running",
  "Save and sign in again": "Save and sign in again",
  "Saving revokes all login sessions. Sign in again with the new password.":
    "Saving revokes all login sessions. Sign in again with the new password.",
  Scope: "Scope",
  Search: "Search",
  "Search Agent names or images": "Search Agent names or images",
  "Search Agents": "Search Agents",
  Secrets: "Secrets",
  "Sign in": "Sign in",
  "Sign in to the console": "Sign in to the console",
  "Sign out": "Sign out",
  "Skip to content": "Skip to content",
  "Standard user": "Standard user",
  Submit: "Submit",
  Suspended: "Suspended",
  "Temporary password": "Temporary password",
  "Toggle navigation": "Toggle navigation",
  Type: "Type",
  Unavailable: "Unavailable",
  Unknown: "Unknown",
  "Use 12–72 bytes and a password different from the current one.":
    "Use 12–72 bytes and a password different from the current one.",
  "Use lowercase letters, digits, underscores or hyphens for usernames. Passwords must be 12–72 bytes.":
    "Use lowercase letters, digits, underscores or hyphens for usernames. Passwords must be 12–72 bytes.",
  "User management": "User management",
  "User not found": "User not found",
  Username: "Username",
  "Work navigation": "Work navigation",
  "· Management console": "· Management console",
  "Invalid username, password or expired session":
    "Invalid username, password or expired session",
  "Authentication is not configured": "Authentication is not configured",
  "Platform administrator required": "Platform administrator required",
  "Retry authentication later": "Retry authentication later",
  "Registration is disabled; ask an administrator to create your account":
    "Registration is disabled; ask an administrator to create your account",
  "username and password required": "username and password required",
  "Register this user first": "Register this user first",
  "role must be Owner or Member": "role must be Owner or Member",
  Preferences: "Preferences",
  "Account menu": "Account menu",
  "All clusters": "All clusters",
  AgentInstances: "Agents",
  "Create AgentInstance": "Create Agent",
  "Configured clusters": "Configured clusters",
  "Select a cluster to manage its AgentGroups and AgentInstances.":
    "Select a cluster to manage its Agent Groups and Agents.",
  "Ask an administrator to configure cluster connections.":
    "Ask an administrator to configure cluster connections.",
  Message: "Message",
  Condition: "Condition",
  "Operating mode": "Operating mode",
  RuntimeClass: "RuntimeClass",
  Events: "Events",
  "Discovery events": "Discovery events",
  Normal: "Normal",
  Warning: "Warning",
  Source: "Source",
  "Time unavailable": "Time unavailable",
  "No discovery events": "No discovery events",
  "Discovery updates appear here when the cluster publishes conditions.":
    "Discovery updates appear here when the cluster publishes conditions.",
  "Latest transition for each discovery condition. This is a current snapshot, not a complete event history.":
    "Latest transition for each discovery condition. This is a current snapshot, not a complete event history.",
  "Recent discovery status changes reported by the cluster.":
    "Recent discovery status changes reported by the cluster.",
  RuntimeClasses: "RuntimeClasses",
  Family: "Family",
  StorageClasses: "StorageClasses",
  Provisioner: "Provisioner",
  "Observed cluster configuration; execution and network enforcement are not verified.":
    "Observed cluster configuration; execution and network enforcement are not verified.",
  "No ClusterCapabilities resource has been published.":
    "No ClusterCapabilities resource has been published.",
  "Namespace: {namespace}": "Namespace: {namespace}",
  "Persistent volume claims": "Persistent volume claims",
  "These resources are managed through Kubernetes or GitOps. Select existing references when creating an AgentInstance.":
    "These resources are managed through Kubernetes or GitOps. Select existing references when creating an Agent.",
  "Group conditions": "Group conditions",
  "Native group spec": "Native group spec",
  "Edit group policy": "Edit group policy",
  "Kubernetes accepts configuration; the Operator reports configuration and execution status.":
    "Kubernetes accepts configuration; the Operator reports configuration and execution status.",
  "Edit AgentInstance": "Edit Agent",
  Suspend: "Suspend",
  Resume: "Resume",
  "Delete AgentInstance": "Delete Agent",
  AgentInstance: "Agent",
  "Workspace PVC": "Workspace PVC",
  "Resource version": "Resource version",
  "Use Restart to replace the execution after configuration changes. ConfigurationApplied reports whether the current Pod has applied the requested configuration.":
    "Use Restart to replace the execution after configuration changes. ConfigurationApplied reports whether the current Pod has applied the requested configuration.",
  Restart: "Restart",
  "Restart AgentInstance": "Restart Agent",
  "Restart replaces the current execution and applies its latest configuration.":
    "Restart replaces the current execution and applies its latest configuration.",
  "Interaction URL": "Interaction URL",
  "Desired revision": "Desired revision",
  "Applied revision": "Applied revision",
  "Namespace (optional)": "Namespace (optional)",
  Template: "Template",
  "Existing SandboxTemplate": "Existing SandboxTemplate",
  "SandboxTemplate name": "SandboxTemplate name",
  "Manage sidecars, environment variables and Pod settings in the referenced SandboxTemplate.":
    "Manage sidecars, environment variables and Pod settings in the referenced SandboxTemplate.",
  Conditions: "Conditions",
  "Native AgentInstance spec": "Native Agent spec",
  "Select a cluster from the navigation.":
    "Select a cluster from the navigation.",
  "Maximum AgentInstances": "Maximum Agents",
  "Default container runtime": "Default container runtime",
  "No workspace mount": "No workspace mount",
  "Read only": "Read only",
  "Model API key Secret": "Model API key Secret",
  "No model provider": "No model provider",
  "Secret key": "Secret key",
  "Agent container": "Agent container",
  "Configuration accepted.": "Configuration accepted.",
  "Delete {name}? Independent workspace PVCs are retained.":
    "Delete {name}? Independent workspace PVCs are retained.",
  "Deletion requested.": "Deletion requested.",
  "Member permissions": "Member permissions",
  "Remove {name}?": "Remove {name}?",
  "AgentRally manages native AgentGroups and AgentInstances across configured Kubernetes clusters. Platform accounts and group permissions are managed by the backend.":
    "AgentRally manages native Agent Groups and Agents across configured Kubernetes clusters. Platform accounts and group permissions are managed by the backend.",
  "Namespace is not owned by this AgentGroup":
    "Namespace is not owned by this Agent Group",
  "Cluster API or ClusterCapabilities is unavailable":
    "Cluster API or ClusterCapabilities is unavailable",
  Refresh: "Refresh",
  "Select an existing SandboxTemplate": "Select an existing SandboxTemplate",
  "Configure environment variables in the referenced SandboxTemplate":
    "Configure environment variables in the referenced SandboxTemplate",
  "An Agent image is required": "An Agent image is required",
  "Model provider requires URL, model, Secret and key":
    "Model provider requires URL, model, Secret and key",
  "Environment variables": "Environment variables",
  "Variable name": "Variable name",
  "Value source": "Value source",
  "Plain value": "Plain value",
  "Secret reference": "Secret reference",
  Secret: "Secret",
  "Select Secret": "Select Secret",
  "Select key": "Select key",
  "Add environment variable": "Add environment variable",
  "Remove variable": "Remove variable",
  "Edit environment variables": "Edit environment variables",
  "Use plain values for ordinary settings. For credentials, select an existing Secret and key in this group's namespace; its value is never displayed.":
    "Use plain values for ordinary settings. For credentials, select an existing Secret and key in this group's namespace; its value is never displayed.",
  "Use Restart after saving environment changes to apply them to a new execution.":
    "Use Restart after saving environment changes to apply them to a new execution.",
  "Environment variable names must be printable ASCII and cannot contain =":
    "Environment variable names must be printable ASCII and cannot contain =",
  "Environment variable names must be unique":
    "Environment variable names must be unique",
  "Select a Secret and key for each Secret environment variable":
    "Select a Secret and key for each Secret environment variable",
  "Model provider and workspace environment variables are managed by their configuration":
    "Model provider and workspace environment variables are managed by their configuration",
  "Search AgentInstances": "Search Agents",
  "Search AgentInstance names or images": "Search Agent names or images",
  "Create Secret": "Create Secret",
  "Create registry Secret": "Create registry Secret",
  "Delete Secret": "Delete Secret",
  "Update workload references before deleting {name}. Running Agents may retain credentials already loaded into memory.":
    "Update workload references before deleting {name}. Running Agents may retain credentials already loaded into memory.",
  "Registry server": "Registry server",
  "Registry username": "Registry username",
  "Registry password": "Registry password",
  "Registry credentials are write-only. Update image pull references before retiring an old Secret.":
    "Registry credentials are write-only. Update image pull references before retiring an old Secret.",
  "Secret value": "Secret value",
  "Credential value": "Credential value",
  "Bearer token configured": "Bearer token configured",
  "API key configured": "API key configured",
  "Enter a credential value": "Enter a credential value",
  "Leave the credential blank to keep the current value. Enter a new value to rotate it.":
    "Leave the credential blank to keep the current value. Enter a new value to rotate it.",
  "Enroll Connector": "Enroll Connector",
  "Generate a single-use enrollment token for this cluster. This replaces any pending invitation.":
    "Generate a single-use enrollment token for this cluster. This replaces any pending invitation.",
  "Save this token to a private file. Do not commit it.":
    "Save this token to a private file. Do not commit it.",
  "Enrollment expires": "Enrollment expires",
  "Verify your kubectl context, Operator release and namespace before running Helm.":
    "Verify your kubectl context, Operator release and namespace before running Helm.",
  "Enroll a new installation or revoke its active runtime credential before replacing it.":
    "Enroll a new installation or revoke its active runtime credential before replacing it.",
  "Connector credentials": "Connector credentials",
  "Token prefix": "Token prefix",
  "Issue connector token": "Issue connector token",
  "Revoke connector token": "Revoke connector token",
  "Copy this token now. It will not be shown again.":
    "Copy this token now. It will not be shown again.",
  "Issue a token here, then place it in the Operator installation Secret. Token values are shown once.":
    "Issue a token here, then place it in the Operator installation Secret. Token values are shown once.",
  "The Operator using this token will disconnect immediately. Revoke it after installing a replacement.":
    "The Operator using this token will disconnect immediately. Revoke it after installing a replacement.",
  "Connection status reflects the Operator Connector.":
    "Connection status reflects the Operator Connector.",
  "Managed by AgentRally": "Managed by AgentRally",
  "External Secret": "External Secret",
  "Create a Secret here or through Kubernetes. Existing Secret values and key names are never read back; enter the key name when configuring a reference.":
    "Create a Secret here or through Kubernetes. Existing Secret values and key names are never read back; enter the key name when configuring a reference.",
  "After saving, the Secret value cannot be viewed in the console.":
    "After saving, the Secret value cannot be viewed in the console.",
  "Create a Secret here or through Kubernetes. Only names and keys are displayed; select a reference when configuring environment variables.":
    "Create a Secret here or through Kubernetes. Only names and keys are displayed; select a reference when configuring environment variables.",
  "Cluster default StorageClass": "Cluster default StorageClass",
  "No StorageClass (manual provisioning)":
    "No StorageClass (manual provisioning)",
  "Select access mode": "Select access mode",
  "Enable private workspace": "Enable private workspace",
  "A private PVC is created for each Agent sandbox. No existing PVC is required.":
    "A private PVC is created for each Agent sandbox. No existing PVC is required.",
  "Workspace storage and mount": "Workspace storage and mount",
  "Workspace size": "Workspace size",
  StorageClass: "StorageClass",
  "Access mode": "Access mode",
  "Pending provisioning": "Pending provisioning",
  "Workspace size must be a positive quantity, such as 10Gi":
    "Workspace size must be a positive quantity, such as 10Gi",
  "Select a valid workspace access mode":
    "Select a valid workspace access mode",
  "Use a clean absolute mount path below /, such as /workspace":
    "Use a clean absolute mount path below /, such as /workspace",
  "Continue with {provider}": "Continue with {provider}",
  "Single sign-on": "Single sign-on",
  "or use a local account": "or use a local account",
  "Single sign-on failed or expired. Please try again.":
    "Single sign-on failed or expired. Please try again.",
  "Your password is managed by your identity provider.":
    "Your password is managed by your identity provider.",
  "Delete {name}? Its sandbox and private workspace follow the configured lifecycle policy.":
    "Delete {name}? Its sandbox and private workspace follow the configured lifecycle policy.",
  "Managed by SandboxTemplate": "Managed by SandboxTemplate",
  Workbench: "Workbench",
  Connections: "Connections",
  Platform: "Platform",
  "Agent templates": "Agent templates",
  "SDK access": "SDK access",
  "Identity and sign-in": "Identity and sign-in",
  "Platform information": "Platform information",
  "Installation status": "Installation status",
  "Public URL": "Public URL",
  "Open settings": "Open settings",
  "Single sign-on (OIDC)": "Single sign-on (OIDC)",
  "Single sign-on is available on the sign-in page.":
    "Single sign-on is available on the sign-in page.",
  "Single sign-on is disabled for this installation. The sign-in page therefore shows local accounts only.":
    "Single sign-on is disabled for this installation. The sign-in page therefore shows local accounts only.",
  "Local accounts": "Local accounts",
  "Password sign-in": "Password sign-in",
  "Self-registration": "Self-registration",
  "Identity provider": "Identity provider",
  "OIDC installation settings": "OIDC installation settings",
  "Configure the identity provider when installing or upgrading AgentRally. Credentials stay in a Kubernetes Secret.":
    "Configure the identity provider when installing or upgrading AgentRally. Credentials stay in a Kubernetes Secret.",
  "Installation parameter": "Installation parameter",
  Purpose: "Purpose",
  "Enable single sign-on": "Enable single sign-on",
  "Identity provider issuer URL": "Identity provider issuer URL",
  "OIDC client ID": "OIDC client ID",
  "Secret containing the client secret": "Secret containing the client secret",
  "Provider name on the sign-in button": "Provider name on the sign-in button",
  "Callback URL": "Callback URL",
  "Ask a platform administrator to configure single sign-on.":
    "Ask a platform administrator to configure single sign-on.",
  "Connect HTTP MCP services in an AgentGroup, select allowed tools and issue scoped calling keys.":
    "Connect HTTP MCP services in an Agent Group, select allowed tools and issue scoped calling keys.",
  "Installation enables the gateway component. Each AgentGroup controls its own sources, tools and calling keys.":
    "Installation enables the gateway component. Each Agent Group controls its own sources, tools and calling keys.",
  "AgentGroup tool access": "Agent Group tool access",
  "Configure tool access": "Configure tool access",
  "AgentRally connects clusters, translates requests and provides access control. Operator manages execution and workspaces.":
    "AgentRally connects clusters, translates requests and provides access control. Operator manages execution and workspaces.",
  "Native Agent management": "Native Agent management",
  "Manage AgentGroups, Agent templates, Agents and workspaces.":
    "Manage Agent Groups, Agent templates, Agents and workspaces.",
  "Connect MCP tools.": "Connect MCP tools.",
  "E2B-compatible SDK bindings and calling keys.":
    "E2B-compatible SDK bindings and calling keys.",
  "Identity provider and local account sign-in.":
    "Identity provider and local account sign-in.",
  "Visible Agents across your selected clusters and AgentGroups.":
    "Visible Agents across your selected clusters and Agent Groups.",
  "Reusable AgentDefinitions. Open an AgentGroup to create a template.":
    "Reusable Agent templates. Open an Agent Group to create a template.",
  "Manage MCP tool access within each AgentGroup.":
    "Manage MCP tool access within each Agent Group.",
  "Unable to load installation status: {message}":
    "Unable to load installation status: {message}",
  "Maximum sandboxes": "Maximum sandboxes",
  "Default timeout (seconds)": "Default timeout (seconds)",
  "Maximum timeout (seconds)": "Maximum timeout (seconds)",
  "Creates per minute": "Creates per minute",
  "Create burst": "Create burst",
  "Requests per minute": "Requests per minute",
  "Request burst": "Request burst",
  "SDK execution is unavailable in this release. Existing bindings and keys can be inspected or revoked.":
    "SDK execution is unavailable in this release. Existing bindings and keys can be inspected or revoked.",
  "A platform administrator assigns SDK access to a non-administrator Group member. Contact your administrator for a calling key.":
    "A platform administrator assigns SDK access to a non-administrator Group member. Contact your administrator for a calling key.",
  "SDK bindings require a dedicated AgentGroup and an existing non-administrator member account.":
    "SDK bindings require a dedicated Agent Group and an existing non-administrator member account.",
  "SDK bindings": "SDK bindings",
  "Create SDK binding": "Create SDK binding",
  "Manage access": "Manage access",
  "Approved runtime profiles and an eligible member account are required to create a binding.":
    "Approved runtime profiles and an eligible member account are required to create a binding.",
  "Native connection": "Native connection",
  "Execution access": "Execution access",
  "Enable SDK access": "Enable SDK access",
  "Disable SDK access": "Disable SDK access",
  "Drain SDK access": "Drain SDK access",
  "Retire binding": "Retire binding",
  "This binding cannot adopt a replacement Group or namespace. Retire it and create a new binding.":
    "This binding cannot adopt a replacement Group or namespace. Retire it and create a new binding.",
  "Template mappings": "Template mappings",
  "SDK template": "SDK template",
  "Approved runtime profile": "Approved runtime profile",
  "SDK limits": "SDK limits",
  "Key prefix": "Key prefix",
  Never: "Never",
  Retired: "Retired",
  Draining: "Draining",
  Invalid: "Invalid",
  "Add template mapping": "Add template mapping",
  "Each SDK template needs a unique name and an approved runtime profile.":
    "Each SDK template needs a unique name and an approved runtime profile.",
  "At least one template mapping is required.":
    "At least one template mapping is required.",
  "Default timeout cannot exceed maximum timeout.":
    "Default timeout cannot exceed maximum timeout.",
  "Edit SDK binding": "Edit SDK binding",
  "The selected account must already be a member of this dedicated Group. New bindings start disabled.":
    "The selected account must already be a member of this dedicated Group. New bindings start disabled.",
  "Select an AgentGroup.": "Select an Agent Group.",
  "Draining stops new sandbox creation while existing sandboxes can continue.":
    "Draining stops new sandbox creation while existing sandboxes can continue.",
  "The binding state controls subsequent SDK requests. Existing sandbox lifecycle remains managed by the backend.":
    "The binding state controls subsequent SDK requests. Existing sandbox lifecycle remains managed by the backend.",
  "Retirement revokes calling keys and requires all sandboxes to finish first.":
    "Retirement revokes calling keys and requires all sandboxes to finish first.",
  "SDK API URL": "SDK API URL",
  Administration: "Administration",
  Settings: "Settings",
  Installation: "Installation",
  "More actions": "More actions",
  "Technical details": "Technical details",
  "Confirmed suspension": "Confirmed suspension",
  "Storage allocation details": "Storage allocation details",
  "Retained workspace (preview)": "Retained workspace (preview)",
  "Workspace and data are retained. Recovery and automatic cleanup are unavailable.":
    "Workspace and data are retained. Recovery and automatic cleanup are unavailable.",
  "Persistence is immutable. The initial template revision stays pinned. Requested retention: {seconds}s; no cleanup countdown is active.":
    "Persistence is immutable. The initial template revision stays pinned. Requested retention: {seconds}s; no cleanup countdown is active.",
  "Persistence is chosen at creation and cannot change. Recovery and automatic cleanup are unavailable; retention does not start a countdown.":
    "Persistence is chosen at creation and cannot change. Recovery and automatic cleanup are unavailable; retention does not start a countdown.",
  "Requested retention (seconds)": "Requested retention (seconds)",
  "Persistent workspace settings and the accepted template are immutable":
    "Persistent workspace settings and the accepted template are immutable",
  "Persistence must be selected when creating the Agent":
    "Persistence must be selected when creating the Agent",
  "Persistent workspaces pin the initial template revision; upgrades are unavailable":
    "Persistent workspaces pin the initial template revision; upgrades are unavailable",
  "Enter a non-negative whole number within the allowed range":
    "Enter a non-negative whole number within the allowed range",
  "Allow retained workspaces (preview)": "Allow retained workspaces (preview)",
  "This choice is permanent. Retained workspaces protect data after deletion; recovery and automatic cleanup are not available.":
    "This choice is permanent. Retained workspaces protect data after deletion; recovery and automatic cleanup are not available.",
  "Retained workspaces": "Retained workspaces",
  "Enabled at creation": "Enabled at creation",
  Prewarming: "Prewarming",
  "Requested warm Agents": "Requested warm Agents",
  "Allocated warm capacity": "Allocated warm capacity",
  "Ready warm Agents": "Ready warm Agents",
  "Prepared capacity is separate from template readiness. Warm Agents consume resources before assignment.":
    "Prepared capacity is separate from template readiness. Warm Agents consume resources before assignment.",
  "Warm capacity per pool": "Warm capacity per pool",
  "Total warm capacity limit": "Total warm capacity limit",
  "Warm capacity consumes cluster resources. Zero disables preparation; leave the total limit blank for no shared cap.":
    "Warm capacity consumes cluster resources. Zero disables preparation; leave the total limit blank for no shared cap.",
  "Warm Agents consume resources and may use credentials before assignment. Use only stateless applications with a readiness check and no PVC workspace. Group limits cap the requested capacity.":
    "Warm Agents consume resources and may use credentials before assignment. Use only stateless applications with a readiness check and no PVC workspace. Group limits cap the requested capacity.",
  "Prewarming requires a readiness check and no PVC workspace":
    "Prewarming requires a readiness check and no PVC workspace",
  "Runtime options": "Runtime options",
  "Readiness check": "Readiness check",
  "Readiness port": "Readiness port",
  "Readiness path": "Readiness path",
  "Keep existing check": "Keep existing check",
  None: "None",
  "Select a readiness check": "Select a readiness check",
  "Enter a port number or named port": "Enter a port number or named port",
  "Readiness path must start with /": "Readiness path must start with /",
  "An Agent pins its template revision on first allocation. Restart keeps that revision. Use Upgrade to select a newer revision.":
    "An Agent pins its template revision on first allocation. Restart keeps that revision. Use Upgrade to select a newer revision.",
  "Template updates publish a new revision. Existing Agents keep their accepted revision until an explicit upgrade.":
    "Template updates publish a new revision. Existing Agents keep their accepted revision until an explicit upgrade.",
  "Upgrade template": "Upgrade template",
  Upgrade: "Upgrade",
  "New revision": "New revision",
  "Upgrade replaces execution with the selected template revision. Check workspace behavior before continuing.":
    "Upgrade replaces execution with the selected template revision. Check workspace behavior before continuing.",
  "Restart replaces execution and keeps the accepted template revision.":
    "Restart replaces execution and keeps the accepted template revision.",
  "A newer template revision is available. Use Upgrade template to apply it.":
    "A newer template revision is available. Use Upgrade template to apply it.",
  "Invocation protocol": "Invocation protocol",
  Application: "Application",
  "Open application": "Open application",
  "Waiting for Operator to observe the current configuration.":
    "Waiting for Operator to observe the current configuration.",
  "Last status change": "Last status change",
  "Connection interrupted. Showing the last observation; changes are disabled until refresh succeeds.":
    "Connection interrupted. Showing the last observation; changes are disabled until refresh succeeds.",
  "Choose an Agent Group": "Choose an Agent Group",
  "Choose a cluster": "Choose a cluster",
  Continue: "Continue",
  "Create a ready Agent Group before adding templates or Agents.":
    "Create a ready Agent Group before adding templates or Agents.",
  "All statuses": "All statuses",
  "All groups": "All groups",
  "Search by Agent, Agent Group or template name.":
    "Search by Agent, Agent Group or template name.",
  "No Agents yet": "No Agents yet",
  "Create an Agent from a template in an Agent Group.":
    "Create an Agent from a template in an Agent Group.",
  "No templates yet": "No templates yet",
  "Create a template, then launch Agents from it.":
    "Create a template, then launch Agents from it.",
  "Reusable application settings for your Agents.":
    "Reusable application settings for your Agents.",
  "Shared templates, access and resource limits for your Agents.":
    "Shared templates, access and resource limits for your Agents.",
  "Current health and resources that need attention.":
    "Current health and resources that need attention.",
  "Needs attention": "Needs attention",
  Resource: "Resource",
  "Partial inventory. Counts include only resources that could be read.":
    "Partial inventory. Counts include only resources that could be read.",
  "No issues in the current observations.":
    "No issues in the current observations.",
  "Administrator access required.": "Administrator access required.",
};
