package main

import (
	"context"
	"strings"

	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/orderflow"
	"github.com/rauan/ziz/internal/places"
)

// chainBranches is what the fake directory knows about the «Тәп-Тәтті»
// chain (any spelling): two branches, one with WhatsApp.
func chainBranches(query string) []places.Place {
	if !orderflow.SameChain(query, "Тәп-Тәтті") {
		return nil
	}
	return []places.Place{
		{Name: "Тәп-Тәтті", Address: "Сарайшык 5", Phones: []string{"+77010000011"}, WhatsApp: "+77010000011", Hours: "10:00–21:00"},
		{Name: "TapTatti", Address: "Мангилик Ел 20", Phones: []string{"+77010000012"}, Hours: "09:00–22:00"},
	}
}

// evalOrderFlow is agent.OrderFlow: BeginOrder shows nothing (the server
// would post the branch list), OrderStatus answers from a fixed state —
// a group waits for the author's answer to the venue's question, a private
// chat waits for the venue.
type evalOrderFlow struct{}

func (evalOrderFlow) BeginOrder(context.Context, *group.Message, orderflow.Order) error { return nil }

func (evalOrderFlow) OrderStatus(chat string) string {
	if strings.HasPrefix(chat, "tgg:") {
		return "Тәп-Тәтті спросили: «Какую надпись сделать на торте?» — что ответить?"
	}
	return "Ждём ответа Тәп-Тәтті с 16:10, написали 1 раз."
}
