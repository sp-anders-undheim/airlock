package app

import (
	"reflect"
	"testing"

	"airlock/internal/api"
)

func TestValidCatalogueView(t *testing.T) {
	v, err := validCatalogueView(api.CatalogueView{Sort: "desc", GroupBy: "registry", Hidden: []string{"tags", "description", "tags"}})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(v.Hidden, []string{"description", "tags"}) {
		t.Fatalf("hidden = %v", v.Hidden)
	}
	for _, bad := range []api.CatalogueView{
		{Sort: "up", GroupBy: "group"},
		{Sort: "asc", GroupBy: "tool"},
		{Sort: "asc", GroupBy: "none", Hidden: []string{"name"}},
	} {
		if _, err := validCatalogueView(bad); err == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
}

func TestStoredCatalogueView(t *testing.T) {
	def := api.DefaultCatalogueView()
	for _, in := range []string{"", "{}", "not json", `{"sort":"x","group_by":"group"}`} {
		if got := storedCatalogueView([]byte(in)); !reflect.DeepEqual(*got, def) {
			t.Errorf("%q -> %+v, want default", in, *got)
		}
	}
	got := storedCatalogueView([]byte(`{"sort":"desc","group_by":"none","fav_first":false,"hidden":["registry"]}`))
	want := api.CatalogueView{Sort: "desc", GroupBy: "none", Hidden: []string{"registry"}}
	if !reflect.DeepEqual(*got, want) {
		t.Fatalf("got %+v", *got)
	}
}
