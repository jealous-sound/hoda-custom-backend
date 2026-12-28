package economy

const (
	PlayerMaxSquads        = 12
	squadsEveryClientReads = 4

	squadsField        = "squads"
	extraSquadsField   = "extra_squads"
	currentSquadField  = "current_squad"
	selectedSquadField = "selected_squad"
)

func squadList(squad int) (field string, index int) {
	if squad < squadsEveryClientReads {
		return squadsField, squad
	}
	return extraSquadsField, squad - squadsEveryClientReads
}

func squadCells(doc document, squad int) []any {
	if squad < 0 || squad >= PlayerMaxSquads {
		return nil
	}
	field, index := squadList(squad)
	squads, _ := doc.array(field)
	if index >= len(squads) {
		return nil
	}
	cells, _ := squads[index].([]any)
	return cells
}

func selectedSquad(doc document) int {
	if squad, err := doc.intField(selectedSquadField); err == nil && squad >= 0 && squad < PlayerMaxSquads {
		return squad
	}
	squad, _ := doc.intField(currentSquadField)
	return squad
}

func keepExtraSquads(next, stored document) {
	if _, uploaded := next[extraSquadsField]; uploaded {
		return
	}
	if squads, held := stored[extraSquadsField]; held {
		next[extraSquadsField] = squads
	}
}

func runeSquad(runes document, squad int) (document, bool) {
	field, index := squadList(squad)
	squads, _ := runes.array(field)
	if index >= len(squads) {
		return nil, false
	}
	entry, ok := squads[index].(map[string]any)
	return entry, ok
}

func fillRuneSquads(runes document) {
	for squad := range PlayerMaxSquads {
		field, index := squadList(squad)
		squads, _ := runes.array(field)
		if index >= len(squads) {
			runes[field] = append(squads, map[string]any{"prestige_unlocked": false, "slots": zeros(runeSlotsPerSquad)})
		}
	}
}

func keepPrestigeSquads(runes, storedRunes document) {
	for squad := range PlayerMaxSquads {
		uploaded, ok := runeSquad(runes, squad)
		if !ok {
			continue
		}
		stored, _ := runeSquad(storedRunes, squad)
		unlocked, _ := stored["prestige_unlocked"].(bool)
		uploaded["prestige_unlocked"] = unlocked
	}
}
