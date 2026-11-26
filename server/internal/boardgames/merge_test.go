package boardgames

import "testing"

func TestMergeCombinesPageAndPollVotesPerOption(t *testing.T) {
	m := Meetup{Options: []Option{{ID: "fri", Label: "Пятница"}, {ID: "sat", Label: "Субсота"}}}
	guests := []GuestAnswer{
		{Name: "Аян", OptionIDs: []string{"fri", "sat"}},
		{Name: "Дана", OptionIDs: []string{"fri"}, CanHost: true, HostNote: "у меня, Кабанбай батыра 10"},
	}
	// Poll order mirrors m.Options: index 0 = fri, index 1 = sat.
	s := Merge(m, []int{3, 1}, 4, guests)
	if s.Totals[0].Total() != 5 { // 2 page + 3 poll
		t.Fatalf("fri total = %d, want 5", s.Totals[0].Total())
	}
	if s.Totals[1].Total() != 2 { // 1 page + 1 poll
		t.Fatalf("sat total = %d, want 2", s.Totals[1].Total())
	}
	if len(s.Totals[0].PageNames) != 2 || s.Totals[0].PageNames[0] != "Аян" {
		t.Fatalf("page names for fri: %#v", s.Totals[0].PageNames)
	}
	if s.Respondents != 6 { // 2 page guests + 4 poll voters, not deduped across channels
		t.Fatalf("respondents = %d, want 6", s.Respondents)
	}
	if len(s.HostOffers) != 1 || s.HostOffers[0].Name != "Дана" || s.HostOffers[0].Note == "" {
		t.Fatalf("host offers = %#v", s.HostOffers)
	}
}

func TestMergeWithoutAPollOrWithoutAPage(t *testing.T) {
	m := Meetup{Options: []Option{{ID: "fri", Label: "Пятница"}}}
	onlyPage := Merge(m, nil, 0, []GuestAnswer{{Name: "Аян", OptionIDs: []string{"fri"}}})
	if onlyPage.Totals[0].Total() != 1 || onlyPage.Respondents != 1 {
		t.Fatalf("page-only summary: %#v", onlyPage)
	}
	onlyPoll := Merge(m, []int{5}, 5, nil)
	if onlyPoll.Totals[0].Total() != 5 || onlyPoll.Respondents != 5 || len(onlyPoll.HostOffers) != 0 {
		t.Fatalf("poll-only summary: %#v", onlyPoll)
	}
}

func TestMergeIgnoresUnknownOptionID(t *testing.T) {
	m := Meetup{Options: []Option{{ID: "fri", Label: "Пятница"}}}
	s := Merge(m, nil, 0, []GuestAnswer{{Name: "Аян", OptionIDs: []string{"stale-option"}}})
	if s.Totals[0].Total() != 0 {
		t.Fatalf("a stale/unknown option id must not be tallied: %#v", s.Totals)
	}
}
