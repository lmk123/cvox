package config

import (
	"errors"
	"testing"
)

func TestResolveLanguage(t *testing.T) {
	tests := map[string]string{
		"":            "en",
		"en":          "en",
		"en_US.UTF-8": "en",
		"EN-GB":       "en",
		"zh-cn":       "zh-cn",
		"zh_CN.UTF-8": "zh-cn",
		"zh":          "zh-cn",
		"zh-Hans-CN":  "zh-cn",
		"zh-TW":       "zh-cn",
		"ja":          "ja",
		"ja_JP.eucJP": "ja",
		"ko-KR":       "ko",
		"de_DE@euro":  "en",
		"fr":          "en",
		"C":           "en",
	}
	for in, want := range tests {
		if got := ResolveLanguage(in); got != want {
			t.Errorf("ResolveLanguage(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDetectLanguage(t *testing.T) {
	appleOut := "(\n    \"fr-FR\",\n    \"zh-Hans-CN\",\n    en\n)\n"
	tests := []struct {
		name   string
		goos   string
		cmdOut string
		cmdErr error
		env    map[string]string
		want   string
	}{
		{"darwin takes first supported AppleLanguages entry", "darwin", appleOut, nil, map[string]string{"LANG": "ja_JP.UTF-8"}, "zh-cn"},
		{"darwin falls back to env when defaults fails", "darwin", "", errors.New("boom"), map[string]string{"LANG": "ja_JP.UTF-8"}, "ja"},
		{"darwin falls back to env when no entry is supported", "darwin", "(\n    \"fr-FR\"\n)\n", nil, map[string]string{"LANG": "ko_KR.UTF-8"}, "ko"},
		{"windows uses UI culture", "windows", "ja-JP\r\n", nil, nil, "ja"},
		{"windows falls back to env", "windows", "", errors.New("no powershell"), map[string]string{"LANG": "zh_CN.UTF-8"}, "zh-cn"},
		{"linux uses LANG", "linux", "", nil, map[string]string{"LANG": "zh_CN.UTF-8"}, "zh-cn"},
		{"LC_ALL beats LANG", "linux", "", nil, map[string]string{"LC_ALL": "ko_KR.UTF-8", "LANG": "ja_JP.UTF-8"}, "ko"},
		{"LC_MESSAGES beats LANG", "linux", "", nil, map[string]string{"LC_MESSAGES": "ja_JP.UTF-8", "LANG": "zh_CN.UTF-8"}, "ja"},
		{"C locale is skipped", "linux", "", nil, map[string]string{"LC_ALL": "C.UTF-8", "LANG": "ja_JP.UTF-8"}, "ja"},
		{"unsupported env locale is en", "linux", "", nil, map[string]string{"LANG": "fr_FR.UTF-8"}, "en"},
		{"nothing set is en", "linux", "", nil, nil, "en"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := detectLanguage(langProbe{
				goos:   tt.goos,
				getenv: func(k string) string { return tt.env[k] },
				run: func(string, ...string) (string, error) {
					if tt.goos == "linux" {
						t.Fatal("linux should not run a probe command")
					}
					return tt.cmdOut, tt.cmdErr
				},
			})
			if got != tt.want {
				t.Errorf("detectLanguage() = %q, want %q", got, tt.want)
			}
		})
	}
}
