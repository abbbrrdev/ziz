package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/heroes"
)

func TestHeroesMobileCRUDAndModeration(t *testing.T) {
	llm := &scriptedMobileLLM{resps: []*claude.Response{textResponse("ALLOW"), textResponse("REJECT"), textResponse("Привет!")}}
	a, _ := newMobileChatTestApp(t, llm)
	var err error
	a.mobile.heroes, err = heroes.OpenStore(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	a.mobile.heroesLLM = llm
	mux := mobileMux(a)
	mux.HandleFunc("GET /v1/mobile/heroes", a.mobileAuthed(a.handleMobileHeroesList))
	mux.HandleFunc("POST /v1/mobile/heroes", a.mobileAuthed(a.handleMobileHeroesCreate))
	mux.HandleFunc("PATCH /v1/mobile/heroes/{id}", a.mobileAuthed(a.handleMobileHeroesUpdate))
	mux.HandleFunc("DELETE /v1/mobile/heroes/{id}", a.mobileAuthed(a.handleMobileHeroesDelete))
	mux.HandleFunc("POST /v1/mobile/heroes/{id}/chat", a.mobileAuthed(a.handleMobileHeroOpenChat))
	owner := mobileToken(t, a, "wa:1")
	other := mobileToken(t, a, "wa:2")
	h := map[string]any{"name": "Аврора", "bio": "Космический исследователь", "visibility": "all", "color": "mint", "icon": "rocket", "traits": []string{"смелый"}, "writesFirst": false, "canCall": true}
	rec := doMobile(t, mux, "POST", "/v1/mobile/heroes", owner, h)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Hero heroes.Hero `json:"hero"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	id := created.Hero.ID
	friends := map[string]any{"name": "Hero", "visibility": "friends"}
	for _, request := range []struct{ method, path string }{{"POST", "/v1/mobile/heroes"}, {"PATCH", "/v1/mobile/heroes/" + id}} {
		rec = doMobile(t, mux, request.method, request.path, owner, friends)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "друзей") {
			t.Fatalf("friends %s: %d %s", request.method, rec.Code, rec.Body.String())
		}
	}
	tooLong := map[string]any{"name": "Аврора", "bio": strings.Repeat("x", 3600), "visibility": "all"}
	rec = doMobile(t, mux, "POST", "/v1/mobile/heroes", owner, tooLong)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "Сократите описание") {
		t.Fatalf("oversized moderation card should be explicitly rejected: %d %s", rec.Code, rec.Body.String())
	}
	rec = doMobile(t, mux, "POST", "/v1/mobile/heroes/"+id+"/chat", other, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("pending must stay private: %d", rec.Code)
	}
	rec = doMobile(t, mux, "PATCH", "/v1/mobile/heroes/"+id, other, h)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("other user edited: %d", rec.Code)
	}
	a.cfg.Operators = map[string]string{"tg:1": "op"}
	a.handleHeroModeration(t.Context(), router{}, "tg:1", "", fmt.Sprintf("hero_yes:%s:%d", id, created.Hero.Revision))
	rec = doMobile(t, mux, "POST", "/v1/mobile/heroes/"+id+"/chat", other, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("approved public hero unavailable: %d", rec.Code)
	}
	rec = doMobile(t, mux, "POST", "/v1/mobile/heroes", owner, h)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("model rejected hero: %d", rec.Code)
	}
	rec = doMobile(t, mux, "POST", "/v1/mobile/chats/hero-"+id+"/messages", other, map[string]string{"text": "Привет"})
	if rec.Code != http.StatusOK {
		t.Fatalf("chat: %d %s", rec.Code, rec.Body.String())
	}
	rec = doMobile(t, mux, "DELETE", "/v1/mobile/heroes/"+id, other, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("other user deleted hero: %d", rec.Code)
	}
	rec = doMobile(t, mux, "DELETE", "/v1/mobile/heroes/"+id, owner, nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("owner delete: %d", rec.Code)
	}
}
