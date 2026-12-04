package grouping

import (
	"strings"
	"testing"

	"github.com/devforth/exceptic/internal/fixtures"
)

// TestDocsFingerprintVariables: docs/sdk.md's table of the fingerprint
// variables is fingerprintVariables.
func TestDocsFingerprintVariables(t *testing.T) {
	var table strings.Builder

	table.WriteString("| Variable | Value |\n|---|---|\n| `{{ default }}` | the usual grouping |\n")

	for _, variable := range fingerprintVariables {
		names := make([]string, len(variable.Names))

		for index, name := range variable.Names {
			names[index] = "`{{ " + name + " }}`"
		}

		meaning := variable.Meaning

		if variable.Normalized {
			meaning += ", numbers ignored"
		}

		table.WriteString("| " + strings.Join(names, ", ") + " | " + meaning + " |\n")
	}

	table.WriteString("| `{{ tags.NAME }}` | a tag, e.g. `{{ tags.tenant }}` |\n")
	fixtures.DocBlock(t, "docs/sdk.md", "fingerprint-variables", table.String())
}
