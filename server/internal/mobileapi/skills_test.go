package mobileapi

import "testing"

func testDefs() []SkillDef {
	return []SkillDef{
		{ID: "outreach", Title: "Брони и звонки", Icon: "phone", Color: "#2FA35A", Section: "catalog", GloballyEnabled: true},
		{ID: "egov", Title: "Документы и eGov", Icon: "gov", Color: "#11606A", Section: "catalog", GloballyEnabled: false},
	}
}

func TestSkillsBuildReflectsGlobalFlagByDefault(t *testing.T) {
	s, err := OpenSkillsStore(t.TempDir(), testKey())
	if err != nil {
		t.Fatal(err)
	}
	got := s.Build("tg:1", testDefs())
	if len(got) != 2 || !got[0].Enabled || got[1].Enabled {
		t.Fatalf("got = %#v", got)
	}
}

func TestSkillsPersonalToggle(t *testing.T) {
	s, err := OpenSkillsStore(t.TempDir(), testKey())
	if err != nil {
		t.Fatal(err)
	}
	defs := testDefs()
	if _, err := s.SetEnabled("tg:1", "outreach", false, defs); err != nil {
		t.Fatal(err)
	}
	got := s.Build("tg:1", defs)
	if got[0].Enabled {
		t.Fatalf("outreach still enabled after personal opt-out: %#v", got[0])
	}
	// A second person's choice is independent.
	got2 := s.Build("tg:2", defs)
	if !got2[0].Enabled {
		t.Fatalf("other person affected: %#v", got2[0])
	}
}

func TestSkillsCannotEnableGloballyDisabled(t *testing.T) {
	s, err := OpenSkillsStore(t.TempDir(), testKey())
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.SetEnabled("tg:1", "egov", true, testDefs())
	if err != ErrSkillUnavailable {
		t.Fatalf("err = %v, want ErrSkillUnavailable", err)
	}
}

func TestSkillsUnknownID(t *testing.T) {
	s, err := OpenSkillsStore(t.TempDir(), testKey())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetEnabled("tg:1", "nope", true, testDefs()); err == nil {
		t.Fatal("expected an error for an unknown skill id")
	}
}

func TestSkillsDeleteOwner(t *testing.T) {
	s, err := OpenSkillsStore(t.TempDir(), testKey())
	if err != nil {
		t.Fatal(err)
	}
	defs := testDefs()
	if _, err := s.SetEnabled("tg:1", "outreach", false, defs); err != nil {
		t.Fatal(err)
	}
	n, err := s.DeleteOwner("tg:1")
	if err != nil || n != 1 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	got := s.Build("tg:1", defs)
	if !got[0].Enabled {
		t.Fatalf("override survived delete: %#v", got[0])
	}
}

func TestSkillsPersistsAcrossReopen(t *testing.T) {
	dir := t.TempDir()
	s1, err := OpenSkillsStore(dir, testKey())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s1.SetEnabled("tg:1", "outreach", false, testDefs()); err != nil {
		t.Fatal(err)
	}
	s2, err := OpenSkillsStore(dir, testKey())
	if err != nil {
		t.Fatal(err)
	}
	got := s2.Build("tg:1", testDefs())
	if got[0].Enabled {
		t.Fatalf("override lost after reopen: %#v", got[0])
	}
}
