package notify

import (
	"encoding/json"
	"fmt"
	"html"
	"strconv"
	"strings"
	"time"

	"github.com/devforth/exceptic/internal/agentprompt"
	"github.com/devforth/exceptic/internal/platform/config"
	"github.com/devforth/exceptic/internal/platform/textutil"
)

// Wording shared by every channel; email's long format is in email.go.

func (kind Kind) label() string {
	switch kind {
	case Regression:
		return "Regression"
	case Test:
		return "Test message"
	default:
		return "New issue"
	}
}

// details is the second line of a short message: where and in which environment.
func (notification Notification) details() string {
	var parts []string

	for _, part := range []string{notification.Culprit, notification.Environment, notification.Release} {
		if part != "" {
			parts = append(parts, part)
		}
	}

	return strings.Join(parts, " · ")
}

// mcpReference is a short, copyable request an agent can use without the
// attached prompt (see agentprompt.MCPReference); none for a test message.
// It works even when the panel's links are hidden.
func mcpReference(appName string, notification Notification) string {
	if notification.IssueID == "" || notification.Kind == Test {
		return ""
	}

	return agentprompt.MCPReference(appNameOr(appName), notification.IssueID)
}

// appNameOr is APP_NAME as channels got it, or the default for channels
// built without it.
func appNameOr(appName string) string {
	if appName == "" {
		return config.DefaultAppName
	}

	return appName
}

func (summary Summary) heading() string {
	issues := "issues"

	if summary.Count == 1 {
		issues = "issue"
	}

	heading := fmt.Sprintf("%d more %s in the last %s", summary.Count, issues, config.HumanDuration(summary.Window.Round(time.Second)))

	if summary.Project != "" {
		heading = summary.Project + ": " + heading
	}

	return heading
}

// note explains why the issues were not sent one by one.
func (summary Summary) note() string {
	more := summary.Count - len(summary.Items)
	note := "Sent together to avoid flooding the chat."

	if more > 0 {
		note = fmt.Sprintf("…and %d more. %s", more, note)
	}

	return note
}

// chatMarkup is how a chat writes the short formats: bold, code and italic
// around text, block for a line with the chat's copy button, escape for text
// in markup, text for free text, link, icons.
type chatMarkup struct {
	bold, code, block, italic, escape, text func(string) string
	link                                    func(url, text string) string
	levelIcons                              map[string]string // a new issue's icon by level, error's for others
	regressionIcon, summaryIcon, noticeIcon string
}

var telegramMarkup = chatMarkup{
	bold:   func(text string) string { return "<b>" + text + "</b>" },
	code:   func(text string) string { return "<code>" + html.EscapeString(text) + "</code>" },
	block:  func(text string) string { return "<pre>" + html.EscapeString(text) + "</pre>" },
	italic: func(text string) string { return "<i>" + html.EscapeString(text) + "</i>" },
	escape: html.EscapeString, text: html.EscapeString, link: telegramLink,
	levelIcons:     map[string]string{"fatal": "🔴", "error": "🔴", "warning": "🟠", "info": "🔵", "debug": "⚪"},
	regressionIcon: "🔁", summaryIcon: "⚠️", noticeIcon: "ℹ️",
}

var slackMarkup = chatMarkup{
	bold:   func(text string) string { return "*" + text + "*" },
	code:   func(text string) string { return "`" + slackEscape(text) + "`" },
	block:  func(text string) string { return "```" + slackCode(text) + "```" },
	italic: func(text string) string { return "_" + text + "_" },
	escape: slackEscape, text: slackText, link: slackLink,
	levelIcons: map[string]string{
		"fatal": ":red_circle:", "error": ":red_circle:", "warning": ":large_orange_circle:",
		"info": ":large_blue_circle:", "debug": ":white_circle:",
	},
	regressionIcon: ":repeat:", summaryIcon: ":warning:", noticeIcon: ":information_source:",
}

// alertLines are the message of a new issue, a regression or a test.
func alertLines(markup chatMarkup, appName string, notification Notification) []string {
	icon, known := markup.levelIcons[notification.Level]

	if !known {
		icon = markup.levelIcons["error"]
	}

	if notification.Kind == Regression {
		icon = markup.regressionIcon
	}

	lines := []string{
		icon + " " + markup.bold(notification.Kind.label()) + " in " + markup.code(notification.Project) + " · " + markup.escape(notification.Level),
		markup.bold(markup.link(notification.IssueURL, textutil.Shorten(notification.Title, titleLength))),
	}

	// Capped so the text fits a Telegram file caption (1024 characters).
	if details := notification.details(); details != "" {
		lines = append(lines, markup.text(textutil.Shorten(details, detailsLength)))
	}

	if reference := mcpReference(appName, notification); reference != "" {
		lines = append(lines, markup.block(reference))
	}

	return lines
}

// summaryLines list a summary's issues, each a numbered block with its MCP
// request under it, an empty line between.
func summaryLines(markup chatMarkup, appName string, summary Summary) []string {
	lines := []string{markup.summaryIcon + " " + markup.bold(markup.escape(summary.heading()))}

	for index, item := range summary.Items {
		lines = append(lines, "", markup.bold(strconv.Itoa(index+1)+".")+" "+markup.code(item.Project)+" "+markup.link(item.IssueURL, textutil.Shorten(item.Title, shortTitleLength)))

		if reference := mcpReference(appName, item); reference != "" {
			lines = append(lines, markup.block(reference))
		}
	}

	return append(lines, "", markup.italic(summary.note()))
}

// noticeLines are a notice with its table as the chat renders it (none when empty).
func noticeLines(markup chatMarkup, notice Notice, table string) []string {
	lines := []string{markup.noticeIcon + " " + markup.bold(markup.escape(notice.Heading))}

	for _, line := range notice.Lines {
		lines = append(lines, markup.escape(line))
	}

	if table != "" {
		lines = append(lines, table)
	}

	if notice.URL != "" {
		lines = append(lines, markup.link(notice.URL, notice.LinkText))
	}

	return lines
}

// How much of free text a message keeps.
const (
	titleLength      = 300 // the title of the issue a message is about
	shortTitleLength = 150 // a title in a summary list or an email subject
	detailsLength    = 500
	fieldLength      = 200  // environment, release and the short fields of an email
	exceptionLength  = 2000 // an exception value or a message in an email
	breadcrumbLength = 300
)

// Description is what the delivery log shows of an outbox message.
type Description struct {
	Label     string // "New issue", "Regression", "Test message", "Summary" or a notice's label
	ProjectID int
	Project   string // its name when the message was queued
	Title     string // the issue; for a summary, how many issues it covers
	IssueID   string
	Items     []Description // a summary's first issues
	More      int           // issues of a summary not in Items
}

// Describe reads an outbox message (kind "notification", "summary" or
// "notice") for display. A payload that does not parse gives what could be read.
func Describe(kind string, payload []byte) Description {
	if kind == kindNotice {
		var notice Notice

		_ = json.Unmarshal(payload, &notice)

		return Description{Label: notice.Label, Title: notice.Heading}
	}

	if kind == kindSummary {
		var summary Summary

		_ = json.Unmarshal(payload, &summary)

		description := Description{Label: "Summary", Title: summary.heading(), More: max(summary.Count-len(summary.Items), 0)}

		for _, item := range summary.Items {
			description.Items = append(description.Items, describeNotification(item))
		}

		return description
	}

	var notification Notification

	_ = json.Unmarshal(payload, &notification)

	return describeNotification(notification)
}

func describeNotification(notification Notification) Description {
	return Description{
		Label: notification.Kind.label(), ProjectID: notification.ProjectID, Project: notification.Project,
		Title: notification.Title, IssueID: notification.IssueID,
	}
}
