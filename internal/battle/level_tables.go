package battle

const (
	defaultHeroLevelTable    = "unit-level-Default"
	minimumExtendedRows      = 2
	highestCatalogMaxLevel   = 95
	ascendedDefaultLevelRows = highestCatalogMaxLevel + ascensionBonusLevels
)

type xpAmount interface {
	~int | ~int64
}

func extendLinearly[T xpAmount](table []T, rows int) []T {
	if len(table) < minimumExtendedRows {
		return table
	}
	extended := append([]T(nil), table...)
	step := extended[len(extended)-1] - extended[len(extended)-2]
	for len(extended) < rows {
		extended = append(extended, extended[len(extended)-1]+step)
	}
	return extended
}

func ExtendHeroLevelTables[T xpAmount](tables map[string][]T, levelTables map[string]bool) {
	if table, ok := tables[defaultHeroLevelTable]; ok {
		tables[defaultHeroLevelTable] = extendLinearly(table, ascendedDefaultLevelRows)
	}
	for name := range levelTables {
		if table, ok := tables[name]; ok {
			tables[name] = extendLinearly(table, len(table)+maxStarBonusLevels)
		}
	}
}
