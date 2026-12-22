package battle

const (
	defaultHeroLevelTable    = "unit-level-Default"
	minimumExtendedRows      = 3
	highestCatalogMaxLevel   = 95
	ascendedDefaultLevelRows = highestCatalogMaxLevel + ascensionBonusLevels
)

type xpAmount interface {
	~int | ~int64
}

func extendAtGrowingCost[T xpAmount](table []T, rows int) []T {
	if len(table) < minimumExtendedRows {
		return table
	}
	extended := append([]T(nil), table...)
	last := len(extended) - 1
	step := extended[last] - extended[last-1]
	stepGrowth := step - (extended[last-1] - extended[last-2])
	for len(extended) < rows {
		step += stepGrowth
		extended = append(extended, extended[len(extended)-1]+step)
	}
	return extended
}

func withoutUnreachableRow[T xpAmount](table []T) []T {
	return table[:min(len(table), highestCatalogMaxLevel)]
}

func ExtendHeroLevelTables[T xpAmount](tables map[string][]T, levelTables map[string]bool) {
	if table, ok := tables[defaultHeroLevelTable]; ok {
		tables[defaultHeroLevelTable] = extendAtGrowingCost(withoutUnreachableRow(table), ascendedDefaultLevelRows)
	}
	for name := range levelTables {
		if table, ok := tables[name]; ok {
			tables[name] = extendAtGrowingCost(table, len(table)+maxStarBonusLevels)
		}
	}
}
