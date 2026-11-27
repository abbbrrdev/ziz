package app

import (
	"context"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/recipe"
)

func TestTickRecipeBlankReplySendsNothing(t *testing.T) {
	a, _, _, d, sender := newTaskTestApp(t, &taskScriptedLLM{})
	rs, err := recipe.Open(t.TempDir(), 10, testKey)
	if err != nil {
		t.Fatal(err)
	}
	a.recipes = rs
	a.agent.SetRecipes(rs)
	_, err = rs.Create(recipe.Recipe{Owner: "tg:1", Title: "тихо", Instruction: "проверь", Enabled: true, Trigger: recipe.Trigger{Kind: "schedule", Every: "hourly", Hours: 1}})
	if err != nil {
		t.Fatal(err)
	}
	a.tickRecipes(context.Background(), d)
	time.Sleep(100 * time.Millisecond)
	if got := sender.snapshot(); len(got) != 0 {
		t.Fatalf("blank wake-up sent %v", got)
	}
}
