package voice

import "time"

// OwnerDecision is bound to the one condition presented to the owner.
type OwnerDecision string

const (
	OwnerAccept      OwnerDecision = "yes"
	OwnerDecline     OwnerDecision = "no"
	OwnerOtherTime   OwnerDecision = "other_time"
	ownerHoldTimeout               = 60 * time.Second
	ownerHoldRepeat                = 15 * time.Second
)

type filteredOwnerHold struct {
	deadline, lastPhrase time.Time
}

func newFilteredOwnerHold(now time.Time) *filteredOwnerHold {
	return &filteredOwnerHold{deadline: now.Add(ownerHoldTimeout), lastPhrase: now}
}
func (h *filteredOwnerHold) expired(now time.Time) bool { return !now.Before(h.deadline) }
func (h *filteredOwnerHold) resolve(now time.Time) bool { return !h.expired(now) }
func (h *filteredOwnerHold) repeat(now time.Time) bool {
	if h.expired(now) || now.Sub(h.lastPhrase) < ownerHoldRepeat {
		return false
	}
	h.lastPhrase = now
	return true
}
func ownerAccepted(lang string) string {
	if lang == "kk" {
		return "Осы шартқа келісемін."
	}
	return "Согласен на это условие."
}
func ownerDeclined(lang string) string {
	if lang == "kk" {
		return "Рақмет, бұл шарт бізге сәйкес келмейді. Сау болыңыз."
	}
	return "Спасибо, это условие нам не подходит. До свидания."
}

func ownerAskOtherTime(lang string) string {
	if lang == "kk" {
		return "Басқа уақыт ұсына аласыз ба?"
	}
	return "Можете предложить другое время?"
}
