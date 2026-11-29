package businessmode

import "context"

// WhatsAppCloudChannel is the future official WhatsApp Business Cloud API
// boundary. No implementation or transport is enabled by business mode yet.
// AccountID must be resolved to an authenticated company by the eventual
// webhook adapter, not supplied by the language model.
type WhatsAppCloudChannel interface {
	SendText(ctx context.Context, accountID, recipientID, text string) error
	SendConfirmation(ctx context.Context, accountID, recipientID, text, confirmationID string) error
}

// WhatsAppCloudMessage is a normalized, verified webhook message. The future
// implementation must verify webhook signatures and map the account before
// dispatching it; this type alone does not perform verification.
type WhatsAppCloudMessage struct {
	AccountID      string
	SenderID       string
	MessageID      string
	Text           string
	ConfirmationID string
}
