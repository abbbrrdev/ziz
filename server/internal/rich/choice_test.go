package rich

import "testing"

func TestChoicesValidate(t *testing.T) {
	ok := Choices{Title: "Когда?", Buttons: []Choice{{Label: "Сегодня", Value: "сегодня"}, {Label: "Завтра", Value: "завтра"}}}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
	tooLong := ok
	tooLong.Buttons[0].Label = "очень длинная подпись кнопки, которую нельзя показывать"
	if err := tooLong.Validate(); err == nil {
		t.Fatal("long button label was accepted")
	}
	tooMany := ok
	tooMany.Buttons = append(tooMany.Buttons, Choice{Label: "1", Value: "1"}, Choice{Label: "2", Value: "2"}, Choice{Label: "3", Value: "3"}, Choice{Label: "4", Value: "4"}, Choice{Label: "5", Value: "5"})
	if err := tooMany.Validate(); err == nil {
		t.Fatal("more than six buttons were accepted")
	}
}
