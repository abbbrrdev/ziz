package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/calendar"
	"github.com/rauan/ziz/internal/classroom"
	"github.com/rauan/ziz/internal/connector"
	"github.com/rauan/ziz/internal/google"
	"github.com/rauan/ziz/internal/gtasks"
	"github.com/rauan/ziz/internal/outreach"
	"github.com/rauan/ziz/internal/people"
	"github.com/rauan/ziz/internal/recipe"
	"github.com/rauan/ziz/internal/task"
	"github.com/rauan/ziz/internal/ticket"
)

// TestBusinessFacingModulesStayInRussian is "Промпты, часть 2" п.1: text
// the model writes to a third party in Kazakhstan (a business, a florist,
// a voice call's purpose) must explicitly stay in Russian (Kazakh if they
// wrote in Kazakh), regardless of the person's own language — unlike the
// reply to the person, which core.md leaves wide open (any language, no
// closed list).
func TestBusinessFacingModulesStayInRussian(t *testing.T) {
	for _, m := range []struct{ id, want string }{
		{"bookings_outreach", "Write to the business in Russian"},
		{"calls", "Write purpose/allowed in Russian"},
	} {
		if !strings.Contains(moduleTexts[m.id], m.want) {
			t.Fatalf("module %q must explicitly say to write to the business in Russian (got no %q)", m.id, m.want)
		}
	}
	if !strings.Contains(rfqExtractPrompt, "Russian") {
		t.Fatal("rfq_extract's follow-up-to-the-business rule must name Russian explicitly")
	}
	if !strings.Contains(businessDraftPrompt, "Russian") {
		t.Fatal("business_draft's reply-to-the-business rule must name Russian explicitly")
	}
}

// TestElderPersonaStatesExplicitDefaultLanguage is задача part 2 п.1's
// elder-mode carve-out: unlike core.md's open-ended "whatever language the
// last message used", an elder calls in by voice with no typed message to
// detect a language from, so the persona must explicitly default to
// Russian/Kazakh and say to keep it very simple.
func TestElderPersonaStatesExplicitDefaultLanguage(t *testing.T) {
	if !strings.Contains(elderPrompt, "by default Russian, or Kazakh") {
		t.Fatal("elder prompt must explicitly default to Russian/Kazakh, not leave the language open-ended")
	}
	if !strings.Contains(elderPrompt, "simple sentences") {
		t.Fatal("elder prompt must ask for simple language")
	}
}

// TestAllPromptModulesLoadNonEmpty is the "every module loads" check from
// задача: core and every promptModules entry must have read its embedded
// .md file (see mustLoadPrompt — it panics at package init on a read
// error, so a broken embed would already fail every test in this package,
// but this also catches an accidentally emptied-out file).
func TestAllPromptModulesLoadNonEmpty(t *testing.T) {
	if strings.TrimSpace(core) == "" {
		t.Fatal("core prompt is empty")
	}
	if len(promptModules) == 0 {
		t.Fatal("no prompt modules registered")
	}
	seen := map[string]bool{}
	for _, m := range promptModules {
		if seen[m.id] {
			t.Fatalf("duplicate module id %q", m.id)
		}
		seen[m.id] = true
		text, ok := moduleTexts[m.id]
		if !ok || strings.TrimSpace(text) == "" {
			t.Fatalf("module %q (%s) loaded empty", m.id, m.file)
		}
	}
}

// fakeComputers and fakeMyData are minimal stand-ins just so their modules'
// enabled() predicate (a.computer != nil / a.myData != nil) is true —
// nothing here calls their methods.
type fakeComputers struct{}

func (fakeComputers) List(string) []ComputerInfo                                    { return nil }
func (fakeComputers) Start(context.Context, string, string, string, string) error   { return nil }
func (fakeComputers) Stop(string, string) bool                                      { return false }

type fakeMyData struct{}

func (fakeMyData) Summary(context.Context, string) (string, error)       { return "", nil }
func (fakeMyData) Export(context.Context, string) error                  { return nil }
func (fakeMyData) RequestDelete(context.Context, string) (string, error) { return "", nil }
func (fakeMyData) ConfirmDelete(string) bool                             { return false }
func (fakeMyData) Delete(context.Context, string, string) (string, error) {
	return "", nil
}
func (fakeMyData) DeleteDocuments(context.Context, string) (int, error) { return 0, nil }
func (fakeMyData) DeleteSites(context.Context, string) (int, error)     { return 0, nil }

type fakeFlights struct{}

func (fakeFlights) Search(context.Context, string, FlightSearchRequest) (string, error) {
	return "", nil
}

// fullyEnabledAgent wires every promptModule's enabled() predicate to true,
// so staticPrompt(handle) includes core plus all of them, in order — used
// by the module-gating and golden-order tests below.
func fullyEnabledAgent(t *testing.T) *Agent {
	t.Helper()
	a, _ := newTestAgent(t, &scriptedLLM{})
	a.docs = &fakeDocsActions{}
	a.briefingSender = &fakeBriefingSender{}
	a.myData = fakeMyData{}
	a.people = &people.Store{}
	a.places = &fakeFinder{}
	a.google = &google.Service{}
	a.calendar = &calendar.Service{}
	a.gtasks = &gtasks.Client{}
	a.classroom = &classroom.Client{}
	a.platonus = &fakePlatonus{}
	a.tasks, a.taskLocks = &task.Store{}, task.NewLocker()
	a.tickets = &ticket.Store{}
	a.connectors = &connector.Store{}
	a.hasWebSearch = true
	a.flights = fakeFlights{}
	a.watches = &fakeWatchActions{}
	a.helperActions = &fakeHelperActions{}
	a.outreach = &outreach.Service{}
	a.caller = func(context.Context, string, CallRequest) (string, error) { return "", nil }
	a.computer = fakeComputers{}
	a.recipes = &recipe.Store{}
	a.browser = &fakeBrowser{}
	a.ticketonBooking = &fakeTicketonBooking{}
	a.boardgames = &fakeBoardgameActions{}
	return a
}

// TestDisabledModuleStaysOutOfPromptAndTools covers the task's "выключенный
// навык не попадает в промпт и его инструменты не регистрируются": a
// module whose capability was never wired (a.platonus == nil, the default)
// must contribute neither its prompt text nor its tools — platonus_connect
// is unmistakable, it doesn't appear anywhere else.
func TestDisabledModuleStaysOutOfPromptAndTools(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	if strings.Contains(a.staticPrompt("tg:1"), "platonus_connect") {
		t.Fatal("platonus module text must be absent when a.platonus is nil")
	}
	for _, tool := range a.toolsFor("tg:1") {
		if tool.Name == "platonus_connect" {
			t.Fatal("platonus_connect must not be offered to the model when a.platonus is nil")
		}
	}

	a.SetPlatonus(&fakePlatonus{})
	if !strings.Contains(a.staticPrompt("tg:1"), "platonus_connect") {
		t.Fatal("platonus module text must appear once a.platonus is set")
	}
	found := false
	for _, tool := range a.toolsFor("tg:1") {
		if tool.Name == "platonus_connect" {
			found = true
		}
	}
	if !found {
		t.Fatal("platonus_connect must be offered to the model once a.platonus is set")
	}
}

// TestSkillGateDisablesModuleEvenWhenGloballyAvailable is the mobileapi
// half of the same requirement: a module can be available server-wide
// (ZIZ_* flag / wiring) and still be off for one specific person, via
// SetSkillGate (wired by *app on top of internal/mobileapi's skill
// toggles, see mobile_skills.go). Other handles the gate doesn't mention
// are unaffected.
func TestSkillGateDisablesModuleEvenWhenGloballyAvailable(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	a.SetPlatonus(&fakePlatonus{})
	a.SetSkillGate(func(handle, moduleID string) bool {
		return !(handle == "tg:1" && moduleID == "platonus")
	})

	if strings.Contains(a.staticPrompt("tg:1"), "platonus_connect") {
		t.Fatal("a personally disabled module must stay out of this handle's prompt")
	}
	for _, tool := range a.toolsFor("tg:1") {
		if tool.Name == "platonus_connect" {
			t.Fatal("a personally disabled module's tool must not be offered to this handle")
		}
	}
	if !strings.Contains(a.staticPrompt("tg:2"), "platonus_connect") {
		t.Fatal("the gate must not disable the module for a handle it doesn't mention")
	}
}

// TestLanguageInstructionNamesNoClosedList is задача's requirement 1: Ziz
// must reply in whatever language the person's last message used, with no
// enumerated list of allowed languages anywhere in the static prompt —
// core.md used to literally list "русский, қазақша или английский".
func TestLanguageInstructionNamesNoClosedList(t *testing.T) {
	a := fullyEnabledAgent(t)
	prompt := a.staticPrompt("tg:1")
	for _, stale := range []string{"қазақша", "русский, қазақша", "русский, қазақша или английский"} {
		if strings.Contains(prompt, stale) {
			t.Fatalf("static prompt still names a closed list of languages (%q found)", stale)
		}
	}
	if !strings.Contains(core, "the language of the person's LAST message") {
		t.Fatal("core must still say to match the last message's language")
	}
}

// TestStaticPromptModuleOrderIsStable is the golden test for assembly
// order (задача point 3): core first, then every enabled module in
// promptModules' own fixed order — never resorted, e.g. alphabetically,
// and never dependent on the order Set* was called in.
func TestStaticPromptModuleOrderIsStable(t *testing.T) {
	a := fullyEnabledAgent(t)
	prompt := a.staticPrompt("tg:1")

	if strings.Index(prompt, "You are Ziz") != 0 {
		t.Fatalf("core must be the very first thing in the static prompt:\n%.200s", prompt)
	}
	last := strings.Index(prompt, "You are Ziz")
	for _, m := range promptModules {
		at := strings.Index(prompt, moduleTexts[m.id])
		if at < 0 {
			t.Fatalf("module %q missing from a fully-enabled prompt", m.id)
		}
		if at < last {
			t.Fatalf("module %q (at %d) is out of order — promptModules says it should come after the previous module (at %d)", m.id, at, last)
		}
		last = at
	}
}
