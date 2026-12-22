package profile

import (
	"strings"
	"testing"
)

const plainProfile = `{"version":8,"account":{"level":1,"experience":0,"energy":5,"energy_max":5,"stamina":8,` +
	`"stamina_max":8,"gold":0,"gems":0},"roster":{"starters":[],"additions":[{"id":"UNIT_VIVIENNE",` +
	`"instance_id":7,"ascended":false}]},"squads":[[7,null,null,null,null]],` +
	`"gear":{"inventory":{"gear-ring-1":2}},"pvp":{"trophies":0,"wins":0,"attacked":{"guest-0a1b":1}}}`

func TestValidateAcceptsTheKeysTheClientWrites(t *testing.T) {
	if _, err := Validate([]byte(plainProfile)); err != nil {
		t.Fatalf("a plain profile was refused: %v", err)
	}
}

func TestValidateRefusesKeysTheDecoderWouldReadAsAnother(t *testing.T) {
	for name, forged := range map[string]string{
		"long s":            strings.Replace(plainProfile, `"wins":0`, `"wins":0,"winſ":500`, 1),
		"kelvin sign":       strings.Replace(plainProfile, `"attacked"`, "\"attacKed\"", 1),
		"upper case":        strings.Replace(plainProfile, `"trophies":0`, `"trophies":0,"TROPHIES":9999`, 1),
		"inside a list":     strings.Replace(plainProfile, `"ascended":false`, `"ascended":false,"aſcended":true`, 1),
		"a whole section":   strings.Replace(plainProfile, `"version":8`, `"version":8,"ſtore":{}`, 1),
		"a section renamed": strings.Replace(plainProfile, `"gear":`, `"Gear":`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Validate([]byte(forged))
			if err == nil || !strings.Contains(err.Error(), "profile key") {
				t.Fatalf("Validate(%s) = %v, want a refused key", forged, err)
			}
		})
	}
}

func TestPlayerNamesShowEveryCharacterTheyHold(t *testing.T) {
	for _, name := range []string{
		"Hawke", "Grey Warden-9", "\u0425\u043e\u0443\u043a", "J\u00fcrgen", "\u0391\u03b8\u03b7\u03bd\u03ac",
	} {
		if !ValidPlayerName(name) {
			t.Errorf("%+q refused", name)
		}
	}
	for _, name := range []string{
		"", "   ", " Hawke", "Hawke ", "\u3164", "Hawke\u3164", "\u115f\u1160", "\uffa0\uffa0", "Haw\u200bke",
		"Haw\nke",
	} {
		if ValidPlayerName(name) {
			t.Errorf("%+q accepted", name)
		}
	}
}
