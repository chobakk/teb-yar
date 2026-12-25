package core

import (
	"cmp"
	"strings"

	"modernc.org/sqlite"
)

const persianOrder = "ءآائبپتثجچحخدذرزژسشصضطظعغفقکگلمنوهی"

// faRank gives the four Persian letters their alphabetical place; Unicode puts them after all others.
var faRank = func() map[rune]int32 {
	m := map[rune]int32{'ي': 0, 'ك': 0, 'أ': 0, 'إ': 0, 'ة': 0, 'ؤ': 0}
	i := int32(0)
	for _, r := range persianOrder {
		m[r] = 0x600 + i
		i++
	}
	for a, b := range map[rune]rune{'ي': 'ی', 'ك': 'ک', 'أ': 'ا', 'إ': 'ا', 'ة': 'ه', 'ؤ': 'و'} {
		m[a] = m[b]
	}
	return m
}()

func compareFA(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	for i := 0; i < len(ra) && i < len(rb); i++ {
		if ra[i] == rb[i] {
			continue
		}
		x, y := ra[i], rb[i]
		if v, ok := faRank[x]; ok {
			x = v
		}
		if v, ok := faRank[y]; ok {
			y = v
		}
		if x != y {
			return cmp.Compare(x, y)
		}
	}
	if c := cmp.Compare(len(ra), len(rb)); c != 0 {
		return c
	}
	return strings.Compare(a, b)
}

// Queries sort names with COLLATE FA. The schema never uses it, so other programs can still open the database.
func init() { sqlite.MustRegisterCollationUtf8("FA", compareFA) }
