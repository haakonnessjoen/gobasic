package parser

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Preprocess handles %INCLUDE directives, replacing them with the contents
// of the referenced file. Includes are resolved relative to baseDir.
// Nested includes are supported; circular includes are detected.
func Preprocess(source string, baseDir string) (string, error) {
	return preprocess(source, baseDir, make(map[string]bool))
}

func preprocess(source string, baseDir string, seen map[string]bool) (string, error) {
	var result strings.Builder
	lines := strings.Split(source, "\n")
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(strings.ToUpper(trimmed), "%INCLUDE") {
			filename := strings.TrimSpace(trimmed[len("%INCLUDE"):])
			filename = strings.Trim(filename, "\"")
			if filename == "" {
				return "", fmt.Errorf("%%INCLUDE: missing filename")
			}
			if !filepath.IsAbs(filename) {
				filename = filepath.Join(baseDir, filename)
			}
			absPath, err := filepath.Abs(filename)
			if err != nil {
				return "", fmt.Errorf("%%INCLUDE %s: %v", filename, err)
			}
			if seen[absPath] {
				return "", fmt.Errorf("%%INCLUDE: circular include: %s", filename)
			}
			seen[absPath] = true
			content, err := os.ReadFile(filename)
			if err != nil {
				return "", fmt.Errorf("%%INCLUDE %s: %v", filename, err)
			}
			included, err := preprocess(string(content), filepath.Dir(absPath), seen)
			if err != nil {
				return "", err
			}
			result.WriteString(included)
		} else {
			result.WriteString(line)
			result.WriteString("\n")
		}
	}
	return result.String(), nil
}
