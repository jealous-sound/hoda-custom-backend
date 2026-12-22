package profile

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/jealous-sound/hoda-custom-backend/internal/playertext"
)

const (
	MaxProfileBytes     = 1 << 20
	MaxPlayerNameLength = 25
)

var playerNamePattern = regexp.MustCompile(`^[\p{L}\p{N} -]+$`)

func ValidPlayerName(name string) bool {
	return utf8.RuneCountInString(name) <= MaxPlayerNameLength && playerNamePattern.MatchString(name) &&
		name == strings.TrimSpace(name) && playertext.HasVisible(name) && !playertext.HasHidden(name)
}

var requiredSections = []string{"account", "roster", "squads"}

var nonNegativeAccountFields = []string{
	"level", "experience", "energy", "energy_max", "stamina", "stamina_max", "gold", "gems",
}

func Validate(raw []byte) (json.RawMessage, error) {
	if len(raw) > MaxProfileBytes {
		return nil, fmt.Errorf("profile is %d bytes, limit is %d", len(raw), MaxProfileBytes)
	}
	var sections map[string]json.RawMessage
	if err := json.Unmarshal(raw, &sections); err != nil {
		return nil, fmt.Errorf("profile must be a JSON object: %w", err)
	}
	for _, name := range requiredSections {
		if _, ok := sections[name]; !ok {
			return nil, fmt.Errorf("profile is missing %q", name)
		}
	}
	var account map[string]json.RawMessage
	if err := json.Unmarshal(sections["account"], &account); err != nil {
		return nil, fmt.Errorf("account must be an object: %w", err)
	}
	for _, field := range nonNegativeAccountFields {
		value, ok := account[field]
		if !ok {
			return nil, fmt.Errorf("account is missing %q", field)
		}
		var number float64
		if err := json.Unmarshal(value, &number); err != nil {
			return nil, fmt.Errorf("account.%s must be a number", field)
		}
		if number < 0 {
			return nil, fmt.Errorf("account.%s must not be negative", field)
		}
	}
	if value, ok := account["name"]; ok {
		var name string
		if err := json.Unmarshal(value, &name); err != nil || !ValidPlayerName(name) {
			return nil, fmt.Errorf("account.name must be 1-%d letters, digits, spaces or '-'", MaxPlayerNameLength)
		}
	}
	var document any
	if err := json.Unmarshal(raw, &document); err != nil {
		return nil, fmt.Errorf("profile must be a JSON object: %w", err)
	}
	if key, found := keyReadAsAnother(document); found {
		return nil, fmt.Errorf("profile key %+q must use only lowercase ASCII", key)
	}
	return json.RawMessage(raw), nil
}

func matchesOnlyItself(key string) bool {
	for i := 0; i < len(key); i++ {
		if c := key[i]; c >= utf8.RuneSelf || ('A' <= c && c <= 'Z') {
			return false
		}
	}
	return true
}

func keyReadAsAnother(value any) (string, bool) {
	switch node := value.(type) {
	case map[string]any:
		for key, child := range node {
			if !matchesOnlyItself(key) {
				return key, true
			}
			if found, ok := keyReadAsAnother(child); ok {
				return found, true
			}
		}
	case []any:
		for _, child := range node {
			if found, ok := keyReadAsAnother(child); ok {
				return found, true
			}
		}
	}
	return "", false
}

func WithoutKeysReadAsOthers(raw json.RawMessage) (json.RawMessage, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var document any
	if err := decoder.Decode(&document); err != nil {
		return nil, fmt.Errorf("profile must be JSON: %w", err)
	}
	dropKeysReadAsOthers(document)
	return json.Marshal(document)
}

func dropKeysReadAsOthers(value any) {
	switch node := value.(type) {
	case map[string]any:
		for key, child := range node {
			if !matchesOnlyItself(key) {
				delete(node, key)
				continue
			}
			dropKeysReadAsOthers(child)
		}
	case []any:
		for _, child := range node {
			dropKeysReadAsOthers(child)
		}
	}
}
