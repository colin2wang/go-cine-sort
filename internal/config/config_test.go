package config

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestDefaults(t *testing.T) {
	cfg, err := Defaults()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ArchiveMove {
		t.Error("archive move must default to off")
	}
	if cfg.DirectoryFormat != DefaultDirectoryFormat {
		t.Errorf("DirectoryFormat = %q", cfg.DirectoryFormat)
	}
	if cfg.MovieFolder != "" {
		t.Errorf("MovieFolder should not contain a hard-coded drive letter: %q", cfg.MovieFolder)
	}
	if len(cfg.Extensions) != 7 || len(cfg.CleanupPatterns) < 20 {
		t.Errorf("unexpected default rule counts: %d extensions, %d cleanup patterns",
			len(cfg.Extensions), len(cfg.CleanupPatterns))
	}
	if cfg.ConflictStrategy != "rename" {
		t.Errorf("ConflictStrategy = %q", cfg.ConflictStrategy)
	}
	if cfg.UploaderRename == nil || len(cfg.UploaderRename) != 0 {
		t.Errorf("UploaderRename should be an empty non-nil slice: %+v", cfg.UploaderRename)
	}
}

func TestCompileRules(t *testing.T) {
	cfg, err := Defaults()
	if err != nil {
		t.Fatal(err)
	}
	rules, err := CompileRules(&cfg)
	if err != nil {
		t.Fatal(err)
	}
	for name, re := range map[string]bool{
		"cleanup":      rules.Cleanup != nil,
		"site markers": rules.SiteMarkers != nil,
		"tag segments": rules.TagSegments != nil,
		"year":         rules.Year != nil,
		"separators":   rules.Separators != nil,
	} {
		if !re {
			t.Errorf("%s regexp was not compiled", name)
		}
	}
	if !rules.Extensions[".mkv"] || rules.Extensions["mkv"] {
		t.Error("extensions were not normalized to dotted lowercase")
	}
	if !rules.Year.MatchString("2024") {
		t.Error("year regexp does not match 2024")
	}
	if !rules.SiteMarkers.MatchString("阳光电影dygod.org") {
		t.Error("site marker regexp should consume the domain suffix")
	}
	if !rules.TagSegments.MatchString("HD国语中字无水印") {
		t.Error("tag segment regexp should match a whole Chinese-tagged segment")
	}
}

func TestCompileRulesRejectsInvalidPattern(t *testing.T) {
	cfg, err := Defaults()
	if err != nil {
		t.Fatal(err)
	}
	cfg.CleanupPatterns = append(cfg.CleanupPatterns, "([unclosed")
	if _, err := CompileRules(&cfg); err == nil {
		t.Fatal("invalid regexp should be reported")
	}
}

func TestValidate(t *testing.T) {
	cfg, err := Defaults()
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Validate(); err != nil {
		t.Errorf("defaults should validate: %v", err)
	}
	cfg.DirectoryFormat = "no-variables-here"
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "变量") {
		t.Errorf("template without variables should fail, got %v", err)
	}
	cfg.DirectoryFormat = "{chinese_title}"
	cfg.ConflictStrategy = "unknown"
	cfg.normalize()
	if cfg.ConflictStrategy != "rename" {
		t.Errorf("unknown strategy should fall back to rename, got %q", cfg.ConflictStrategy)
	}
}

func TestUploaderRenameYAMLShapes(t *testing.T) {
	cases := []struct {
		name string
		yaml string
		want []UploaderRenameRule
	}{
		{
			name: "single object shorthand",
			yaml: "uploader_rename:\n  to: abc\n  from:\n    - abc1\n    - abc2\n",
			want: []UploaderRenameRule{{From: []string{"abc1", "abc2"}, To: "abc"}},
		},
		{
			name: "rule list",
			yaml: "uploader_rename:\n  - to: A\n    from: [A1, A2]\n  - to: B\n    from: [B1]\n",
			want: []UploaderRenameRule{
				{From: []string{"A1", "A2"}, To: "A"},
				{From: []string{"B1"}, To: "B"},
			},
		},
		{name: "null", yaml: "uploader_rename: null\n", want: nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var cfg AppConfig
			if err := yaml.Unmarshal([]byte(tc.yaml), &cfg); err != nil {
				t.Fatal(err)
			}
			if len(cfg.UploaderRename) != len(tc.want) {
				t.Fatalf("got %d rules, want %d", len(cfg.UploaderRename), len(tc.want))
			}
			for i, want := range tc.want {
				got := cfg.UploaderRename[i]
				if got.To != want.To {
					t.Errorf("rule %d To = %q, want %q", i, got.To, want.To)
				}
				if strings.Join(got.From, ",") != strings.Join(want.From, ",") {
					t.Errorf("rule %d From = %v, want %v", i, got.From, want.From)
				}
			}
		})
	}
}

func TestNormalizeUploaderRenames(t *testing.T) {
	rules := UploaderRenameRules{
		{To: "  abc  ", From: []string{" abc1 ", "abc2", "abc1", "  ", ""}},
		{To: "   ", From: []string{"dropme"}},
		{To: "keep", From: []string{" ", ""}},
		{To: "second", From: []string{"s1"}},
	}
	got := normalizeUploaderRenames(rules)
	if len(got) != 2 {
		t.Fatalf("got %d rules, want 2: %+v", len(got), got)
	}
	if got[0].To != "abc" || strings.Join(got[0].From, ",") != "abc1,abc2" {
		t.Errorf("unexpected first rule: %+v", got[0])
	}
	if got[1].To != "second" || strings.Join(got[1].From, ",") != "s1" {
		t.Errorf("unexpected second rule: %+v", got[1])
	}
	if got := normalizeUploaderRenames(nil); got == nil {
		t.Error("empty normalization should return an empty non-nil slice")
	}
}
