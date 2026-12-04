package services

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/devforth/exceptic/internal/fixtures"
)

// TestDocsAgentCommands: docs/mcp.md shows the commands the MCP page and the
// setup prompt give, for the example server.
func TestDocsAgentCommands(t *testing.T) {
	content, err := os.ReadFile(filepath.Join(fixtures.Root(), "docs", "mcp.md"))

	if err != nil {
		t.Fatal(err)
	}

	const name, endpoint = "exceptic", "https://errors.example.com/mcp"

	document := strings.ReplaceAll(string(content), " \\\n  ", " ")
	commands := []string{claudeCommand(name, endpoint), codexCommand(name, endpoint)}

	for line := range strings.Lines(setupPrompt(name, endpoint, "<token>")) {
		line = strings.TrimSpace(line)

		if command, ok := strings.CutPrefix(line, "- Claude Code: "); ok {
			commands = append(commands, command)
		}

		if strings.HasPrefix(line, "[mcp_servers.") || strings.HasPrefix(line, "url = ") || strings.HasPrefix(line, "http_headers = ") {
			commands = append(commands, line)
		}
	}

	if len(commands) != 6 {
		t.Fatalf("found %d commands in the setup prompt", len(commands))
	}

	for _, command := range commands {
		if !strings.Contains(document, command) {
			t.Errorf("docs/mcp.md lacks %q", command)
		}
	}
}

// TestDocsSDKSetups: the setup code docs/sdk.md and the README show is the
// setup page's, for the example DSN.
func TestDocsSDKSetups(t *testing.T) {
	languages := map[string]string{"node": "js", "browser": "js", "python": "python"}
	setups := SDKSetups("https://<key>@errors.example.com/<project id>")

	for _, setup := range setups {
		language, ok := languages[setup.Platform]

		if !ok {
			continue
		}

		block := fmt.Sprintf("```sh\n%s\n```\n\n%s\n\n```%s\n%s\n```\n", setup.Install, setup.Where, language, setup.Init)
		fixtures.DocBlock(t, "docs/sdk.md", "sdk-"+setup.Platform, block)

		if setup.Platform == "node" {
			fixtures.DocBlock(t, "README.md", "readme-node", fmt.Sprintf("```js\n%s\n```\n", setup.Init))
		}
	}
}
