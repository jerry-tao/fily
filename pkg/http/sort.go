package http

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jerry-tao/fily/pkg/db"
)

func sortDirectoryEntries(files []*db.File) {
	slices.SortStableFunc(files, func(a, b *db.File) int {
		if a.IsDir != b.IsDir {
			if a.IsDir {
				return -1
			}
			return 1
		}
		if cmp := compareNatural(a.Name, b.Name); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.Path, b.Path)
	})
}

func isASCIIDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

// compareNatural compares two strings using natural (alphanumeric) ordering:
// contiguous ASCII digit runs are compared by numeric value, and non-digit
// text is compared case-insensitively with an exact string tie-breaker.
func compareNatural(a, b string) int {
	ia, ib := 0, 0
	tieBreaker := 0

	for ia < len(a) && ib < len(b) {
		if isASCIIDigit(a[ia]) && isASCIIDigit(b[ib]) {
			ja := ia
			for ja < len(a) && isASCIIDigit(a[ja]) {
				ja++
			}
			jb := ib
			for jb < len(b) && isASCIIDigit(b[jb]) {
				jb++
			}
			na := strings.TrimLeft(a[ia:ja], "0")
			nb := strings.TrimLeft(b[ib:jb], "0")
			if len(na) != len(nb) {
				if len(na) < len(nb) {
					return -1
				}
				return 1
			}
			if cmp := strings.Compare(na, nb); cmp != 0 {
				return cmp
			}
			if tieBreaker == 0 && (ja-ia) != (jb-ib) {
				if (ja - ia) < (jb - ib) {
					tieBreaker = -1
				} else {
					tieBreaker = 1
				}
			}
			ia, ib = ja, jb
			continue
		}

		ra, sa := utf8.DecodeRuneInString(a[ia:])
		rb, sb := utf8.DecodeRuneInString(b[ib:])
		la, lb := unicode.ToLower(ra), unicode.ToLower(rb)
		if la != lb {
			if la < lb {
				return -1
			}
			return 1
		}
		if tieBreaker == 0 && ra != rb {
			if ra < rb {
				tieBreaker = -1
			} else {
				tieBreaker = 1
			}
		}
		ia += sa
		ib += sb
	}

	if ia < len(a) {
		return 1
	}
	if ib < len(b) {
		return -1
	}
	if tieBreaker != 0 {
		return tieBreaker
	}
	return strings.Compare(a, b)
}
