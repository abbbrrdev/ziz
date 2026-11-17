package agent

import (
	"encoding/json"
	"testing"
)

// TestEveryToolInputSchemaIsValidJSON catches the class of bug that broke
// my_data for every single message (задача 41): a hand-typed InputSchema
// JSON literal missing a closing brace. schema() does zero validation on
// write, so a typo like that sits unnoticed in source until Marshal tries
// to encode the live tool list and fails with "unexpected end of JSON
// input" — which brings down every conversation turn, not just one tool
// call. This test calls every *Tools() []tool constructor directly (none
// need a wired Actions handler — they just build the static []tool slice)
// and validates every def.InputSchema is syntactically complete JSON.
func TestEveryToolInputSchemaIsValidJSON(t *testing.T) {
	a, _ := newTestAgent(t, nil)
	var all []tool
	all = append(all, a.tools()...)
	for _, fn := range []func() []tool{
		briefingTools, calendarTools, classroomTools, buttonTools, connectorTools,
		docTools, callTools, govTools, gtasksTools, codeAgentsTools, holdTools,
		browserTools, peopleTools, businessTools, siteTools, groupTools, elderTools,
		taskTools, helperTools, groupCatchupTools, watchTools, mailTools, memoryTools,
		recipeTools, myDataTools, rfqTools, galleryRecipeTools, researchTools,
		richTools, ticketTools, stickerTools,
	} {
		all = append(all, fn()...)
	}

	if len(all) == 0 {
		t.Fatal("expected at least one tool definition")
	}
	for _, tl := range all {
		if !json.Valid(tl.def.InputSchema) {
			t.Errorf("tool %q has an invalid/incomplete InputSchema: %s", tl.def.Name, tl.def.InputSchema)
		}
	}
}
