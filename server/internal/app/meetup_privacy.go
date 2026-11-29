package app

import (
	"errors"
	"strings"
)

// forgetOwner clears both encrypted copies, including a closed poll snapshot.
func (m *meetupManager) forgetOwner(owner string) (int, error) {
	m.calendarMu.Lock()
	defer m.calendarMu.Unlock()
	if m.groups == nil || m.groups.store == nil {
		return 0, errors.New("group storage unavailable")
	}
	polls := map[string]bool{}
	for _, meeting := range m.store.List() {
		for _, raw := range []string{meeting.PollID, meeting.RSVPPollID} {
			_, id, ok := strings.Cut(raw, ":")
			if ok && id != "" {
				polls[id] = meeting.Organizer == owner
			}
		}
	}
	n, err := m.groups.store.ForgetMeetupPollData(owner, polls)
	if err != nil {
		return 0, err
	}
	count, err := m.store.DeleteOwner(owner)
	return n + count, err
}
