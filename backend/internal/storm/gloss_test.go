package storm

import "testing"

func TestHasShortPrimary(t *testing.T) {
	cases := []struct {
		name   string
		senses []string
		want   bool
	}{
		{"don long primary", []string{"a title of respect to a man, prefixed to first names", "gift, present"}, false},
		{"respetar", []string{"to respect"}, true},
		{"pointer unwrapped", []string{"female equivalent of sobrino: niece"}, true},
		{"quoted pointer", []string{"comparative degree of malo (“worse”)"}, true},
		{"short primary, long later sense", []string{"gift", "a title of respect to a man"}, true},
		{"note stripped", []string{"to have (transitive, literally)"}, true},
		{"long lead, short alternative", []string{"to be able to, can"}, true},
		{"long definition", []string{"chest of drawers"}, false},
		{"empty", nil, false},
	}
	for _, c := range cases {
		if got := HasShortPrimary(c.senses); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

func TestShortPrimaryGlosses(t *testing.T) {
	got := ShortPrimaryGlosses([]string{"to be able to, can", "gift"})
	if len(got) != 1 || got[0] != "can" {
		t.Errorf("got %v", got)
	}
}
