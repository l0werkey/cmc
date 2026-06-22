package diff

import (
	"fmt"
	"strings"

	"github.com/pmezard/go-difflib/difflib"
)

func Unified(path, original, modified string) string {
	ud := difflib.UnifiedDiff{
		A:        difflib.SplitLines(original),
		B:        difflib.SplitLines(modified),
		FromFile: "a/" + path,
		ToFile:   "b/" + path,
		Context:  3,
	}
	text, err := difflib.GetUnifiedDiffString(ud)
	if err != nil {
		return fmt.Sprintf("(diff error: %v)", err)
	}
	return text
}

func HasChanges(unifiedDiff string) bool {
	for _, line := range strings.Split(unifiedDiff, "\n") {
		if strings.HasPrefix(line, "@@") {
			return true
		}
	}
	return false
}
