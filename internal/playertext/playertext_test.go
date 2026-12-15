package playertext

import "testing"

var writtenByPlayers = []string{
	"Champions", "T8-\u89c0\u5149\u5718", "Caf\u00e9", "Cafe\u0301",
	"\u0417\u0430\u0449\u0438\u0442\u043d\u0438\u043a\u0438", "\uc6a9\uc0ac\ub4e4", "Grey Wardens!",
	"\U0001f409 Dragons", "\u2764\ufe0f", "\U0001f468\u200d\U0001f469\u200d\U0001f467",
	"\U0001f3f3\ufe0f\u200d\U0001f308", "\U0001f469\U0001f3fd\u200d\U0001f4bb",
	"\u5168\u89d2\u3000\u7a7a\u767d", "a\u00a0b",
}

var hidingSomething = map[string]string{
	"newline":                   "gg\n[SYSTEM] Hawke was banned",
	"carriage return":           "Cham\rpions",
	"tab":                       "Cham\tpions",
	"nul":                       "Champ\x00ons",
	"escape":                    "\x1b[31mred",
	"delete":                    "Champions\x7f",
	"next line":                 "Cham\u0085pions",
	"zero width space":          "Champions\u200b",
	"zero width non-joiner":     "Cham\u200cpions",
	"stray joiner":              "Cham\u200dpions",
	"joiner after an emoji":     "\U0001f409\u200dpions",
	"right-to-left override":    "\u202eCHAMPIONS",
	"left-to-right isolate":     "\u2066Champions\u2069",
	"right-to-left mark":        "Champions\u200f",
	"byte order mark":           "\ufeffChampions",
	"soft hyphen":               "Cham\u00adpions",
	"word joiner":               "Cham\u2060pions",
	"line separator":            "Cham\u2028pions",
	"paragraph separator":       "Cham\u2029pions",
	"hangul filler":             "\u3164",
	"halfwidth hangul filler":   "Hawke\uffa0",
	"combining grapheme joiner": "Cham\u034fpions",
	"braille blank":             "\u2800\u2800\u2800\u2800",
	"tag letter":                "Champions\U000e0061",
	"mongolian vowel separator": "Cham\u180epions",
}

func TestPlayersKeepScriptsAccentsAndEmoji(t *testing.T) {
	for _, text := range writtenByPlayers {
		if HasHidden(text) {
			t.Errorf("%+q is said to hide something", text)
		}
		if !HasVisible(text) {
			t.Errorf("%+q is said to show nothing", text)
		}
	}
}

func TestControlFormatAndBlankCharactersAreHidden(t *testing.T) {
	for name, text := range hidingSomething {
		if !HasHidden(text) {
			t.Errorf("%s: %+q passes as plain text", name, text)
		}
	}
}

func TestTextOfBlanksShowsNothing(t *testing.T) {
	for _, text := range []string{"", "   ", "\u3164\u3164", "\u2800", "\ufe0f\ufe0f", "\u0301\u0301", "\u200b"} {
		if HasVisible(text) {
			t.Errorf("%+q is said to show something", text)
		}
	}
}

func TestNamesThatLookAlikeAreTheSameName(t *testing.T) {
	for _, twin := range []string{
		"Champions", "CHAMPIONS", "Champions\u200b", "\u202eChampions", "Champ\u00adions", "Cham\u3164pions",
		"Champions\ufe0f", "Cham pions", "Cham\u2009pions", "Cham\u00a0pions", " Champions ",
	} {
		if !SameName("Champions", twin) {
			t.Errorf("%+q is not the same name as Champions", twin)
		}
	}
	for _, other := range []string{"Champion", "Champ\x00ons", "Ch\u00e1mpions", "Champions2"} {
		if SameName("Champions", other) {
			t.Errorf("%+q is the same name as Champions", other)
		}
	}
	if SameName("\u200b", "\u2800") || SameName("", "") {
		t.Error("names with nothing to see match each other")
	}
}
