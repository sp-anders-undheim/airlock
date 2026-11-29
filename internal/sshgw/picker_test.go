package sshgw

import (
	"testing"

	"airlock/internal/api"
)

func TestPickerSearch(t *testing.T) {
	u := &UI{cat: []api.CatalogueImage{
		{Name: "ansible", Description: "Automation toolbox", Tools: []string{"ansible-core 2.18"}, Favourite: true},
		{Name: "k8s-tools", Description: "Cluster work", Tools: []string{"kubectl 1.31", "helm"}},
		{Name: "db-clients", Description: "All database clients", Tools: []string{"psql 16"}},
	}}
	names := func() []string {
		var out []string
		for _, r := range u.pickRows() {
			if r.img >= 0 {
				out = append(out, u.cat[r.img].Name)
			}
		}
		return out
	}
	if got := names(); len(got) != 3 || got[0] != "ansible" {
		t.Fatalf("no search: %v", got)
	}
	for q, want := range map[string]string{"HELM": "k8s-tools", "database": "db-clients", "ansible-core": "ansible"} {
		u.nFilter = []rune(q)
		if got := names(); len(got) != 1 || got[0] != want {
			t.Errorf("%q: %v, want %s", q, got, want)
		}
	}
	u.nFilter = []rune("cobol")
	if got := names(); len(got) != 0 {
		t.Errorf("cobol: %v", got)
	}
	u.firstMatch()
	if u.nImg != -1 {
		t.Errorf("no match selected %d", u.nImg)
	}
	u.nFilter = []rune("psql")
	u.firstMatch()
	if u.nImg != 2 {
		t.Errorf("first match = %d, want 2", u.nImg)
	}
	for r, want := range map[rune]bool{'a': true, 'D': true, '7': true, 'j': false, 'k': false, 'f': false, 'q': false, ' ': false} {
		if isSearchStart(r) != want {
			t.Errorf("isSearchStart(%q) = %v", r, !want)
		}
	}
}
