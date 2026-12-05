package i18n

import "testing"

func clearLocale(t *testing.T) {
	t.Helper()
	for _, name := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		t.Setenv(name, "")
	}
}

func TestResolveExplicitSettings(t *testing.T) {
	clearLocale(t)
	cases := map[string]Language{
		"en":          English,
		"English":     English,
		"en_US":       English,
		"en-GB.UTF-8": English,
		"zh":          Chinese,
		"zh_CN":       Chinese,
		"zh-CN":       Chinese,
		"chinese":     Chinese,
		"ja":          Japanese,
		"ja_JP":       Japanese,
		"ja-JP.UTF-8": Japanese,
		"japanese":    Japanese,
		"ru":          Russian,
		"ru_RU.UTF-8": Russian,
		"russian":     Russian,
		"fr":          French,
		"fr_FR":       French,
		"french":      French,
		"es":          Spanish,
		"es_ES":       Spanish,
		"spanish":     Spanish,
		"ko":          Korean,
		"ko_KR":       Korean,
		"korean":      Korean,
	}
	for setting, want := range cases {
		if got := Resolve(setting); got != want {
			t.Errorf("Resolve(%q) = %q, want %q", setting, got, want)
		}
	}
}

func TestResolveEnvironment(t *testing.T) {
	cases := []struct {
		name       string
		lcAll      string
		lcMessages string
		lang       string
		want       Language
	}{
		{"lang ja", "", "", "ja_JP.UTF-8", Japanese},
		{"lang ru", "", "", "ru_RU.UTF-8", Russian},
		{"lang fr", "", "", "fr_FR.UTF-8", French},
		{"lang es", "", "", "es_ES.UTF-8", Spanish},
		{"lang ko", "", "", "ko_KR.UTF-8", Korean},
		{"lang zh", "", "", "zh_CN.UTF-8", Chinese},
		{"lang en", "", "", "en_US.UTF-8", English},
		{"lc all wins", "fr_FR.UTF-8", "", "zh_CN.UTF-8", French},
		{"lc messages wins over lang", "", "ja_JP.UTF-8", "zh_CN.UTF-8", Japanese},
		{"c skips to lang", "C", "", "ko_KR.UTF-8", Korean},
		{"posix skips to lang", "POSIX", "", "ru_RU.UTF-8", Russian},
		{"unknown locale is english", "", "", "de_DE.UTF-8", English},
		{"nothing set", "", "", "", English},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clearLocale(t)
			t.Setenv("LC_ALL", tc.lcAll)
			t.Setenv("LC_MESSAGES", tc.lcMessages)
			t.Setenv("LANG", tc.lang)
			if got := Resolve("auto"); got != tc.want {
				t.Fatalf("Resolve(auto) = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestResolveExplicitSettingWinsOverEnvironment(t *testing.T) {
	clearLocale(t)
	t.Setenv("LANG", "zh_CN.UTF-8")
	if got := Resolve("ko"); got != Korean {
		t.Fatalf("explicit ko = %q", got)
	}
}

func TestResolveUnknownSettingFallsBackToEnvironment(t *testing.T) {
	clearLocale(t)
	t.Setenv("LANG", "fr_FR.UTF-8")
	if got := Resolve("de"); got != French {
		t.Fatalf("unknown setting = %q, want environment language", got)
	}
}

func TestParseLanguageRejectsAuto(t *testing.T) {
	for _, setting := range []string{"", "auto", "c", "posix", "de"} {
		if language, ok := ParseLanguage(setting); ok {
			t.Fatalf("ParseLanguage(%q) = %q, true", setting, language)
		}
	}
}

func TestTranslate(t *testing.T) {
	cases := []struct {
		language Language
		text     string
		want     string
	}{
		{Chinese, "Settings", "设置"},
		{English, "Settings", "Settings"},
		{Japanese, "Settings", "設定"},
		{Russian, "Settings", "Настройки"},
		{French, "Settings", "Paramètres"},
		{Spanish, "Settings", "Ajustes"},
		{Korean, "Settings", "설정"},
		{Japanese, "untranslated", "untranslated"},
	}
	for _, tc := range cases {
		if got := T(tc.language, tc.text); got != tc.want {
			t.Errorf("T(%q, %q) = %q, want %q", tc.language, tc.text, got, tc.want)
		}
	}
}

func TestCatalogsShareKeys(t *testing.T) {
	keys := make(map[string]bool, len(chinese))
	for key := range chinese {
		keys[key] = true
	}
	for language, catalog := range catalogs {
		for key, value := range catalog {
			if !keys[key] {
				t.Errorf("%s catalog has unknown key %q", language, key)
			}
			if value == "" {
				t.Errorf("%s catalog has an empty value for %q", language, key)
			}
		}
		for key := range keys {
			if _, ok := catalog[key]; !ok {
				t.Errorf("%s catalog is missing key %q", language, key)
			}
		}
	}
}

func TestMissingTranslationFallsBackToEnglish(t *testing.T) {
	saved, ok := japanese["Settings"]
	delete(japanese, "Settings")
	t.Cleanup(func() {
		if ok {
			japanese["Settings"] = saved
		}
	})
	if got := T(Japanese, "Settings"); got != "Settings" {
		t.Fatalf("missing translation = %q, want Settings", got)
	}
}
