package grouping

import (
	"cmp"
	"regexp"
	"slices"
	"strings"

	"github.com/devforth/exceptic/internal/platform/config"
	"github.com/devforth/exceptic/internal/sentry"
)

// variableRe is a fingerprint value that is one variable, as Sentry reads
// it: a variable inside other text stays as written.
var variableRe = regexp.MustCompile(`^\{\{\s*(\S+)\s*\}\}$`)

// fingerprintValue is an SDK fingerprint value with its variable
// ("{{ error.type }}", "{{ tags.tenant }}") replaced by the event's value,
// "<no-…>" when the event has none; an unknown variable stays as written.
// The variables are those of Sentry's Fingerprint Rules (docs/sdk.md).
func fingerprintValue(event *sentry.Event, messages *eventMessages, value string) string {
	match := variableRe.FindStringSubmatch(value)

	if match == nil {
		if messages.has(value) {
			return NormalizeMessage(value)
		}

		return value
	}

	name := match[1]

	if tag, ok := strings.CutPrefix(name, "tags."); ok {
		if resolved := tagValue(event, tag); resolved != "" {
			return resolved
		}

		return "<no-value-for-tag-" + tag + ">"
	}

	index := slices.IndexFunc(fingerprintVariables, func(variable fingerprintVariable) bool {
		return slices.Contains(variable.Names, name)
	})

	if index < 0 {
		return value
	}

	known := fingerprintVariables[index]
	resolved := known.Value(event)

	switch {
	case resolved == "":
		return known.Placeholder
	case known.Normalized:
		return NormalizeMessage(resolved)
	}

	return resolved
}

// fingerprintVariable is a variable of Sentry's Fingerprint Rules besides
// {{ default }} and {{ tags.NAME }}; docs/sdk.md's table is generated from them.
type fingerprintVariable struct {
	Names       []string // the name and its aliases
	Meaning     string
	Placeholder string // the value when the event has none
	Normalized  bool   // numbers and IDs ignored, as in messages
	Value       func(event *sentry.Event) string
}

var fingerprintVariables = []fingerprintVariable{
	{Names: []string{"error.type", "type"}, Meaning: "the error's type", Placeholder: "<no-type>",
		Value: func(event *sentry.Event) string { return mainException(event).Type }},
	{Names: []string{"error.value", "value"}, Meaning: "the error's text", Placeholder: "<no-value>", Normalized: true,
		Value: func(event *sentry.Event) string { return mainException(event).Value }},
	{Names: []string{"message"}, Meaning: "the message", Placeholder: "<no-message>", Normalized: true,
		Value: func(event *sentry.Event) string {
			return cmp.Or(string(event.Message), mainException(event).Value)
		}},
	{Names: []string{"transaction"}, Meaning: "the event's transaction", Placeholder: "<no-transaction>",
		Value: func(event *sentry.Event) string { return event.Transaction }},
	{Names: []string{"level"}, Meaning: "the event's level", Placeholder: "<no-level>", Value: eventLevel},
	{Names: []string{"logger"}, Meaning: "the event's logger", Placeholder: "<no-logger>",
		Value: func(event *sentry.Event) string { return event.Logger }},
	{Names: []string{"stack.function", "function"}, Meaning: "the function where it failed", Placeholder: "<no-function>",
		Value: func(event *sentry.Event) string { return crashFrame(event).Function }},
	{Names: []string{"stack.abs_path", "path"}, Meaning: "its file path", Placeholder: "<no-abs-path>",
		Value: func(event *sentry.Event) string {
			frame := crashFrame(event)

			return cmp.Or(frame.AbsPath, frame.Filename)
		}},
	{Names: []string{"stack.filename"}, Meaning: "its file name", Placeholder: "<no-filename>",
		Value: func(event *sentry.Event) string {
			frame := crashFrame(event)

			return cmp.Or(frame.Filename, frame.AbsPath)
		}},
	{Names: []string{"stack.module", "module"}, Meaning: "its module", Placeholder: "<no-module>",
		Value: func(event *sentry.Event) string { return crashFrame(event).Module }},
	{Names: []string{"stack.package", "package"}, Meaning: "its package", Placeholder: "<no-package>",
		Value: func(event *sentry.Event) string { return lastPathSegment(crashFrame(event).Package) }},
}

// tagValue is a tag as Sentry has it when it groups an event: the event's
// fields set or replace some (Relay and the event manager), and release,
// dist, user, filename and function are not kept as sent.
func tagValue(event *sentry.Event, name string) string {
	sent := event.Tags[name]

	switch name {
	case "level":
		return eventLevel(event)
	case "environment":
		return cmp.Or(event.Environment, sent)
	case "logger":
		return cmp.Or(event.Logger, sent)
	case "transaction":
		return cmp.Or(event.Transaction, sent)
	case "server_name":
		return cmp.Or(event.ServerName, sent)
	case "sentry:release":
		return cmp.Or(event.Release, sent)
	case "sentry:dist":
		if event.Release != "" {
			return cmp.Or(event.Dist, sent)
		}
	case "sentry:user":
		return cmp.Or(userTag(event.User), sent)
	case "release", "dist", "user", "filename", "function":
		return ""
	}

	return sent
}

// userTag names the user by the first of id, username, email and IP.
func userTag(user *sentry.User) string {
	if user == nil {
		return ""
	}

	switch {
	case user.ID != "":
		return "id:" + string(user.ID)
	case user.Username != "":
		return "username:" + user.Username
	case user.Email != "":
		return "email:" + user.Email
	case user.IPAddress != "" && user.IPAddress != "{{auto}}":
		return "ip:" + user.IPAddress
	}

	return ""
}

func eventLevel(event *sentry.Event) string {
	return config.EventLevel(event.Level)
}

// eventMessages are the event's message and its errors' texts, which plain
// fingerprint values that equal one group with numbers and IDs ignored; read
// once for all the values.
type eventMessages struct {
	event *sentry.Event
	texts map[string]bool
}

func (messages *eventMessages) has(value string) bool {
	if value == "" {
		return false
	}

	if messages.texts == nil {
		messages.texts = map[string]bool{string(messages.event.Message): true}

		for index := range messages.event.Exception {
			messages.texts[messages.event.Exception[index].Value] = true
		}
	}

	return messages.texts[value]
}

func mainException(event *sentry.Event) sentry.Exception {
	if main := event.MainException(); main != nil {
		return *main
	}

	return sentry.Exception{}
}

// crashFrame is Sentry's crashing frame: the newest in-app frame of the
// outermost error, else its newest frame.
func crashFrame(event *sentry.Event) sentry.Frame {
	stacktrace := mainException(event).Stacktrace

	if stacktrace == nil || len(stacktrace.Frames) == 0 {
		return sentry.Frame{}
	}

	frames := sentry.AppFrames(stacktrace.Frames)

	return frames[len(frames)-1]
}

// culpritFrame is the frame Culprit names: the newest in-app frame of the
// synchronous part of the stack, else its newest frame.
func culpritFrame(event *sentry.Event) sentry.Frame {
	frames := groupingFrames(mainException(event).Stacktrace)

	if len(frames) == 0 {
		return sentry.Frame{}
	}

	return frames[len(frames)-1]
}

func lastPathSegment(path string) string {
	return path[strings.LastIndexAny(path, `/\`)+1:]
}
