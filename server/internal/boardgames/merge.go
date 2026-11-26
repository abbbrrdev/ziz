package boardgames

// GuestAnswer is the minimal projection app needs from a sites.RSVP for the
// link-page route: which of the meetup's Options this guest can make, and
// whether they offer to host. Defined locally (not importing internal/sites)
// so Merge stays pure and testable without the sites package's HTTP/storage
// machinery.
type GuestAnswer struct {
	Name      string
	OptionIDs []string
	CanHost   bool
	HostNote  string
}

// OptionTally is one evening's combined support: page guests (named) plus
// group-poll voters (anonymous — internal/group's Result never carries
// voter identity, see docs/architecture/group.md).
type OptionTally struct {
	Option    Option
	PageNames []string // page guests who checked this option, in submit order
	PollVotes int      // anonymous group-poll votes for this option
}

// Total is this option's combined support count.
func (t OptionTally) Total() int { return len(t.PageNames) + t.PollVotes }

// HostOffer is one guest's offer to host, from the link page only — a group
// poll has no field for it (задача 50 scope: offering a home is handled by
// ordinary chat in the group-only path, not a poll mechanic).
type HostOffer struct {
	Name, Note string
}

// Summary is what the organizer sees: per-option support and any home
// offers, merged across however many of the two channels (group poll,
// link page) this meetup actually used.
type Summary struct {
	Totals      []OptionTally
	Respondents int // distinct page guests + poll voters; channels aren't deduped against each other
	HostOffers  []HostOffer
}

// Merge combines a meetup's two possible vote sources into one summary.
// pollVotes, if the meetup has a group poll, must be len(m.Options) and in
// the same order — app/boardgames.go creates the poll with m.Options' labels
// in that exact order, so a poll option's index is also its position here.
// pollVoters is the poll's distinct voter count (for Respondents); pass 0
// pollVotes/pollVoters when there is no poll.
func Merge(m Meetup, pollVotes []int, pollVoters int, guests []GuestAnswer) Summary {
	totals := make([]OptionTally, len(m.Options))
	for i, o := range m.Options {
		totals[i].Option = o
		if i < len(pollVotes) {
			totals[i].PollVotes = pollVotes[i]
		}
	}
	index := make(map[string]int, len(m.Options))
	for i, o := range m.Options {
		index[o.ID] = i
	}
	var offers []HostOffer
	for _, g := range guests {
		for _, id := range g.OptionIDs {
			if i, ok := index[id]; ok {
				totals[i].PageNames = append(totals[i].PageNames, g.Name)
			}
		}
		if g.CanHost {
			offers = append(offers, HostOffer{Name: g.Name, Note: g.HostNote})
		}
	}
	return Summary{Totals: totals, Respondents: len(guests) + pollVoters, HostOffers: offers}
}
