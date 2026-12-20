package integrations

import (
	"encoding/json"
	"strings"
)

// OpenAPI describes the bearer-token surface, distinct from the session-bound site tools.
func OpenAPI() []byte {
	type object = map[string]any
	str := object{"type": "string"}
	integer := object{"type": "integer", "format": "int64"}
	schema := func(props object, required ...string) object {
		o := object{"type": "object", "properties": props}
		if len(required) > 0 {
			o["required"] = required
		}
		return o
	}
	ref := func(name string) object { return object{"$ref": "#/components/schemas/" + name} }
	array := func(item object) object { return object{"type": "array", "items": item} }
	body := func(name string) object { return object{"application/json": object{"schema": ref(name)}} }
	plan := object{"type": "string", "pattern": "^[a-z0-9][a-z0-9-]{0,63}$"}
	account := object{"id": str, "external_ref": str, "primary_domain": str, "status": str, "over_limit": object{"type": "boolean"}}
	summary := schema(account, "id", "external_ref", "status", "primary_domain", "over_limit")
	schemas := object{
		"Ping":           schema(object{"api_version": str, "panel_version": str, "health": str}),
		"Providers":      schema(object{"providers": array(schema(object{"ref": str, "type": str, "name": str, "active": object{"type": "boolean"}}))}),
		"Plans":          schema(object{"provider": str, "plans": array(schema(object{"id": integer, "slug": plan, "name": str, "active": object{"type": "boolean"}, "limits": object{"type": "object"}, "hosting_policy": object{"type": "object"}}))}),
		"AccountSummary": summary,
		"Usage":          object{"allOf": []object{ref("AccountSummary"), schema(object{"provider": str, "collected_at": object{"type": "string", "format": "date-time"}, "disk_bytes": integer, "bandwidth_bytes": integer, "disk_limit_mb": integer, "bandwidth_limit_mb": integer}, "provider", "collected_at", "disk_bytes", "bandwidth_bytes", "disk_limit_mb", "bandwidth_limit_mb")}},
		"Inventory":      schema(object{"accounts": array(ref("AccountSummary")), "next_after": object{"type": []string{"integer", "null"}, "format": "int64"}}, "accounts", "next_after"),
		"Account":        object{"allOf": []object{ref("AccountSummary"), schema(object{"provider": str, "lifecycle": str, "provisioning": str, "plan": object{"type": "object"}, "usage": object{"type": "object"}, "limits": object{"type": "object"}, "last_error": str, "created_at": str, "updated_at": str})}},
		"Create":         schema(object{"external_ref": str, "provider": str, "plan": plan, "plan_id": integer, "email": object{"type": "string", "format": "email"}, "name": str, "company": str, "domain": str, "username": str}, "external_ref", "provider", "email", "domain"),
		"PlanChange":     schema(object{"plan": plan, "plan_id": integer, "force": object{"type": "boolean", "default": false}}),
		"LoginLink":      schema(object{"url": str, "expires_in": integer}),
		"Error":          schema(object{"error": schema(object{"code": str, "message": str, "request_id": str, "details": object{}})}),
	}
	for _, n := range []string{"Create", "PlanChange"} {
		v := schemas[n].(object)
		v["additionalProperties"] = false
		v["anyOf"] = []object{{"required": []string{"plan"}}, {"required": []string{"plan_id"}}}
	}
	paths := map[string]object{}
	param := func(name, where string, required bool, t object) object {
		return object{"name": name, "in": where, "required": required, "schema": t}
	}
	add := func(method, path, id, title, input, output, code string, params ...object) {
		responses := object{code: object{"description": "Result", "content": body(output)}, "default": object{"description": "Request failed", "content": body("Error")}}
		op := object{"operationId": id, "summary": title, "responses": responses}
		if id == "createAccount" {
			responses["200"] = object{"description": "Existing account with this reference", "content": body(output)}
		}
		if strings.Contains(path, "{ref}") {
			params = append(params, param("ref", "path", true, str))
		}
		if method != "get" && id != "loginLink" {
			params = append(params, param("Idempotency-Key", "header", false, object{"type": "string", "maxLength": 128}))
		}
		if len(params) > 0 {
			op["parameters"] = params
		}
		if input != "" {
			op["requestBody"] = object{"required": true, "content": body(input)}
		}
		if paths[path] == nil {
			paths[path] = object{}
		}
		paths[path][method] = op
	}
	add("get", "/ping", "ping", "Check API health", "", "Ping", "200")
	add("get", "/providers", "providers", "List providers", "", "Providers", "200")
	add("get", "/plans", "plans", "List plans for admin or reseller:ID", "", "Plans", "200", param("provider", "query", true, str))
	add("get", "/accounts", "listAccounts", "List accounts created by this key", "", "Inventory", "200", param("after", "query", false, object{"type": "integer", "minimum": 0}), param("limit", "query", false, object{"type": "integer", "minimum": 1, "maximum": 100, "default": 25}))
	add("post", "/accounts", "createAccount", "Provision an account", "Create", "Account", "202")
	add("get", "/accounts/{ref}", "account", "Inspect usage and provisioning status", "", "Account", "200")
	add("get", "/accounts/{ref}/usage", "accountUsage", "Read usage collected within 30 minutes for an account created by this key. Returns 409 when unavailable.", "", "Usage", "200")
	add("delete", "/accounts/{ref}", "cancel", "Cancel and retain data unless purge is explicitly requested", "", "Account", "202", param("purge", "query", false, object{"type": "boolean", "default": false, "description": "Irreversible removal. Requires separate review."}))
	add("post", "/accounts/{ref}/suspend", "suspend", "Suspend an account", "", "Account", "202")
	add("post", "/accounts/{ref}/unsuspend", "unsuspend", "Reactivate an account", "", "Account", "202")
	add("post", "/accounts/{ref}/change-plan", "changePlan", "Apply another plan", "PlanChange", "Account", "202")
	add("post", "/accounts/{ref}/login-link", "loginLink", "Create a single-use customer link", "", "LoginLink", "200")
	doc := object{"openapi": "3.1.0", "info": object{"title": "Nakpanel provisioning", "version": "1.1.0"}, "servers": []object{{"url": "/api/v1"}}, "paths": paths, "components": object{"schemas": schemas, "securitySchemes": object{"provisioning": object{"type": "http", "scheme": "bearer"}}}, "security": []object{{"provisioning": []string{}}}}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		panic(err)
	}
	return data
}
