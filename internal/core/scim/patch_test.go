package scim

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// patch parses body and applies it to res, failing the test on error.
func patch(t *testing.T, res map[string]any, body string) {
	t.Helper()
	ops, err := ParsePatch([]byte(body))
	if err != nil {
		t.Fatalf("ParsePatch(%s): %v", body, err)
	}
	if err := ApplyPatch(res, ops); err != nil {
		t.Fatalf("ApplyPatch(%s): %v", body, err)
	}
}

func ops(o ...string) string {
	return `{"schemas":["urn:ietf:params:scim:api:messages:2.0:PatchOp"],"Operations":[` + strings.Join(o, ",") + `]}`
}

func jsonEq(t *testing.T, got any, want string) {
	t.Helper()
	var w any
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatalf("bad want JSON: %v", err)
	}
	if !reflect.DeepEqual(got, w) {
		g, _ := json.Marshal(got)
		t.Errorf("got %s, want %s", g, want)
	}
}

func TestPatchEntraUser(t *testing.T) {
	res := mustJSON(t, `{"id":"u1","userName":"a@corp.example","displayName":"A","active":true,"name":{"familyName":"F"}}`)

	patch(t, res, ops(`{"op":"Replace","path":"active","value":"False"}`))
	if res["active"] != false {
		t.Fatalf("deactivate: active = %#v", res["active"])
	}

	patch(t, res, `{"Operations":[{"op":"replace","value":{"active":"True","displayname":"X","name.givenName":"G"}}]}`)
	jsonEq(t, res, `{"id":"u1","userName":"a@corp.example","displayName":"X","active":true,"name":{"familyName":"F","givenName":"G"}}`)

	patch(t, res, ops(`{"op":"Add","path":"emails[type eq \"work\"].value","value":"a@corp.example"}`))
	jsonEq(t, res["emails"], `[{"type":"work","value":"a@corp.example"}]`)
	patch(t, res, ops(`{"op":"Replace","path":"emails[type eq \"work\"].value","value":"b@corp.example"}`))
	jsonEq(t, res["emails"], `[{"type":"work","value":"b@corp.example"}]`)
	patch(t, res, ops(`{"op":"Replace","path":"emails[type eq \"work\"].primary","value":"true"}`))
	jsonEq(t, res["emails"], `[{"type":"work","value":"b@corp.example","primary":true}]`)

	patch(t, res, ops(`{"op":"Add","path":"urn:ietf:params:scim:schemas:extension:enterprise:2.0:User:department","value":"NetOps"}`))
	jsonEq(t, res[SchemaEnterprise], `{"department":"NetOps"}`)
	patch(t, res, ops(`{"op":"replace","value":{"urn:ietf:params:scim:schemas:extension:enterprise:2.0:User":{"costCenter":"42"},"urn:ietf:params:scim:schemas:core:2.0:User:userName":"b@corp.example"}}`))
	jsonEq(t, res[SchemaEnterprise], `{"department":"NetOps","costCenter":"42"}`)
	if res["userName"] != "b@corp.example" {
		t.Errorf("userName = %v", res["userName"])
	}

	patch(t, res, ops(`{"op":"Remove","path":"name.givenName"}`, `{"op":"remove","path":"emails[type eq \"work\"]"}`))
	jsonEq(t, res["name"], `{"familyName":"F"}`)
	jsonEq(t, res["emails"], `[]`)

	patch(t, res, ops(`{"op":"add","path":"externalId","value":"ext-1"}`, `{"op":"replace","path":"displayName","value":null}`))
	if res["externalId"] != "ext-1" || res["displayName"] != nil {
		t.Errorf("externalId=%v displayName=%v", res["externalId"], res["displayName"])
	}
}

func TestPatchGroupMembers(t *testing.T) {
	g := mustJSON(t, `{"id":"g1","displayName":"Ops"}`)
	add := ops(`{"op":"Add","path":"members","value":[{"value":"u1"},{"value":"u2"}]}`)
	patch(t, g, add)
	patch(t, g, add)
	jsonEq(t, g["members"], `[{"value":"u1"},{"value":"u2"}]`)

	patch(t, g, ops(`{"op":"add","path":"members","value":{"value":"u3","display":"U3"}}`))
	jsonEq(t, g["members"], `[{"value":"u1"},{"value":"u2"},{"value":"u3","display":"U3"}]`)

	patch(t, g, ops(`{"op":"Remove","path":"members[value eq \"u1\"]"}`))
	patch(t, g, ops(`{"op":"Remove","path":"members","value":[{"value":"u2"}]}`))
	jsonEq(t, g["members"], `[{"value":"u3","display":"U3"}]`)

	patch(t, g, ops(`{"op":"replace","path":"members","value":[{"value":"u4"},{"value":"u5"}]}`))
	jsonEq(t, g["members"], `[{"value":"u4"},{"value":"u5"}]`)

	patch(t, g, ops(`{"op":"remove","path":"members"}`))
	if _, ok := g["members"]; ok {
		t.Errorf("members not removed: %v", g["members"])
	}
}

func TestPatchErrors(t *testing.T) {
	tests := []struct {
		name, op, path, value, scimType string
	}{
		{"id", "replace", "id", `"x"`, "mutability"},
		{"meta sub", "replace", "meta.lastModified", `"x"`, "mutability"},
		{"schemas no-path", "replace", "", `{"schemas":[]}`, "mutability"},
		{"remove without path", "remove", "", ``, "noTarget"},
		{"invalid JSON", "add", "displayName", `{bad`, "invalidValue"},
		{"missing value", "add", "displayName", ``, "invalidValue"},
		{"no-path non-object", "replace", "", `"x"`, "invalidValue"},
		{"unknown op", "move", "displayName", `"x"`, "invalidSyntax"},
		{"bad path", "add", "a..b", `"x"`, "invalidPath"},
		{"unbalanced path", "add", `emails[type eq "work"`, `"x"`, "invalidPath"},
		{"filter on single", "replace", `displayName[value eq "x"]`, `"x"`, "invalidPath"},
		{"descend into string", "add", "displayName.x", `"x"`, "invalidPath"},
		{"string onto complex", "replace", "name", `"x"`, "invalidValue"},
		{"no create from or", "replace", `emails[type eq "a" or type eq "b"].value`, `"x"`, "noTarget"},
	}
	for _, tt := range tests {
		res := mustJSON(t, `{"id":"u1","displayName":"A","name":{"givenName":"G"},"emails":[]}`)
		before := deepCopy(res)
		err := ApplyPatch(res, []PatchOp{{Op: tt.op, Path: tt.path, Value: json.RawMessage(tt.value)}})
		var se *Error
		if !errors.As(err, &se) || se.Status != 400 || se.ScimType != tt.scimType {
			t.Errorf("%s: err = %v, want %s", tt.name, err, tt.scimType)
		}
		if !reflect.DeepEqual(res, before) {
			t.Errorf("%s: resource modified on error", tt.name)
		}
	}
}

func TestPatchAtomic(t *testing.T) {
	res := mustJSON(t, `{"id":"u1","displayName":"A"}`)
	err := ApplyPatch(res, []PatchOp{
		{Op: "replace", Path: "displayName", Value: json.RawMessage(`"B"`)},
		{Op: "replace", Path: "id", Value: json.RawMessage(`"x"`)},
	})
	if err == nil || res["displayName"] != "A" {
		t.Errorf("err=%v displayName=%v", err, res["displayName"])
	}
}

func TestParsePatch(t *testing.T) {
	got, err := ParsePatch([]byte(`{"SCHEMAS":["URN:IETF:PARAMS:SCIM:API:MESSAGES:2.0:PATCHOP"],"operations":[{"Op":"Add","Path":"x","Value":{"a":1}},{"op":"remove","path":null}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Op != "Add" || got[0].Path != "x" || string(got[0].Value) != `{"a":1}` || got[1].Path != "" {
		t.Errorf("got %+v", got)
	}
	many := `{"Operations":[` + strings.TrimSuffix(strings.Repeat(`{"op":"add","value":{}},`, 1001), ",") + `]}`
	for _, body := range []string{
		``, `[]`, `null`, `{}`, `{"Operations":[]}`, `{"Operations":{}}`, `{"Operations":[null]}`,
		`{"schemas":["urn:x"],"Operations":[{"op":"add","value":{}}]}`,
		`{"schemas":"x","Operations":[{"op":"add","value":{}}]}`,
		`{"Operations":[{"path":"x"}]}`, `{"Operations":[{"op":"copy"}]}`, `{"Operations":[{"op":"add","path":1}]}`,
		many,
	} {
		_, err := ParsePatch([]byte(body))
		var se *Error
		if !errors.As(err, &se) || se.Status != 400 || se.ScimType != "invalidSyntax" {
			t.Errorf("ParsePatch(%.60s) = %v, want invalidSyntax", body, err)
		}
	}
}

func FuzzApplyPatch(f *testing.F) {
	f.Add("add", `emails[type eq "work"].value`, `"a@b"`)
	f.Add("replace", "", `{"name.givenName":"G","urn:ietf:params:scim:schemas:extension:enterprise:2.0:User":{"x":1}}`)
	f.Add("remove", "members", `[{"value":"u1"}]`)
	f.Fuzz(func(t *testing.T, op, path, value string) {
		res := mustJSON(t, testUser)
		_ = ApplyPatch(res, []PatchOp{{Op: op, Path: path, Value: json.RawMessage(value)}})
	})
}
