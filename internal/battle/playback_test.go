package battle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func hitBy(actor int) Action {
	return Action{Actor: actor, Targets: []Target{{Unit: SlotCount, HealthDelta: -5}}}
}

func TestShortestPlaybackCountsWhatTheClientShowsAtFastSpeed(t *testing.T) {
	first, second := 0, 1
	perTurn := clientMessageTime + clientDelayAfterTurn
	for name, battle := range map[string]struct {
		actions     []Action
		normalSpeed time.Duration
	}{
		"nothing happens":            {nil, 0},
		"a new round takes no time":  {[]Action{{NewRound: true}}, 0},
		"one hit":                    {[]Action{hitBy(first)}, perTurn},
		"two turns":                  {[]Action{hitBy(first), hitBy(second)}, 2 * perTurn},
		"a second swing in one turn": {[]Action{hitBy(first), hitBy(first)}, perTurn + clientMessageTime},
		"the same hero next round":   {[]Action{hitBy(first), {NewRound: true}, hitBy(first)}, 2 * perTurn},
		"a stun wearing off":         {[]Action{{Actor: first, Ailments: ailUnstunned}, hitBy(first)}, clientDelayAfterTurn + perTurn},
		"a swing without damage":     {[]Action{{Actor: first}}, clientDelayAfterTurn},
	} {
		want := (clientTimeBeforeActions + battle.normalSpeed) / clientFastSpeed
		if got := shortestPlayback(battle.actions); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
}

func TestPlaybackTimesMatchTheClientCheckout(t *testing.T) {
	client := filepath.Join("..", "..", "..", "hoda-custom-client")
	if dir := os.Getenv("HOD_CLIENT_DIR"); dir != "" {
		client = dir
	}
	source, err := os.ReadFile(filepath.Join(client, "source", "battle_play.c"))
	if err != nil {
		t.Skipf("no client source at %s", client)
	}
	for _, line := range []string{
		"#define BP_FAST_SPEED 3.0f",
		"#define BP_INTRO_DELAY 1.0f",
		"#define BP_MESSAGE_TIME 1.06f",
		"#define BP_DELAY_BETWEEN_ACTIONS 0.25f",
	} {
		if !strings.Contains(string(source), line+"\n") {
			t.Errorf("the client no longer has %q; update playback.go with it", line)
		}
	}
}
