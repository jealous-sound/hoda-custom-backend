package playertext

import (
	"strings"
	"unicode"
)

const (
	zeroWidthJoiner           = '\u200d'
	emojiPresentationSelector = '\ufe0f'
	brailleBlank              = '\u2800'
)

var layoutCharacters = []*unicode.RangeTable{
	unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp, unicode.Other_Default_Ignorable_Code_Point,
}

var visibleCharacters = []*unicode.RangeTable{unicode.L, unicode.N, unicode.P, unicode.S}

var invisibleInNames = []*unicode.RangeTable{unicode.Variation_Selector, unicode.White_Space}

func blank(r rune) bool {
	return r == brailleBlank || unicode.IsOneOf(layoutCharacters, r)
}

func emojiPart(r rune) bool {
	return r == emojiPresentationSelector || unicode.Is(unicode.So, r) || unicode.Is(unicode.Sk, r)
}

func joinsEmoji(runes []rune, at int) bool {
	return runes[at] == zeroWidthJoiner && at > 0 && at+1 < len(runes) && emojiPart(runes[at-1]) &&
		unicode.Is(unicode.So, runes[at+1])
}

func HasHidden(text string) bool {
	runes := []rune(text)
	for at, r := range runes {
		if blank(r) && !joinsEmoji(runes, at) {
			return true
		}
	}
	return false
}

func HasVisible(text string) bool {
	for _, r := range text {
		if !blank(r) && unicode.IsOneOf(visibleCharacters, r) {
			return true
		}
	}
	return false
}

func seen(name string) string {
	return strings.Map(func(r rune) rune {
		if blank(r) || unicode.IsOneOf(invisibleInNames, r) {
			return -1
		}
		return r
	}, name)
}

func SameName(a, b string) bool {
	seenA, seenB := seen(a), seen(b)
	return seenA != "" && strings.EqualFold(seenA, seenB)
}
