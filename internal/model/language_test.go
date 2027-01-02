package model

import (
	"reflect"
	"testing"
)

func TestLanguageCodes(t *testing.T) {
	cases := map[string][]string{
		"English":          {"en"},
		"ita":              {"it"},
		"FR":               {"fr"},
		"English; Russian": {"en", "ru"},
		"Italian, italian": {"it"},
		"en/fr":            {"en", "fr"},
		"Klingon":          {"klingon"},
		"":                 {},
		"Serbian":          {"sr"},
		"pt-BR":            {"pt"},
		"Serbo-Croatian":   {"serbo-croatian"},

		"Chinese (Simplified)": {"zh"},
		" ; ":                  {},
	}
	for in, want := range cases {
		if got := LanguageCodes(in); !reflect.DeepEqual(got, want) {
			t.Errorf("LanguageCodes(%q) = %v, want %v", in, got, want)
		}
	}
}
