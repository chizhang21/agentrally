// Generate the implemented OpenAPI contract from the API DTOs.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"time"

	"agentrally/api"
)

type schema = map[string]any

func ref(name string) schema { return schema{"$ref": "#/components/schemas/" + name} }
func shape(t reflect.Type) schema {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == reflect.TypeOf(time.Time{}) {
		return schema{"type": "string", "format": "date-time"}
	}
	switch t.Kind() {
	case reflect.String:
		return schema{"type": "string"}
	case reflect.Bool:
		return schema{"type": "boolean"}
	case reflect.Int, reflect.Int32, reflect.Int64:
		return schema{"type": "integer"}
	case reflect.Map:
		return schema{"type": "object", "additionalProperties": shape(t.Elem())}
	case reflect.Slice:
		return schema{"type": "array", "items": shape(t.Elem())}
	case reflect.Struct:
		if t.PkgPath() == "agentrally/api" {
			return ref(t.Name())
		}
	}
	return schema{}
}
func object(t reflect.Type) schema {
	properties := schema{}
	required := []string{}
	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		tag := field.Tag.Get("json")
		if tag == "-" {
			continue
		}
		name := strings.Split(tag, ",")[0]
		if name == "" {
			if field.Anonymous && field.Type.Kind() == reflect.Struct {
				embedded := object(field.Type)
				for key, value := range embedded["properties"].(schema) {
					properties[key] = value
				}
				required = append(required, embedded["required"].([]string)...)
			}
			continue
		}
		properties[name] = shape(field.Type)
		if !strings.Contains(tag, "omitempty") {
			required = append(required, name)
		}
	}
	return schema{"type": "object", "properties": properties, "required": required, "additionalProperties": false}
}
func response(code, description string, s schema) schema {
	return schema{code: schema{"description": description, "content": schema{"application/json": schema{"schema": s}}}, "default": schema{"description": "API error", "content": schema{"application/json": schema{"schema": ref("Error")}}}}
}
func main() {
	schemas := schema{}
	for _, value := range []any{api.User{}, api.Credentials{}, api.LoginResult{}, api.AgentGroupMember{}, api.MemberUpdate{}, api.UserCreate{}, api.UserUpdate{}, api.PasswordReset{}, api.PasswordChange{}, api.AuthConfig{}, api.OIDCLogin{}, api.PlatformConfig{}, api.IntegrationStatus{}, api.Cluster{}, api.CapabilityDiscovery{}, api.DiscoveryMetadata{}, api.DiscoveryStatus{}, api.DiscoveryFacts{}, api.RuntimeClass{}, api.StorageClass{}, api.DiscoveryCondition{}, api.E2BBinding{}, api.E2BBindingHealth{}, api.E2BLimits{}, api.E2BBindingCreate{}, api.E2BBindingUpdate{}, api.E2BKey{}, api.E2BKeyCreate{}, api.ToolGatewayGroup{}, api.ToolTarget{}, api.ToolCredentialRef{}, api.ToolCredentialInput{}, api.ToolTargetInput{}, api.ToolGatewayReplace{}, api.ToolGatewayKey{}, api.ToolGatewayKeyCreate{}, api.GatewayTool{}, api.ToolGatewayMetrics{}} {
		typ := reflect.TypeOf(value)
		schemas[typ.Name()] = object(typ)
	}
	schemas["ToolCredentialInput"].(schema)["properties"].(schema)["value"].(schema)["writeOnly"] = true
	schemas["Error"] = schema{"type": "object", "properties": schema{"error": schema{"type": "object", "properties": schema{"code": schema{"type": "string"}, "message": schema{"type": "string"}}}}}
	schemas["SecretCreate"] = schema{"type": "object", "additionalProperties": false, "required": []string{"name", "data"}, "properties": schema{"name": schema{"type": "string"}, "type": schema{"type": "string", "enum": []string{"Opaque", "kubernetes.io/dockerconfigjson"}}, "data": schema{"type": "object", "writeOnly": true, "minProperties": 1, "additionalProperties": schema{"type": "string"}}}}
	schemas["ConnectorToken"] = schema{"type": "object", "additionalProperties": false, "properties": schema{"id": schema{"type": "string"}, "clusterId": schema{"type": "string"}, "name": schema{"type": "string"}, "prefix": schema{"type": "string"}, "createdAt": schema{"type": "string", "format": "date-time"}, "revokedAt": schema{"type": "string", "format": "date-time"}}}
	schemas["ConnectorTokenIssue"] = schema{"type": "object", "additionalProperties": false, "required": []string{"name"}, "properties": schema{"name": schema{"type": "string", "minLength": 1, "maxLength": 80}}}
	for _, kind := range []struct{ name, resource string }{{"AgentGroup", "agentgroups"}, {"AgentDefinition", "agentdefinitions"}, {"AgentInstance", "agentinstances"}} {
		schemas[kind.name] = api.NativeSchema(kind.resource)
		schemas[kind.name+"View"] = schema{"type": "object", "properties": schema{"resource": ref(kind.name), "role": schema{"type": "string", "enum": []string{"Owner", "Member"}}, "membershipId": schema{"type": "string", "format": "uuid"}}, "required": []string{"resource"}}
		specRef := schema{"$ref": "#/components/schemas/" + kind.name + "/properties/spec"}
		schemas[kind.name+"Create"] = schema{"type": "object", "additionalProperties": false, "required": []string{"name", "spec"}, "properties": schema{"name": schema{"type": "string"}, "spec": specRef}}
		schemas[kind.name+"Replace"] = schema{"type": "object", "additionalProperties": false, "required": []string{"resourceVersion", "spec"}, "properties": schema{"name": schema{"type": "string"}, "resourceVersion": schema{"type": "string", "minLength": 1}, "spec": specRef}}
	}
	list := func(item schema) schema {
		return schema{"type": "object", "properties": schema{"items": schema{"type": "array", "items": item}}, "required": []string{"items"}}
	}
	paths := schema{}
	add := func(path, method, summary string, out schema, body schema, code string, anonymous bool) {
		parameters := []schema{}
		for _, part := range strings.Split(path, "/") {
			if strings.HasPrefix(part, "{") {
				parameters = append(parameters, schema{"name": strings.Trim(part, "{}"), "in": "path", "required": true, "schema": schema{"type": "string"}})
			}
		}
		op := schema{"summary": summary, "parameters": parameters, "responses": response(code, "Kubernetes acceptance or current observation; not controller completion", out)}
		if body != nil {
			op["requestBody"] = schema{"required": true, "content": schema{"application/json": schema{"schema": body}}}
		}
		if anonymous {
			op["security"] = []schema{}
		} else if method != "get" {
			op["security"] = []schema{{"bearerAuth": []string{}}, {"sessionCookie": []string{}, "csrfHeader": []string{}}}
		}
		if method == "delete" && strings.Contains(path, "agent-groups") && !strings.Contains(path, "members") && !strings.Contains(path, "tool-gateway") {
			op["parameters"] = append(parameters, schema{"name": "If-Match", "in": "header", "required": true, "description": "Current resourceVersion, optionally quoted", "schema": schema{"type": "string"}})
		}
		if paths[path] == nil {
			paths[path] = schema{}
		}
		paths[path].(schema)[method] = op
	}
	add("/auth/config", "get", "Registration and single sign-on configuration", ref("AuthConfig"), nil, "200", true)
	add("/platform/config", "get", "Installed integrations and approved SDK profiles", ref("PlatformConfig"), nil, "200", false)
	for route, summary := range map[string]string{"/auth/oidc/login": "Begin OIDC authorization code login", "/auth/oidc/callback": "Complete OIDC login and redirect to the console"} {
		paths[route] = schema{"get": schema{"summary": summary, "security": []any{}, "responses": schema{"302": schema{"description": "Redirect to the identity provider"}, "303": schema{"description": "Redirect to the console or login error"}, "404": schema{"description": "OIDC is disabled"}}}}
	}
	add("/auth/register", "post", "Create account", ref("User"), ref("Credentials"), "201", true)
	add("/auth/login", "post", "Sign in", ref("LoginResult"), ref("Credentials"), "200", true)
	add("/auth/me", "get", "Current login session", ref("LoginResult"), nil, "200", false)
	add("/auth/logout", "post", "Revoke login session", schema{}, nil, "204", false)
	add("/auth/password", "post", "Change password and revoke all sessions", schema{}, ref("PasswordChange"), "204", false)
	add("/users", "get", "List platform users (administrator)", list(ref("User")), nil, "200", false)
	add("/users", "post", "Create platform user (administrator)", ref("User"), ref("UserCreate"), "201", false)
	add("/users/{username}", "patch", "Disable or enable account (administrator)", ref("User"), ref("UserUpdate"), "200", false)
	add("/users/{username}/password", "post", "Reset password (administrator)", ref("User"), ref("PasswordReset"), "200", false)
	add("/clusters", "get", "List administrator-configured connections", list(ref("Cluster")), nil, "200", false)
	add("/clusters/{clusterId}/capabilities", "get", "Read kubecan class inventory and conditions (administrator)", list(ref("CapabilityDiscovery")), nil, "200", false)
	add("/clusters/{clusterId}/connector-enrollments", "post", "Issue a single-use 15-minute Connector enrollment token (administrator)", schema{"type": "object", "properties": schema{"clusterId": schema{"type": "string"}, "endpoint": schema{"type": "string"}, "operatorChartVersion": schema{"type": "string"}, "token": schema{"type": "string"}, "expiresAt": schema{"type": "string", "format": "date-time"}}}, nil, "201", false)
	tokenBase := "/clusters/{clusterId}/connector-tokens"
	add(tokenBase, "get", "List Operator Connector credential metadata (administrator)", list(ref("ConnectorToken")), nil, "200", false)
	add(tokenBase, "post", "Issue a revocable runtime token for manual installation or rotation (administrator)", schema{"type": "object", "properties": schema{"token": schema{"type": "string", "writeOnly": true}, "credential": ref("ConnectorToken")}}, ref("ConnectorTokenIssue"), "201", false)
	add(tokenBase+"/{tokenId}", "delete", "Revoke an Operator Connector token (administrator)", schema{}, nil, "204", false)
	add("/e2b/metrics", "get", "Aggregate E2B metrics (administrator)", schema{"type": "string"}, nil, "200", false)
	paths["/e2b/metrics"].(schema)["get"].(schema)["responses"].(schema)["200"].(schema)["content"] = schema{"text/plain": schema{"schema": schema{"type": "string"}}}
	bindingOut := schema{"type": "object", "properties": schema{"binding": ref("E2BBinding"), "health": ref("E2BBindingHealth")}, "required": []string{"binding"}}
	add("/e2b/bindings", "get", "List E2B bindings (administrator)", list(ref("E2BBinding")), nil, "200", false)
	add("/e2b/bindings", "post", "Create disabled E2B binding (administrator)", bindingOut, ref("E2BBindingCreate"), "201", false)
	add("/e2b/bindings/{bindingId}", "get", "Read E2B binding (administrator)", bindingOut, nil, "200", false)
	add("/e2b/bindings/{bindingId}", "patch", "Update E2B binding with CAS version (administrator)", bindingOut, ref("E2BBindingUpdate"), "200", false)
	add("/e2b/bindings/{bindingId}", "delete", "Retire unused E2B binding (administrator)", schema{}, nil, "204", false)
	paths["/e2b/bindings/{bindingId}"].(schema)["delete"].(schema)["parameters"] = append(paths["/e2b/bindings/{bindingId}"].(schema)["delete"].(schema)["parameters"].([]schema), schema{"name": "If-Match", "in": "header", "required": true, "schema": schema{"type": "integer", "minimum": 1}})
	add("/e2b/bindings/{bindingId}/keys", "get", "List E2B credential metadata (administrator)", list(ref("E2BKey")), nil, "200", false)
	add("/e2b/bindings/{bindingId}/keys", "post", "Issue one-time E2B key (administrator)", schema{"type": "object", "properties": schema{"key": schema{"type": "string", "writeOnly": true}, "credential": ref("E2BKey")}}, ref("E2BKeyCreate"), "201", false)
	add("/e2b/bindings/{bindingId}/keys/{keyId}", "delete", "Revoke E2B key (administrator)", schema{}, nil, "204", false)
	base := "/clusters/{clusterId}/agent-groups"
	add(base, "get", "List authorized native groups", list(ref("AgentGroupView")), nil, "200", false)
	add(base, "post", "Create native group and bind platform Owner", ref("AgentGroupView"), ref("AgentGroupCreate"), "201", false)
	base += "/{groupName}"
	gatewayBase := base + "/tool-gateway"
	gatewayView := schema{"type": "object", "properties": schema{"available": schema{"type": "boolean"}, "group": ref("ToolGatewayGroup"), "endpoint": schema{"type": "string"}, "allowedOrigins": schema{"type": "array", "items": schema{"type": "string"}}}}
	add(gatewayBase, "get", "Read optional tool gateway configuration (Member/Owner)", gatewayView, nil, "200", false)
	add(gatewayBase, "put", "Replace tool gateway configuration using its CAS version (Owner)", gatewayView, ref("ToolGatewayReplace"), "200", false)
	add(gatewayBase+"/targets/{target}/test", "post", "Discover tool metadata through agentgateway without invoking tools (Owner)", list(ref("GatewayTool")), nil, "200", false)
	add(gatewayBase+"/metrics", "get", "Read current gateway process metrics for this Group", ref("ToolGatewayMetrics"), nil, "200", false)
	add(gatewayBase+"/keys", "get", "List calling key metadata (Owner)", list(ref("ToolGatewayKey")), nil, "200", false)
	add(gatewayBase+"/keys", "post", "Issue a calling key shown once, bound to a current Group principal (Owner)", schema{"type": "object", "properties": schema{"key": schema{"type": "string"}, "credential": ref("ToolGatewayKey")}}, ref("ToolGatewayKeyCreate"), "201", false)
	add(gatewayBase+"/keys/{key}", "delete", "Revoke a calling key (Owner)", schema{}, nil, "204", false)
	add(base, "get", "Read native group", ref("AgentGroupView"), nil, "200", false)
	add(base, "put", "Replace group policy (Owner)", ref("AgentGroupView"), ref("AgentGroupReplace"), "200", false)
	add(base, "delete", "Request group deletion (Owner)", schema{"type": "object"}, nil, "202", false)
	add(base+"/members", "get", "List exact-UID platform grants", list(ref("AgentGroupMember")), nil, "200", false)
	add(base+"/members/{username}", "put", "Assign Owner/Member (Owner)", schema{}, ref("MemberUpdate"), "204", false)
	add(base+"/members/{username}", "delete", "Remove membership (Owner)", schema{}, nil, "204", false)
	for _, resource := range []string{"secrets", "pvcs"} {
		add(base+"/"+resource, "get", "List existing namespace references; no Secret values", list(schema{"type": "object"}), nil, "200", false)
	}
	add(base+"/secrets", "post", "Create same-namespace Opaque or registry Secret; response contains only reference metadata", schema{"type": "object"}, ref("SecretCreate"), "201", false)
	add(base+"/secrets/{name}", "delete", "Delete a Connector-created Secret with its current resourceVersion (Owner)", schema{"type": "object"}, nil, "202", false)
	for _, item := range []struct{ path, kind string }{{"definitions", "AgentDefinition"}, {"instances", "AgentInstance"}} {
		path := base + "/" + item.path
		add(path, "get", "List native "+item.path, list(ref(item.kind+"View")), nil, "200", false)
		add(path, "post", "Create native "+item.kind, ref(item.kind+"View"), ref(item.kind+"Create"), "201", false)
		add(path+"/{name}", "get", "Read native "+item.kind, ref(item.kind+"View"), nil, "200", false)
		add(path+"/{name}", "put", "Replace native "+item.kind, ref(item.kind+"View"), ref(item.kind+"Replace"), "200", false)
		add(path+"/{name}", "delete", "Request native "+item.kind+" deletion", schema{"type": "object"}, nil, "202", false)
	}

	doc := schema{"openapi": "3.1.1", "info": schema{"title": "AgentRally native control plane API", "version": "0.6.0", "description": "AgentRally: authenticated multi-cluster facade over native AgentRally CRDs. Administrator-configured connections; exact-UID group grants. Writes acknowledge Kubernetes acceptance, not Core execution. Cookie writes require CSRF and a trusted Origin."}, "servers": []schema{{"url": "/v1"}}, "security": []schema{{"bearerAuth": []string{}}, {"sessionCookie": []string{}}}, "paths": paths, "components": schema{"schemas": schemas, "securitySchemes": schema{"bearerAuth": schema{"type": "http", "scheme": "bearer"}, "sessionCookie": schema{"type": "apiKey", "in": "cookie", "name": "agentrally_session"}, "csrfHeader": schema{"type": "apiKey", "in": "header", "name": "X-CSRF-Token"}}}}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(doc); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
