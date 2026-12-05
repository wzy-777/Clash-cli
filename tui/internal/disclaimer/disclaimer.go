package disclaimer

import (
	"bufio"
	"fmt"
	"io"
	"strings"

	"github.com/wzy-777/Clash-cli/tui/internal/i18n"
)

const Version = 1

type Prompter struct {
	In       io.Reader
	Out      io.Writer
	Language i18n.Language
}

func (p Prompter) Ask() bool {
	if p.In == nil || p.Out == nil {
		return false
	}
	fmt.Fprintln(p.Out, i18n.T(p.Language, "Clash CLI disclaimer"))
	fmt.Fprintln(p.Out)
	for _, paragraph := range []string{
		`Before using Clash CLI ("the Software"), read this statement carefully. Continuing means you have read and understood it. If you do not agree, exit now.`,
		"Clash CLI is an open-source network proxy client built on the Clash.Meta (mihomo) core. It provides local configuration and routing tools only, and no proxy server, node, subscription, or network access service.",
		"You are responsible for complying with the law where you live and for everything you do with the Software. Subscriptions, configurations, rule sets, scripts, and external links come from third parties and are not reviewed or guaranteed.",
		"The Software is provided as is, without warranty. It does not collect or upload your subscription URLs, node details, configurations, visited sites, connection records, traffic content, or logs.",
		"The Software is licensed under GPL-3.0. This statement adds no term beyond that license and does not limit the rights it grants you.",
	} {
		fmt.Fprintln(p.Out, i18n.T(p.Language, paragraph))
		fmt.Fprintln(p.Out)
	}
	fmt.Fprint(p.Out, i18n.T(p.Language, `Type "agree" and press Enter to accept, or press Enter to exit: `))
	scanner := bufio.NewScanner(p.In)
	if !scanner.Scan() {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(scanner.Text()), "agree")
}
