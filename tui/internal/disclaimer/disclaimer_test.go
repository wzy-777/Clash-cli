package disclaimer

import (
	"bytes"
	"strings"
	"testing"

	"github.com/wzy-777/Clash-cli/tui/internal/i18n"
)

func TestPrompterAcceptsAgree(t *testing.T) {
	var output bytes.Buffer
	prompter := Prompter{In: strings.NewReader("agree\n"), Out: &output, Language: i18n.English}
	if !prompter.Ask() {
		t.Fatal("agree was declined")
	}
	if !strings.Contains(output.String(), "Clash CLI disclaimer") {
		t.Fatalf("output = %q", output.String())
	}
}

func TestPrompterDeclinesAnythingElse(t *testing.T) {
	for _, input := range []string{"no\n", "\n", ""} {
		var output bytes.Buffer
		prompter := Prompter{In: strings.NewReader(input), Out: &output, Language: i18n.English}
		if prompter.Ask() {
			t.Fatalf("%q was accepted", input)
		}
	}
}

func TestPrompterLocalizes(t *testing.T) {
	var output bytes.Buffer
	prompter := Prompter{In: strings.NewReader("agree\n"), Out: &output, Language: i18n.Chinese}
	if !prompter.Ask() {
		t.Fatal("agree was declined")
	}
	if !strings.Contains(output.String(), "免责声明") {
		t.Fatalf("output = %q", output.String())
	}
}
