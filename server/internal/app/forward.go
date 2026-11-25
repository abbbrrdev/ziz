package app

import (
	"regexp"
	"strings"
)

// explicitForwardMarker recognizes a forward typed by the person, for
// channels that carry no native "this message was forwarded" flag:
// iMessage (AppleScript/Messages has no such metadata) and the mobile app's
// own chat input. Telegram (forward_origin) and personal WhatsApp
// (ContextInfo.IsForwarded) signal a forward in their own protocol instead —
// see incomingForwarded below, and internal/telegram and server/whatsapp.
// The marker mirrors how forwarded emails and messages already look in the
// wild ("Fwd: …", "Переслано: …"), so it is something a person would
// naturally type, not an invented command.
var explicitForwardMarker = regexp.MustCompile(`(?is)^\s*(?:fwd|fw|переслано|пересылаю|форвард)\s*:\s*(.+)$`)

// explicitForwardText reports the content after an explicit forward marker,
// if the message starts with one. An empty remainder ("Fwd:" with nothing
// after it) is not a match — there is nothing to understand.
func explicitForwardText(text string) (string, bool) {
	m := explicitForwardMarker.FindStringSubmatch(text)
	if m == nil {
		return "", false
	}
	content := strings.TrimSpace(m[1])
	if content == "" {
		return "", false
	}
	return content, true
}

// incomingForwarded handles a message a channel's own protocol marked as
// forwarded, or whose explicit marker a channel without that signal already
// stripped (see explicitForwardText and processIncomingText). It mirrors
// incomingLocation/incomingVoice: check the allow-list, then queue the RAW
// forwarded text (dispatchForwarded, not dispatchSystem) so a forwarded
// invitation or request is never mistaken for the person's own direct ask
// (requirement: forwarded content is information to react to, not
// pre-authorization for any action with a confirmation step — booking,
// sending, buying, …). The wrapping into agent.ForwardedNote happens once
// per worker batch, not once per call here — see buildUserText in
// dispatcher.go — so several forwards in a row, or a forward immediately
// followed by the person's own comment, still read as one note and get one
// reply.
//
// An attachment with no text (a forwarded photo/voice/document with an
// empty caption) never reaches this function — those keep their ordinary
// handling upstream (incomingPhoto/incomingVoice/…), since there is no text
// to interpret as an invitation, a deadline or a meeting proposal.
func (a *app) incomingForwarded(d *dispatcher, r router, handle, text string, identities ...string) {
	text = strings.TrimSpace(text)
	if text == "" || !a.allowed(d, r, handle, text, identities) {
		return
	}
	a.log.Info("message", "channel", "forwarded", "from", handle, "text", trim(text, 80))
	d.dispatchForwarded(handle, handle, text)
}
