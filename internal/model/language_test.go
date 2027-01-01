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
		" ; ":              {},
	}
	for in, want := range cases {
		if got := LanguageCodes(in); !reflect.DeepEqual(got, want) {
			t.Errorf("LanguageCodes(%q) = %v, want %v", in, got, want)
		}
	}
}
