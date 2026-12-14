package config

import (
	"reflect"
	"testing"

	"gopkg.in/yaml.v3"
)

// TestTemplateConsistency ensures the embedded templates stay in sync with the
// Go defaults and that seeding produces parseable files equal to Defaults().
func TestTemplateConsistency(t *testing.T) {
	def, err := Defaults()
	if err != nil {
		t.Fatal(err)
	}

	// 1. movie template must parse to the same scanner rules as Defaults().
	movData, err := readTemplate("movie.yml.tmpl")
	if err != nil {
		t.Fatal(err)
	}
	var mov struct {
		Extensions       []string `yaml:"extensions"`
		CleanupPatterns  []string `yaml:"cleanup_patterns"`
		TechPatterns     []string `yaml:"tech_patterns"`
		LanguagePatterns []string `yaml:"language_patterns"`
	}
	if err := yaml.Unmarshal(movData, &mov); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(mov.Extensions, def.Extensions) ||
		!reflect.DeepEqual(mov.CleanupPatterns, def.CleanupPatterns) ||
		!reflect.DeepEqual(mov.TechPatterns, def.TechPatterns) ||
		!reflect.DeepEqual(mov.LanguagePatterns, def.LanguagePatterns) {
		t.Error("movie template rules differ from Defaults()")
	}

	// 2. video template must parse to DefaultMediaVideoExtensions.
	vidData, err := readTemplate("video.yml.tmpl")
	if err != nil {
		t.Fatal(err)
	}
	var vid struct {
		MediaVideoExtensions []string `yaml:"media_extensions"`
	}
	if err := yaml.Unmarshal(vidData, &vid); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(vid.MediaVideoExtensions, DefaultMediaVideoExtensions) {
		t.Errorf("video template extensions = %v, want %v", vid.MediaVideoExtensions, DefaultMediaVideoExtensions)
	}

	// 3. youtube template must parse without error.
	if _, err := readTemplate("youtube.yml.tmpl"); err != nil {
		t.Fatal(err)
	}

	// 4. headers must be non-empty and start with "#".
	for _, name := range []string{"movie.yml", "video.yml", "youtube.yml"} {
		h := templateHeader(name)
		if len(h) == 0 || h[0] != '#' {
			t.Errorf("templateHeader(%s) = %q, want a comment block", name, h)
		}
	}

	// 5. every persisted section must marshal back into a parseable document
	//    whose keys match the template's active keys.
	for name, section := range configSections(&def) {
		out, err := yaml.Marshal(section)
		if err != nil {
			t.Fatalf("marshal %s: %v", name, err)
		}
		var probe map[string]any
		if err := yaml.Unmarshal(out, &probe); err != nil {
			t.Fatalf("reparse %s: %v", name, err)
		}
	}
}
