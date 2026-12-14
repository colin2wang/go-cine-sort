package config

import (
	"embed"
	"fmt"

	"gopkg.in/yaml.v3"
)

//go:embed templates/*.yml.tmpl
var templateFS embed.FS

const (
	DefaultDirectoryFormat  = "{chinese_title}.{english_title}.{year}"
	DefaultConflictStrategy = "rename"
	// DefaultPosterFormat converts every saved poster to JPG (quality 90);
	// allowed values are "none" (keep original), "png" and "jpg".
	DefaultPosterFormat = "jpg"
	// DefaultThumbHeight caps generated thumbnails at this pixel height
	// (lossy JPEG); config thumb_height overrides it.
	DefaultThumbHeight = 200
)

// DefaultMediaVideoExtensions lists the video file extensions handled by the
// video tidy page's scanner and renamer.
var DefaultMediaVideoExtensions = []string{
	".mp4", ".mkv", ".avi", ".mov", ".flv",
	".wmv", ".mpeg", ".mpg", ".m4v", ".webm", ".ts",
}

// templateRule is the scanner-rule subset of the movie template; it exists so
// defaultRules can unmarshal a partial document without the other keys.
type templateRule struct {
	Extensions       []string `yaml:"extensions"`
	CleanupPatterns  []string `yaml:"cleanup_patterns"`
	TechPatterns     []string `yaml:"tech_patterns"`
	LanguagePatterns []string `yaml:"language_patterns"`
}

// readTemplate returns the embedded content of templates/<name>.
func readTemplate(name string) ([]byte, error) {
	data, err := templateFS.ReadFile("templates/" + name)
	if err != nil {
		return nil, fmt.Errorf("read template %s: %w", name, err)
	}
	return data, nil
}

// defaultRules parses the scanner rules out of the movie template. The template
// is the single source of truth for the default cleaning rules; its commented
// keys are not part of the parse, so only the rule lists come back.
func defaultRules() (templateRule, error) {
	data, err := readTemplate("movie.yml.tmpl")
	if err != nil {
		return templateRule{}, err
	}
	var r templateRule
	if err := yaml.Unmarshal(data, &r); err != nil {
		return r, fmt.Errorf("parse embedded default rules: %w", err)
	}
	return r, nil
}

// Defaults returns a configuration entirely populated with embedded defaults.
// No drive-letter paths are baked in; MovieFolder is left empty on purpose.
func Defaults() (AppConfig, error) {
	rules, err := defaultRules()
	if err != nil {
		return AppConfig{}, err
	}
	return AppConfig{
		MovieFolder:          "",
		UploaderRename:       UploaderRenameRules{},
		DirectoryFormat:      DefaultDirectoryFormat,
		Recursive:            true,
		PreferSourceDir:      true,
		ArchiveMove:          false,
		ConflictStrategy:     DefaultConflictStrategy,
		CreateRatingFile:     true,
		CreateSIDFile:        true,
		DownloadPosters:      true,
		PosterFormat:         DefaultPosterFormat,
		FetchIMDb:            true,
		Extensions:           append([]string(nil), rules.Extensions...),
		CleanupPatterns:      append([]string(nil), rules.CleanupPatterns...),
		TechPatterns:         append([]string(nil), rules.TechPatterns...),
		LanguagePatterns:     append([]string(nil), rules.LanguagePatterns...),
		MediaVideoExtensions: append([]string(nil), DefaultMediaVideoExtensions...),
		ThumbHeight:          DefaultThumbHeight,
	}, nil
}
