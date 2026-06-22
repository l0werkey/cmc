package checker

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

var publicExtractors = map[string]func(string) map[string]bool{
	".go":   extractGoPublic,
	".py":   extractPythonPublic,
	".ts":   extractJSPublic,
	".tsx":  extractJSPublic,
	".js":   extractJSPublic,
	".jsx":  extractJSPublic,
	".java": extractJavaPublic,
	".rs":   extractRustPublic,
}

func CheckPublicIdentifiers(path, original, modified string) error {
	extractor, ok := publicExtractors[strings.ToLower(filepath.Ext(path))]
	if !ok {
		return nil
	}
	oldIDs := extractor(original)
	newIDs := extractor(modified)
	var missing []string
	for id := range oldIDs {
		if !newIDs[id] {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("public identifier(s) renamed or removed: %s", strings.Join(missing, ", "))
	}
	return nil
}

var goDefRe = regexp.MustCompile(`(?m)^(?:func|type|var|const)\s+([A-Z][a-zA-Z0-9_]*)`)

func extractGoPublic(content string) map[string]bool {
	out := map[string]bool{}
	for _, m := range goDefRe.FindAllStringSubmatch(content, -1) {
		out[m[1]] = true
	}
	return out
}

var pyDefRe = regexp.MustCompile(`(?m)^(?:def|class)\s+([a-zA-Z][a-zA-Z0-9_]*)`)

func extractPythonPublic(content string) map[string]bool {
	out := map[string]bool{}
	for _, m := range pyDefRe.FindAllStringSubmatch(content, -1) {
		if name := m[1]; !strings.HasPrefix(name, "_") {
			out[name] = true
		}
	}
	return out
}

var jsExportRe = regexp.MustCompile(`(?m)^export\s+(?:default\s+)?(?:function|class|const|let|var|async function)\s+([a-zA-Z_$][a-zA-Z0-9_$]*)`)

func extractJSPublic(content string) map[string]bool {
	out := map[string]bool{}
	for _, m := range jsExportRe.FindAllStringSubmatch(content, -1) {
		out[m[1]] = true
	}
	return out
}

var javaPublicRe = regexp.MustCompile(`(?m)public\s+(?:static\s+)?(?:final\s+)?(?:\w+\s+)+([A-Za-z_][a-zA-Z0-9_]*)\s*[({]`)

var javaKeywords = map[string]bool{
	"class": true, "interface": true, "void": true, "int": true,
	"long": true, "double": true, "float": true, "boolean": true,
	"String": true, "byte": true, "char": true, "short": true,
}

func extractJavaPublic(content string) map[string]bool {
	out := map[string]bool{}
	for _, m := range javaPublicRe.FindAllStringSubmatch(content, -1) {
		if name := m[1]; !javaKeywords[name] {
			out[name] = true
		}
	}
	return out
}

var rustPublicRe = regexp.MustCompile(`(?m)pub(?:\([^)]*\))?\s+(?:fn|struct|enum|trait|type|const|static)\s+([a-zA-Z_][a-zA-Z0-9_]*)`)

func extractRustPublic(content string) map[string]bool {
	out := map[string]bool{}
	for _, m := range rustPublicRe.FindAllStringSubmatch(content, -1) {
		out[m[1]] = true
	}
	return out
}

func IsPublicIdentifier(name, lang string) bool {
	switch lang {
	case "go":
		return len(name) > 0 && unicode.IsUpper(rune(name[0]))
	case "python":
		return !strings.HasPrefix(name, "_")
	default:
		return false
	}
}
