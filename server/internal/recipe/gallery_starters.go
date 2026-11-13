package recipe

import "time"

// EnsureStarters adds Ziz's catalog examples only once. They are deliberately
// read/propose automations: none sends messages or spends money on its own.
func (s *Store) EnsureStarters() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	for _, starter := range starterRecipes {
		found := false
		for _, existing := range s.recipes {
			if existing.ID == starter.ID {
				found = true
				break
			}
		}
		if !found {
			starter.Created = time.Now()
			s.recipes = append(s.recipes, starter)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return s.saveLocked()
}

var starterRecipes = []Recipe{
	{ID: "ziz_kino_friday", Owner: "ziz", Title: "Кино в пятницу", Instruction: "По пятницам предложи пару фильмов на вечер и спроси, хочу ли я выбрать сеанс.", Trigger: Trigger{Kind: "schedule", Every: "weekly", Weekdays: []time.Weekday{time.Friday}, Hour: 18}, Enabled: true, ShareCode: "ZIZ-KINO", Public: true, Category: "Кино", AuthorDisplay: "Ziz", Status: StatusApproved},
	{ID: "ziz_kino_weekend", Owner: "ziz", Title: "Планы на выходные", Instruction: "В четверг предложи идеи кино и афиши на выходные.", Trigger: Trigger{Kind: "schedule", Every: "weekly", Weekdays: []time.Weekday{time.Thursday}, Hour: 18}, Enabled: true, ShareCode: "ZIZ-WEEK", Public: true, Category: "Кино", AuthorDisplay: "Ziz", Status: StatusApproved},
	{ID: "ziz_usd_rate", Owner: "ziz", Title: "Курс доллара утром", Instruction: "Каждое утро расскажи курс доллара, евро и рубля к тенге.", Trigger: Trigger{Kind: "schedule", Every: "daily", Hour: 9}, Enabled: true, ShareCode: "ZIZ-RATE", Public: true, Category: "Деньги", AuthorDisplay: "Ziz", Status: StatusApproved},
	{ID: "ziz_utilities", Owner: "ziz", Title: "Коммуналка", Instruction: "В первый рабочий день месяца напомни проверить и оплатить коммунальные счета самому.", Trigger: Trigger{Kind: "schedule", Every: "weekly", Weekdays: []time.Weekday{time.Monday}, Hour: 10}, Enabled: true, ShareCode: "ZIZ-BILL", Public: true, Category: "Деньги", AuthorDisplay: "Ziz", Status: StatusApproved},
	{ID: "ziz_budget", Owner: "ziz", Title: "Недельный бюджет", Instruction: "В воскресенье предложи коротко подвести итоги трат за неделю.", Trigger: Trigger{Kind: "schedule", Every: "weekly", Weekdays: []time.Weekday{time.Sunday}, Hour: 19}, Enabled: true, ShareCode: "ZIZ-BUDG", Public: true, Category: "Деньги", AuthorDisplay: "Ziz", Status: StatusApproved},
	{ID: "ziz_auto_check", Owner: "ziz", Title: "Забота об авто", Instruction: "Раз в неделю напомни проверить давление шин, бензин и ближайшее ТО.", Trigger: Trigger{Kind: "schedule", Every: "weekly", Weekdays: []time.Weekday{time.Saturday}, Hour: 11}, Enabled: true, ShareCode: "ZIZ-AUTO", Public: true, Category: "Авто", AuthorDisplay: "Ziz", Status: StatusApproved},
	{ID: "ziz_insurance", Owner: "ziz", Title: "Страховка и техосмотр", Instruction: "Раз в неделю спроси, не нужна ли проверка срока страховки или техосмотра.", Trigger: Trigger{Kind: "schedule", Every: "weekly", Weekdays: []time.Weekday{time.Monday}, Hour: 9}, Enabled: true, ShareCode: "ZIZ-TECH", Public: true, Category: "Авто", AuthorDisplay: "Ziz", Status: StatusApproved},
	{ID: "ziz_birthdays", Owner: "ziz", Title: "Дни рождения близких", Instruction: "Утром проверь ближайшие дни рождения и предложи идею подарка.", Trigger: Trigger{Kind: "schedule", Every: "daily", Hour: 9}, Enabled: true, ShareCode: "ZIZ-BDAY", Public: true, Category: "Семья", AuthorDisplay: "Ziz", Status: StatusApproved},
	{ID: "ziz_family_week", Owner: "ziz", Title: "Семейные планы", Instruction: "В пятницу предложи обсудить семейные планы на выходные.", Trigger: Trigger{Kind: "schedule", Every: "weekly", Weekdays: []time.Weekday{time.Friday}, Hour: 16}, Enabled: true, ShareCode: "ZIZ-FAML", Public: true, Category: "Семья", AuthorDisplay: "Ziz", Status: StatusApproved},
	{ID: "ziz_rent_watch", Owner: "ziz", Title: "Аренда квартиры", Instruction: "Раз в день напомни проверить новые объявления по аренде и предложи помочь с поиском.", Trigger: Trigger{Kind: "schedule", Every: "daily", Hour: 18}, Enabled: true, ShareCode: "ZIZ-RENT", Public: true, Category: "Работа", AuthorDisplay: "Ziz", Status: StatusApproved},
	{ID: "ziz_focus", Owner: "ziz", Title: "Фокус на работе", Instruction: "Каждое утро спроси о главной задаче дня и предложи поставить напоминание.", Trigger: Trigger{Kind: "schedule", Every: "daily", Hour: 9}, Enabled: true, ShareCode: "ZIZ-FOCS", Public: true, Category: "Работа", AuthorDisplay: "Ziz", Status: StatusApproved},
	{ID: "ziz_week_review", Owner: "ziz", Title: "Итоги недели", Instruction: "В пятницу предложи коротко подвести итоги недели и выбрать один приоритет на следующую.", Trigger: Trigger{Kind: "schedule", Every: "weekly", Weekdays: []time.Weekday{time.Friday}, Hour: 17}, Enabled: true, ShareCode: "ZIZ-PLAN", Public: true, Category: "Работа", AuthorDisplay: "Ziz", Status: StatusApproved},
}
