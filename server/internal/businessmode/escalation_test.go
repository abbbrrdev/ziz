package businessmode

import "testing"

func TestExplicitHuman(t *testing.T) {
	for _, s := range []string{"администратор", "нужен живой человек", "позовите менеджера", "оператор", "у меня жалоба на мастера", "әкімші керек", "шағымым бар", "тірі адам", "manager please", "human please", "complaint about the barber"} {
		if !ExplicitHuman(s) {
			t.Errorf("not escalated: %q", s)
		}
	}
	for _, s := range []string{"сколько стоит стрижка?", "хочу записаться", "қай уақытта ашықсыз?", "what time are you open?"} {
		if ExplicitHuman(s) {
			t.Errorf("unexpected escalation: %q", s)
		}
	}
}
