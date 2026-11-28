package scim

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestPage(t *testing.T) {
	tests := []struct {
		start, count     string
		n, max           int
		wStart, wLo, wHi int
	}{
		{"", "", 250, 200, 1, 0, 100},
		{"1", "10", 250, 200, 1, 0, 10},
		{"11", "10", 250, 200, 11, 10, 20},
		{"0", "500", 250, 200, 1, 0, 200},
		{"-5", "-1", 250, 200, 1, 0, 0},
		{"abc", "xyz", 250, 200, 1, 0, 100},
		{"", "", 250, 50, 1, 0, 50},
		{"245", "10", 250, 200, 245, 244, 250},
		{"300", "10", 250, 200, 300, 250, 250},
		{"1", "0", 0, 200, 1, 0, 0},
	}
	for _, tt := range tests {
		s, lo, hi := Page(tt.start, tt.count, tt.n, tt.max)
		if s != tt.wStart || lo != tt.wLo || hi != tt.wHi {
			t.Errorf("Page(%q,%q,%d,%d) = %d,%d,%d want %d,%d,%d",
				tt.start, tt.count, tt.n, tt.max, s, lo, hi, tt.wStart, tt.wLo, tt.wHi)
		}
	}
}

func TestErrorBodyAndListResponse(t *testing.T) {
	b, _ := json.Marshal(Errorf(400, "invalidFilter", "bad %s", "x").Body())
	if string(b) != `{"detail":"bad x","schemas":["`+SchemaError+`"],"scimType":"invalidFilter","status":"400"}` {
		t.Errorf("error body: %s", b)
	}
	if _, ok := Errorf(404, "", "nope").Body()["scimType"]; ok {
		t.Error("empty scimType should be omitted")
	}
	b, _ = json.Marshal(ListResponse(nil, 0, 1))
	if !strings.Contains(string(b), `"Resources":[]`) || !strings.Contains(string(b), `"itemsPerPage":0`) {
		t.Errorf("list response: %s", b)
	}
}

func TestDiscoveryDocs(t *testing.T) {
	base := "https://airlock.example/scim/v2"
	for name, doc := range map[string]any{
		"spconfig":      ServiceProviderConfig(base),
		"resourcetypes": ResourceTypes(base),
		"schemas":       Schemas(),
	} {
		b, err := json.Marshal(doc)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var want []string
		switch name {
		case "spconfig":
			want = []string{SchemaSPConfig, `"oauthbearertoken"`, base + "/ServiceProviderConfig"}
		case "resourcetypes":
			want = []string{SchemaResType, SchemaUser, SchemaGroup, `"/Users"`, `"/Groups"`, base + "/ResourceTypes/User"}
		case "schemas":
			want = []string{SchemaSchema, SchemaUser, SchemaGroup, `"userName"`, `"members"`}
		}
		for _, w := range want {
			if !strings.Contains(string(b), w) {
				t.Errorf("%s: missing %s", name, w)
			}
		}
	}
}
