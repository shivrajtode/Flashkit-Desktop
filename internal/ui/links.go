package ui

import (
	"fmt"
	"os/exec"
	"runtime"
	"strings"
)

// CreditLink is one row of the Settings > Credits section: a label and
// the URL it opens. Developer and Version rows carry no URL.
type CreditLink struct {
	Label string
	Text  string // shown in mono; the URL when URL is set
	URL   string // empty for plain-text rows
}

// Credits is the author block shown in Settings > Credits and in
// README.md. No other credits are listed anywhere in the app.
var Credits = []CreditLink{
	{Label: "Developer", Text: "Shivraj Tode"},
	{Label: "GitHub", Text: "https://github.com/shivrajtode", URL: "https://github.com/shivrajtode"},
	{Label: "Telegram Updates", Text: "https://t.me/shivrajtode", URL: "https://t.me/shivrajtode"},
	{Label: "Telegram Discussion", Text: "https://t.me/shivrajtodechat", URL: "https://t.me/shivrajtodechat"},
	{Label: "Telegram Profile", Text: "https://t.me/Shivraj_editx", URL: "https://t.me/Shivraj_editx"},
	{Label: "Version", Text: "v1.3.0"},
}

// openURLCommand builds the OS command that opens url in the default
// browser. It is split out from OpenURL so tests can check the command
// without launching a browser.
func openURLCommand(url string) (*exec.Cmd, error) {
	if !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://") {
		return nil, fmt.Errorf("only http(s) links can be opened: %q", url)
	}
	switch runtime.GOOS {
	case "windows":
		// rundll32 url.dll,FileProtocolHandler <url> is the standard
		// no-console way to open a link on Windows.
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", url), nil
	case "darwin":
		return exec.Command("open", url), nil
	default:
		return exec.Command("xdg-open", url), nil
	}
}

// OpenURL opens url in the default browser. It returns an error for
// non-http(s) URLs or when the opener cannot be started; it never
// blocks waiting for the browser.
func OpenURL(url string) error {
	cmd, err := openURLCommand(url)
	if err != nil {
		return err
	}
	return cmd.Start()
}
