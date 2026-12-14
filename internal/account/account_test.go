package account

import "testing"

// TestReadable: the data scope of every module decides who reads whose data.
func TestReadable(t *testing.T) {
	t.Parallel()
	all := make([]Module, 0, len(Modules))
	for _, m := range Modules {
		if m.Scope == "" {
			t.Errorf("%s has no data scope", m.ID)
		}
		all = append(all, m.ID)
	}
	anna := Account{ID: "anna", Status: Active, Modules: all}
	ben := Account{ID: "ben", Status: Active, Modules: all}
	off := Account{ID: "off", Status: Disabled, Modules: all}
	none := Account{ID: "none", Status: Active}
	invited := Account{ID: "inv", Status: Invited, Modules: all}
	for _, m := range all {
		readable := ScopeOf(m) == ScopePrivateReadable
		for _, c := range []struct {
			name         string
			viewer, ownr Account
			want         bool
		}{
			{"own", anna, anna, true},
			{"own without access", none, none, false},
			{"other", anna, ben, readable},
			{"invited owner", anna, invited, readable},
			{"disabled owner", anna, off, false},
			{"owner without access", anna, none, false},
			{"viewer without access", none, anna, false},
		} {
			if got := Readable(m, c.viewer, c.ownr); got != c.want {
				t.Errorf("%s, %s: %v, want %v", m, c.name, got, c.want)
			}
		}
	}
	if ScopeOf(Arbeitswege) != ScopePrivateReadable || ScopeOf(Orte) != ScopePrivateReadable || ScopeOf(Velo) != ScopePrivate || ScopeOf(Finanzen) != ScopePrivate {
		t.Error("scopes differ from ADR access-and-data-scope")
	}
	if ScopeOf("nope") != "" || Readable("nope", anna, anna) {
		t.Error("unknown module")
	}
}
