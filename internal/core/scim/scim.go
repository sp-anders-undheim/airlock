// Package scim implements the protocol-level pieces of a SCIM 2.0 service
// provider (RFC 7643/7644): errors, list responses and paging, discovery
// documents, filters and PATCH operations. Resources are plain JSON objects
// (map[string]any as produced by encoding/json).
package scim

import (
	"fmt"
	"strconv"
)

const (
	SchemaUser       = "urn:ietf:params:scim:schemas:core:2.0:User"
	SchemaGroup      = "urn:ietf:params:scim:schemas:core:2.0:Group"
	SchemaEnterprise = "urn:ietf:params:scim:schemas:extension:enterprise:2.0:User"
	SchemaListResp   = "urn:ietf:params:scim:api:messages:2.0:ListResponse"
	SchemaPatchOp    = "urn:ietf:params:scim:api:messages:2.0:PatchOp"
	SchemaError      = "urn:ietf:params:scim:api:messages:2.0:Error"
	SchemaSPConfig   = "urn:ietf:params:scim:schemas:core:2.0:ServiceProviderConfig"
	SchemaResType    = "urn:ietf:params:scim:schemas:core:2.0:ResourceType"
	SchemaSchema     = "urn:ietf:params:scim:schemas:core:2.0:Schema"
	ContentType      = "application/scim+json"
)

const (
	defaultCount = 100
	maxPatchOps  = 1000
	filterMaxRes = 200
)

// Error is a SCIM error (RFC 7644 §3.12).
type Error struct {
	Status   int
	ScimType string
	Detail   string
}

func (e *Error) Error() string {
	if e.ScimType == "" {
		return fmt.Sprintf("scim: %d: %s", e.Status, e.Detail)
	}
	return fmt.Sprintf("scim: %d %s: %s", e.Status, e.ScimType, e.Detail)
}

// Body returns the JSON error response body.
func (e *Error) Body() map[string]any {
	b := map[string]any{
		"schemas": []any{SchemaError},
		"status":  strconv.Itoa(e.Status),
		"detail":  e.Detail,
	}
	if e.ScimType != "" {
		b["scimType"] = e.ScimType
	}
	return b
}

// Errorf builds an *Error with a formatted detail message.
func Errorf(status int, scimType, format string, a ...any) *Error {
	return &Error{Status: status, ScimType: scimType, Detail: fmt.Sprintf(format, a...)}
}

// ListResponse builds a SCIM ListResponse message.
func ListResponse(resources []any, total, startIndex int) map[string]any {
	if resources == nil {
		resources = []any{}
	}
	return map[string]any{
		"schemas":      []any{SchemaListResp},
		"totalResults": total,
		"startIndex":   startIndex,
		"itemsPerPage": len(resources),
		"Resources":    resources,
	}
}

// Page parses the startIndex/count query values and returns the 1-based
// start index plus the slice bounds [lo, hi) for a result list of length n.
// count is clamped to [0, max] (max <= 0 means no upper limit).
func Page(startIndex, count string, n, max int) (start, lo, hi int) {
	start = 1
	if v, err := strconv.Atoi(startIndex); err == nil && v > 1 {
		start = v
	}
	c := defaultCount
	if v, err := strconv.Atoi(count); err == nil {
		c = v
	}
	if c < 0 {
		c = 0
	}
	if max > 0 && c > max {
		c = max
	}
	if n < 0 {
		n = 0
	}
	lo = min(start-1, n)
	hi = min(lo+c, n)
	return start, lo, hi
}

// ServiceProviderConfig returns the /ServiceProviderConfig document.
func ServiceProviderConfig(baseURL string) map[string]any {
	return map[string]any{
		"schemas":        []any{SchemaSPConfig},
		"patch":          map[string]any{"supported": true},
		"bulk":           map[string]any{"supported": false, "maxOperations": 0, "maxPayloadSize": 0},
		"filter":         map[string]any{"supported": true, "maxResults": filterMaxRes},
		"changePassword": map[string]any{"supported": false},
		"sort":           map[string]any{"supported": false},
		"etag":           map[string]any{"supported": false},
		"authenticationSchemes": []any{map[string]any{
			"type":        "oauthbearertoken",
			"name":        "OAuth Bearer Token",
			"description": "Authentication scheme using a bearer token",
			"primary":     true,
		}},
		"meta": map[string]any{
			"resourceType": "ServiceProviderConfig",
			"location":     baseURL + "/ServiceProviderConfig",
		},
	}
}

// ResourceTypes returns the /ResourceTypes documents (User and Group).
func ResourceTypes(baseURL string) []any {
	return []any{
		map[string]any{
			"schemas":     []any{SchemaResType},
			"id":          "User",
			"name":        "User",
			"endpoint":    "/Users",
			"description": "User Account",
			"schema":      SchemaUser,
			"schemaExtensions": []any{
				map[string]any{"schema": SchemaEnterprise, "required": false},
			},
			"meta": map[string]any{"resourceType": "ResourceType", "location": baseURL + "/ResourceTypes/User"},
		},
		map[string]any{
			"schemas":     []any{SchemaResType},
			"id":          "Group",
			"name":        "Group",
			"endpoint":    "/Groups",
			"description": "Group",
			"schema":      SchemaGroup,
			"meta":        map[string]any{"resourceType": "ResourceType", "location": baseURL + "/ResourceTypes/Group"},
		},
	}
}

// attrDef describes one schema attribute for the /Schemas documents.
type attrDef struct {
	name, typ, desc string
	multi, required bool
	caseExact       bool
	mutability      string
	uniqueness      string
	refTypes        []any
	sub             []attrDef
}

func (a attrDef) doc() map[string]any {
	m := map[string]any{
		"name":        a.name,
		"type":        a.typ,
		"multiValued": a.multi,
		"description": a.desc,
		"required":    a.required,
		"caseExact":   a.caseExact,
		"mutability":  "readWrite",
		"returned":    "default",
		"uniqueness":  "none",
	}
	if a.mutability != "" {
		m["mutability"] = a.mutability
	}
	if a.uniqueness != "" {
		m["uniqueness"] = a.uniqueness
	}
	if a.refTypes != nil {
		m["referenceTypes"] = a.refTypes
	}
	if len(a.sub) > 0 {
		subs := make([]any, len(a.sub))
		for i, s := range a.sub {
			subs[i] = s.doc()
		}
		m["subAttributes"] = subs
	}
	return m
}

func schemaDoc(id, name, desc string, attrs []attrDef) map[string]any {
	list := make([]any, len(attrs))
	for i, a := range attrs {
		list[i] = a.doc()
	}
	return map[string]any{
		"schemas":     []any{SchemaSchema},
		"id":          id,
		"name":        name,
		"description": desc,
		"attributes":  list,
		"meta":        map[string]any{"resourceType": "Schema"},
	}
}

// Schemas returns the /Schemas documents: User, Group and the enterprise
// User extension (advertised in the User resource type).
func Schemas() []any {
	user := []attrDef{
		{name: "userName", typ: "string", desc: "Unique identifier for the User.", required: true, uniqueness: "server"},
		{name: "name", typ: "complex", desc: "The components of the user's name.", sub: []attrDef{
			{name: "formatted", typ: "string", desc: "The full name."},
			{name: "givenName", typ: "string", desc: "The given name."},
			{name: "familyName", typ: "string", desc: "The family name."},
		}},
		{name: "displayName", typ: "string", desc: "The name of the User, suitable for display."},
		{name: "emails", typ: "complex", multi: true, desc: "Email addresses for the user.", sub: []attrDef{
			{name: "value", typ: "string", desc: "Email address."},
			{name: "type", typ: "string", desc: "A label indicating the e-mail's function, e.g. 'work'."},
			{name: "primary", typ: "boolean", desc: "Indicates the primary e-mail address."},
		}},
		{name: "active", typ: "boolean", desc: "The User's administrative status."},
		{name: "externalId", typ: "string", desc: "Identifier assigned by the provisioning client.", caseExact: true},
	}
	group := []attrDef{
		{name: "displayName", typ: "string", desc: "A human-readable name for the Group.", required: true},
		{name: "members", typ: "complex", multi: true, desc: "A list of members of the Group.", sub: []attrDef{
			{name: "value", typ: "string", desc: "Identifier of the member.", caseExact: true, mutability: "immutable"},
			{name: "display", typ: "string", desc: "Display name of the member.", mutability: "immutable"},
			{name: "$ref", typ: "reference", desc: "The URI of the member resource.", mutability: "immutable", refTypes: []any{"User", "Group"}},
			{name: "type", typ: "string", desc: "The type of member: User or Group.", mutability: "immutable"},
		}},
		{name: "externalId", typ: "string", desc: "Identifier assigned by the provisioning client.", caseExact: true},
	}
	enterprise := []attrDef{
		{name: "employeeNumber", typ: "string", desc: "Numeric or alphanumeric identifier assigned to a person."},
		{name: "costCenter", typ: "string", desc: "Identifies the name of a cost center."},
		{name: "organization", typ: "string", desc: "Identifies the name of an organization."},
		{name: "division", typ: "string", desc: "Identifies the name of a division."},
		{name: "department", typ: "string", desc: "Identifies the name of a department."},
	}
	return []any{
		schemaDoc(SchemaUser, "User", "User Account", user),
		schemaDoc(SchemaGroup, "Group", "Group", group),
		schemaDoc(SchemaEnterprise, "EnterpriseUser", "Enterprise User", enterprise),
	}
}
