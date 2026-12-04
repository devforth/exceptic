package textutil

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestShorten(t *testing.T) {
	for _, test := range []struct {
		text  string
		limit int
		want  string
	}{
		{"abc", 3, "abc"},
		{"abcd", 3, "ab…"},
		{"привіт", 4, "при…"},
		{"привіт", 6, "привіт"},
		{"ab", 1, "…"},
	} {
		if got := Shorten(test.text, test.limit); got != test.want {
			t.Errorf("Shorten(%q, %d) = %q, want %q", test.text, test.limit, got, test.want)
		}
	}

	if got := TruncateRunes("привіт", 3); got != "при" {
		t.Errorf("TruncateRunes = %q", got)
	}
}

// A long text is cut without copying it whole (an exception value can be megabytes).
func TestShortenDoesNotCopyTheText(t *testing.T) {
	long := strings.Repeat("x", 1<<20)

	var cut string

	if allocations := testing.AllocsPerRun(10, func() { cut = TruncateRunes(long, 500) }); allocations != 0 || len(cut) != 500 {
		t.Errorf("TruncateRunes allocated %v times", allocations)
	}

	if allocations := testing.AllocsPerRun(10, func() { cut = Shorten(long, 500) }); allocations > 1 {
		t.Errorf("Shorten allocated %v times", allocations)
	}
}

// ShortenBytes keeps at most limit bytes, cut where a character starts, and
// marks the cut after them.
func TestShortenBytes(t *testing.T) {
	for _, test := range []struct {
		text  string
		limit int
		want  string
	}{
		{"abc", 3, "abc"},
		{"abcd", 3, "abc…"},
		{"привіт", 12, "привіт"},
		{"привіт", 5, "пр…"}, // two bytes a letter: the third would end past 5
		{"привіт", 6, "при…"},
		{"a😀b", 4, "a…"},
		{"ab", 0, "…"},
	} {
		if got := ShortenBytes(test.text, test.limit); got != test.want {
			t.Errorf("ShortenBytes(%q, %d) = %q, want %q", test.text, test.limit, got, test.want)
		}
	}

	if got := truncateBytes("привіт", 5); got != "пр" {
		t.Errorf("truncateBytes = %q", got)
	}
}

func TestMaskSecret(t *testing.T) {
	for secret, want := range map[string]string{
		"":      "",
		"short": "…",
		// As Slack shows it: the workspace and hook ids, never the last segment.
		"https://hooks.slack.com/services/T0001/B0002/abcdefghijklmnopqrstuvwx": "https://hooks.slack.com/services/T0001/B0002/…",
		"https://chat.example.com/hooks/abcdefghijklmnopqrstuvwx":               "https://chat.example.com/hooks/…",
		// A webhook URL with userinfo or a query shows neither.
		"https://user:pass@hooks.example.com/hooks/abcdefghij?token=abcdefghij": "https://hooks.example.com/hooks/…",
		// Split so secret scanners do not take this made-up token for a real one.
		"xoxb-" + "1234567890-0987654321-AbCdEfGhIjKlMnOp": "xoxb-1234567890-0987654321-…", // the team id is not secret
		"123456789:AAHdqTcvCH1vGWJxfSeofSAs0K5PALDsaw":     "123456789:…",
		// A "-" in the random part reveals nothing before it.
		"123456789:AAH-qTcvCH1vGWJxfSeofSAs0K5PALDsaw":              "123456789:…",
		"emcp_pt_" + "Ab-cdefghijklmnopqrstuvwxyz0123456789ABCDEFG": "emcp…",
	} {
		if got := MaskSecret(secret); got != want {
			t.Errorf("MaskSecret(%q) = %q, want %q", secret, got, want)
		}
	}
}

func TestIndentJSON(t *testing.T) {
	for raw, want := range map[string]string{
		`{"a":[1,2]}`: "{\n  \"a\": [\n    1,\n    2\n  ]\n}",
		`not json`:    "not json",
	} {
		if got := IndentJSON(json.RawMessage(raw)); got != want {
			t.Errorf("IndentJSON(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestReplaceServiceTokens(t *testing.T) {
	mark := func(path string) string { return path + "<token>" }
	testCases := map[string]string{
		"https://hooks.slack.com/services/T0001/B0002/abcDEF123_-x?a=1": "https://hooks.slack.com/services/<token>?a=1",
		"https://api.telegram.org/bot123456:AA-bb_cc/sendMessage":       "https://api.telegram.org/bot<token>/sendMessage",
		"url: /bot123456%3Aabc/getUpdates":                              "url: /bot<token>/getUpdates",
		"token 123456789:AAEhBOweik6ad9r_QXMENQjcrGbqCr4K-x4 set":       "token <token> set",
		"https://discord.com/api/webhooks/123/abc-DEF_1":                "https://discord.com/api/webhooks/<token>",
		"https://discordapp.com/api/v10/webhooks/123/abc?wait=true":     "https://discordapp.com/api/v10/webhooks/<token>?wait=true",
	}

	for input, want := range testCases {
		if got := ReplaceServiceTokens(input, mark); got != want {
			t.Errorf("ReplaceServiceTokens(%q) = %q, want %q", input, got, want)
		}
	}

	for _, text := range []string{
		"/services/T1/settings", "robot arm 12:30", "id 123456:short", "/api/webhooks/abc/def", "/api/v1/users/7", "bot:abc", "/services/t1/B1/x",
	} {
		if got := ReplaceServiceTokens(text, mark); got != text {
			t.Errorf("ReplaceServiceTokens(%q) = %q, want it unchanged", text, got)
		}
	}
}

// GitHub tokens are built here, so no whole one sits in the repository.
var (
	gitHubSecret       = strings.Repeat("a1B2", 9)
	gitHubFineGrained  = "github_pat_" + strings.Repeat("A1b2", 5) + "c3_" + strings.Repeat("d4E5f", 11) + "g6h7"
	gitHubTokenSamples = []string{"ghp_" + gitHubSecret, "gho_" + gitHubSecret, "ghu_" + gitHubSecret, "ghs_" + gitHubSecret, "ghr_" + gitHubSecret, gitHubFineGrained}
)

func TestReplaceGitHubTokens(t *testing.T) {
	mark := func(path string) string { return path + "<token>" }

	for _, token := range gitHubTokenSamples {
		for input, want := range map[string]string{
			token:                                     "<token>",
			"push failed with " + token + ", retry":   "push failed with <token>, retry",
			"githubpat=" + token + "&x=1":             "githubpat=<token>&x=1",
			"Authorization: token " + token:           "Authorization: token <token>",
			"/repos?access=" + token + "#frag":        "/repos?access=<token>#frag",
			`{"auth":"` + token + `"}`:                `{"auth":"<token>"}`,
			"GITHUB_TOKEN=" + token + "\nNEXT=keep-1": "GITHUB_TOKEN=<token>\nNEXT=keep-1",
			"/search?q=token%20" + token + "&x=1":     "/search?q=token%20<token>&x=1",
			"next=x-access-token%3A" + token + "%40":  "next=x-access-token%3A<token>%40",
		} {
			if got := ReplaceServiceTokens(input, mark); got != want {
				t.Errorf("ReplaceServiceTokens(%q) = %q, want %q", input, got, want)
			}
		}
	}

	for _, text := range []string{
		"ghp_", "ghp_abc", "ghost_story", "ghp_" + strings.Repeat("a", 29), "laughs_" + gitHubSecret, "my_ghp_" + gitHubSecret,
		"github_pat_" + strings.Repeat("a", 82), "github_pat_" + strings.Repeat("a", 22) + "_" + strings.Repeat("b", 49), "GHP_" + gitHubSecret,
		"q=%zzghp_" + gitHubSecret,
	} {
		if got := ReplaceServiceTokens(text, mark); got != text {
			t.Errorf("ReplaceServiceTokens(%q) = %q, want it unchanged", text, got)
		}
	}
}

func TestStripTerminalCodes(t *testing.T) {
	for _, test := range [][2]string{
		{"\x1b[1m\x1b[32m🚀 AdminForth\x1b[0m  Bundling", "🚀 AdminForth  Bundling"},
		{"line one\nline\ttwo\a", "line one\nline\ttwo"},
		{"plain text", "plain text"},
	} {
		if got := StripTerminalCodes(test[0]); got != test[1] {
			t.Errorf("StripTerminalCodes(%q) = %q, want %q", test[0], got, test[1])
		}
	}
}
