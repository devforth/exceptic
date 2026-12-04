package services

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/devforth/exceptic/internal/notify"
	"github.com/devforth/exceptic/internal/platform/config"
	"github.com/devforth/exceptic/internal/storage/store"
)

// ConnectionChange is what a save sets on a connection; a nil field keeps
// the stored value (a new connection's: New).
type ConnectionChange struct {
	// Type and DestinationID (an email connection's confirmed address) are a new connection's.
	Type          string
	DestinationID string
	Name          *string
	// AllProjects not given follows ProjectIDs when they are: an empty list is every project.
	AllProjects      *bool
	ProjectIDs       *[]int
	Levels           *[]string
	Active           *bool
	IncludeIssueLink *bool
	Chat             ChatTokens
}

// ChatTokens are the tokens of a chat; an empty one keeps the stored token.
type ChatTokens struct {
	BotToken      string
	ChatID        string
	WebhookURL    string
	SlackBotToken string
	SlackChannel  string
}

// Save applies change to connection and stores it, choosing among the
// projects of access (a connection outside it is ErrHidden; what the viewer
// may not choose or an unconfirmed address a Refusal): a new one when its
// ID is empty (an email connection needs the DestinationID of a confirmed
// address), the stored one otherwise (an empty chat token keeps the stored one).
func (service *Connections) Save(ctx context.Context, access store.Access, change ConnectionChange, connection store.Connection) (SavedConnection, error) {
	isNew := connection.ID == ""

	if !isNew && !Visible(access, connection) {
		return SavedConnection{}, Hidden("connection", connection.ID)
	}

	if isNew {
		connection = service.New(strings.TrimSpace(change.Type), access)
	}

	problems := applyConnectionChange(change, &connection, access.Visible(service.projects.List()))
	// What the viewer may not choose, and what the stored records refuse.
	forbidden, conflicts := Problems{}, Problems{}

	if connection.AllProjects && !access.All() {
		forbidden["projects"] = "Only someone with access to all projects can choose all projects."
	}

	result := SavedConnection{Connection: connection, Problems: problems}

	var chat chatSecret

	if available, reason := service.notifications.ChannelAvailable(connection.Type); isNew && !available {
		problems["type"] = "This type is not available: " + reason + "."
	}

	formValid := len(problems) == 0 && len(forbidden) == 0

	switch {
	case isNew && connection.Type == config.ChannelEmail:
		// The address must have been confirmed first (Verification.StartEmail, Verification.ConfirmCode).
		destination, err := emailDestination(ctx, service.store, change.DestinationID)

		if err != nil || !destination.Verified {
			conflicts["email"] = confirmFirst
		} else {
			connection.DestinationID, connection.Address, connection.Verified = destination.ID, destination.Address, true
			chat.Key = destination.Address
		}
	case isNew:
		chat = readChatSecret(change.Chat, service.factory, connection.Type, "", formValid)
		maps.Copy(problems, chat.Problems)
	default:
		chat = readChatSecret(change.Chat, service.factory, connection.Type, connection.Secret, formValid)
		maps.Copy(problems, chat.Problems)

		if connection.Active && !connection.Verified {
			conflicts["active"] = confirmFirst
		}
	}

	result.Connection = connection

	switch {
	case len(forbidden) > 0:
		maps.Copy(problems, forbidden)

		return result, Refusal{Kind: ErrForbidden, Problems: problems}
	case len(conflicts) > 0:
		maps.Copy(problems, conflicts)

		return result, Refusal{Kind: ErrConflict, Problems: problems}
	}

	// One connection per address or chat; a replaced token must not point
	// to a chat another connection uses.
	duplicate, err := service.findDuplicate(ctx, access, connection.Type, chat.Key, connection.ID)

	if err != nil {
		return result, err
	}

	if duplicate != nil {
		problems["duplicate"] = "already added"
		result.Duplicate = duplicate
	}

	if len(problems) > 0 {
		return result, nil
	}

	if connection.Name == "" {
		connection.Name = service.defaultName(ctx, connection, cmp.Or(chat.Secret, connection.Secret))
	}

	if isNew {
		connection.ID, err = service.create(ctx, connection, chat.Secret)
	} else {
		err = service.update(ctx, connection, chat.Secret)
	}

	result.Connection = connection

	return result, err
}

// confirmFirst refuses an unconfirmed address what needs a confirmed one.
const confirmFirst = "Confirm the email address first."

// ChatSettings are what a chat test sends with: the form's values before they are saved.
type ChatSettings struct {
	Type, Name       string
	IncludeIssueLink bool
	Chat             ChatTokens
}

// TestChat sends a test message with chat settings before they are saved.
// existing is the stored connection, if any: an empty token keeps its stored one.
func (service *Connections) TestChat(ctx context.Context, settings ChatSettings, existing store.Connection) ChatTest {
	channelType := settings.Type

	if channelType != config.ChannelTelegram && channelType != config.ChannelSlack {
		return ChatTest{Message: "Choose Telegram or Slack."}
	}

	secret := readChatSecret(settings.Chat, service.factory, channelType, existing.Secret, true)

	if len(secret.Problems) > 0 {
		problems := slices.Sorted(maps.Values(secret.Problems))

		return ChatTest{Message: strings.Join(problems, " ")}
	}

	name := cmp.Or(strings.TrimSpace(settings.Name), existing.Name, "new connection")
	connection := store.Connection{Type: channelType, Name: name, Secret: secret.Secret, HideIssueLink: !settings.IncludeIssueLink}

	if err := service.sendTest(ctx, connection); err != nil {
		return ChatTest{Message: "Not delivered: " + err.Error()}
	}

	return ChatTest{Sent: true, Message: "Test message sent: check the chat."}
}

// SendTest sends a test message to a saved connection. An unconfirmed
// address gets nothing beyond its code (store.ErrNotVerified).
func (service *Connections) SendTest(ctx context.Context, connection store.Connection) error {
	if !connection.Verified {
		return store.ErrNotVerified
	}

	return service.sendTest(ctx, connection)
}

func (service *Connections) sendTest(ctx context.Context, connection store.Connection) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)

	defer cancel()

	return service.factory.SendTest(ctx, connection, service.notifications.PublicURL)
}

var (
	telegramTokenRe = anchored(config.TelegramTokenPattern)
	telegramChatRe  = anchored(config.TelegramChatPattern)
	slackTokenRe    = anchored(config.SlackTokenPattern)
	slackChannelRe  = anchored(config.SlackChannelPattern)
)

// anchored matches the whole value, as a pattern attribute does.
func anchored(pattern string) *regexp.Regexp { return regexp.MustCompile(`^(?:` + pattern + `)$`) }

// applyConnectionChange applies the rule fields (name, projects, levels,
// active, issue link) of change to connection and checks every value, the
// stored ones it keeps too; projects are those that may be chosen, others are left out.
func applyConnectionChange(change ConnectionChange, connection *store.Connection, projects config.Projects) Problems {
	problems := Problems{}

	// An empty name is filled in on save (see Connections.defaultName).
	connection.Name = strings.TrimSpace(keepOr(change.Name, connection.Name))

	if len([]rune(connection.Name)) > config.MaxConnectionName {
		problems["name"] = fmt.Sprintf("Enter a name of up to %d characters, or leave it empty.", config.MaxConnectionName)
	}

	chosen := keepOr(change.ProjectIDs, connection.ProjectIDs)
	connection.AllProjects = keepOr(change.AllProjects, connection.AllProjects)

	if change.AllProjects == nil && change.ProjectIDs != nil {
		connection.AllProjects = len(chosen) == 0
	}

	connection.ProjectIDs = nil

	if !connection.AllProjects {
		for _, projectID := range chosen {
			if _, ok := projects.ByID(projectID); ok {
				connection.ProjectIDs = append(connection.ProjectIDs, projectID)
			}
		}

		if len(connection.ProjectIDs) == 0 {
			problems["projects"] = "Select at least one project, or all projects."
		}
	}

	levels := keepOr(change.Levels, connection.Levels)
	connection.Levels = nil

	for _, level := range config.Levels {
		if slices.Contains(levels, level) {
			connection.Levels = append(connection.Levels, level)
		}
	}

	if len(connection.Levels) == 0 {
		problems["levels"] = "Select at least one level."
	}

	connection.Active = keepOr(change.Active, connection.Active)
	connection.HideIssueLink = !keepOr(change.IncludeIssueLink, !connection.HideIssueLink)

	return problems
}

// chatSecret is what readChatSecret read from the tokens.
type chatSecret struct {
	// Secret is the encrypted tokens, to store; empty when the change has problems.
	Secret string
	// Key is the chat's identity (what services.Connections compares to find
	// duplicates); empty when the change has problems.
	Key string
	// Problems are the field errors of the chat fields.
	Problems Problems
}

// readChatSecret reads the tokens of a chat. existing is the stored secret:
// an empty token keeps its value. formValid tells whether the rest of the
// change is valid: only then is the secret encrypted and its key given,
// since a change with problems is neither saved nor compared.
func readChatSecret(given ChatTokens, factory notify.Factory, channelType, existing string, formValid bool) chatSecret {
	var (
		tokens  any
		key     string
		changed bool // a chat field was filled in; otherwise the stored secret stays as it is
	)

	result := chatSecret{Problems: Problems{}}

	switch channelType {
	case config.ChannelTelegram:
		var telegram notify.TelegramSecret

		if existing != "" {
			_ = factory.DecryptSecret(existing, &telegram)
		}

		if value := strings.TrimSpace(given.BotToken); value != "" {
			telegram.BotToken, changed = value, true
		}

		if value := strings.TrimSpace(given.ChatID); value != "" {
			telegram.ChatID, changed = value, true
		}

		if !telegramTokenRe.MatchString(telegram.BotToken) {
			result.Problems["bot_token"] = "Enter the bot token from @BotFather (like 123456:ABC-...)."
		}

		if !telegramChatRe.MatchString(telegram.ChatID) {
			result.Problems["chat_id"] = "Enter the chat ID (a number, negative for groups) or @channelname."
		}

		tokens, key = telegram, telegram.ChatID
	case config.ChannelSlack:
		var slack notify.SlackSecret

		if existing != "" {
			_ = factory.DecryptSecret(existing, &slack)
		}

		webhook := strings.TrimSpace(given.WebhookURL)
		botToken := strings.TrimSpace(given.SlackBotToken)
		channel := strings.TrimSpace(given.SlackChannel)

		// A new webhook alone replaces a stored bot (a channel sent with it is dropped), a new bot token alone a stored webhook.
		switch {
		case webhook != "" && botToken == "":
			slack.BotToken, slack.Channel, channel = "", "", ""
		case botToken != "" && webhook == "":
			slack.WebhookURL = ""
		}

		for _, field := range []struct {
			value  string
			target *string
		}{{webhook, &slack.WebhookURL}, {botToken, &slack.BotToken}, {channel, &slack.Channel}} {
			if field.value != "" {
				*field.target, changed = field.value, true
			}
		}

		// A webhook, or a bot and its channel; the bot also sends the prompt.
		switch {
		case slack.WebhookURL == "" && slack.BotToken == "" && slack.Channel == "":
			result.Problems["webhook_url"] = "Enter the incoming webhook URL, or a bot token and a channel."
		case slack.WebhookURL != "" && config.CheckHTTPURL(slack.WebhookURL) != nil:
			result.Problems["webhook_url"] = "Enter the incoming webhook URL (https://hooks.slack.com/services/...)."
		}

		if (slack.BotToken != "" || slack.Channel != "") && !slackTokenRe.MatchString(slack.BotToken) {
			result.Problems["slack_bot_token"] = "Enter the Bot User OAuth Token (xoxb-...) from OAuth & Permissions."
		}

		if slack.BotToken != "" && !slackChannelRe.MatchString(slack.Channel) {
			result.Problems["slack_channel"] = "Enter the channel ID (like C0123456789, in the channel details) the bot is invited to."
		}

		tokens, key = slack, slack.Key()
	default:
		return result
	}

	if !formValid || len(result.Problems) > 0 {
		return result
	}

	// Encrypting again would give another ciphertext (a random nonce) and a needless write.
	if !changed && existing != "" {
		result.Secret, result.Key = existing, key

		return result
	}

	encrypted, err := factory.EncryptSecret(tokens)

	if err != nil {
		result.Problems["type"] = "Cannot store the token: " + err.Error()
	}

	result.Secret, result.Key = encrypted, key

	return result
}
