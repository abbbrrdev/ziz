package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/photo"
	"github.com/rauan/ziz/internal/photoaction"
	"github.com/rauan/ziz/internal/photoedit"
	"github.com/rauan/ziz/internal/usage"
)

const photoTTL = 20 * time.Minute

// photoManager is intentionally ephemeral. action.Store receives only a
// random token such as "photo:ab12:receipt_items"; extraction stays in this
// map and is lost on restart unless the person first selects an action.
type photoManager struct {
	a                *app
	r                router
	groups           *groupManager
	rich             *richManager
	classifier       photoClassifier
	actionClassifier *photoaction.Classifier
	shopper          photoShopper
	now              func() time.Time
	mu               sync.Mutex
	pending          map[string]pendingPhoto
}

type photoClassifier interface {
	Classify(context.Context, photo.Input) (photo.Classification, error)
}

type pendingPhoto struct {
	owner   string
	groupID string
	author  string
	result  photo.Classification
	expires time.Time
	await   string // personal receipt headcount, edit action, or caption text, after explicit selection
	// rawImage/rawMIME (задача 38) are the original bytes, kept only for a
	// Product-kind ambiguity prompt ("Найти где купить"/"Посчитать
	// калории"/"Отредактировать") — every other pending entry only ever
	// needs the extracted Classification, never the pixels themselves.
	rawImage []byte
	rawMIME  string
}

func newPhotoManager(a *app, r router, groups *groupManager, rich *richManager, classifier photoClassifier, shopper ...photoShopper) *photoManager {
	var productSearch photoShopper
	if len(shopper) > 0 {
		productSearch = shopper[0]
	}
	return &photoManager{a: a, r: r, groups: groups, rich: rich, classifier: classifier, shopper: productSearch, now: a.now, pending: map[string]pendingPhoto{}}
}

func (m *photoManager) Incoming(ctx context.Context, owner string, image []byte, mime, caption string) {
	lang := m.a.userLang(owner)
	m.invalidatePhotoProposal(owner)
	if m.actionPhoto(ctx, owner, nil, image, mime, caption) {
		return
	}
	if !m.a.cfg.Photos && !m.a.cfg.PhotoShop && m.actionClassifier != nil {
		return
	}
	if photoIdentityRequest(caption) {
		_ = m.r.Send(ctx, owner, i18n.T(lang, "photo.no_person_id"))
		return
	}
	result, ok := m.classify(ctx, owner, image, mime, caption)
	if !ok {
		return
	}
	if result.Extracted.HasSensitive {
		_ = m.r.Send(ctx, owner, i18n.T(lang, "photo.has_sensitive_data"))
		return
	}
	if result.Kind == photo.Person {
		_ = m.r.Send(ctx, owner, i18n.T(lang, "photo.no_person_id"))
		return
	}
	if m.a.cfg.PhotoShop && photoShopRequest(caption) {
		m.shop(ctx, owner, result.Extracted.Product)
		return
	}
	// задача 38 п.3: a Product photo with no caption that already picked a
	// lane (shop, above) is genuinely ambiguous — it could be "where do I
	// buy this", "how many calories" (a snack's packaging, say) or "edit
	// this" all at once. Offer whichever of those three actually apply
	// instead of guessing.
	if result.Kind == photo.Product {
		id := m.remember(owner, "", "", result)
		if options, ok := m.productAmbiguityOptions(owner, id, result); ok {
			m.attachImage(id, image, mime)
			if err := m.rich.ShowOptions(ctx, owner, nil, options); err != nil {
				m.forget(id)
				_ = m.r.Send(ctx, owner, i18n.T(lang, "photo.show_actions_failed"))
			}
			return
		}
		m.forget(id)
		_ = m.r.Send(ctx, owner, summaryFor(result, lang))
		return
	}
	id := m.remember(owner, "", "", result)
	options, ok := privatePhotoOptions(id, lang, result)
	if !ok {
		m.forget(id)
		_ = m.r.Send(ctx, owner, summaryFor(result, lang))
		return
	}
	if err := m.rich.ShowOptions(ctx, owner, nil, options); err != nil {
		m.forget(id)
		_ = m.r.Send(ctx, owner, i18n.T(lang, "photo.show_actions_failed"))
	}
}

func (m *photoManager) IncomingGroup(ctx context.Context, msg group.Message) {
	m.invalidatePhotoProposal(msg.GroupID)
	if m.actionPhoto(ctx, msg.GroupID, &msg, msg.Image, msg.ImageMIME, msg.Text) {
		return
	}
	if !m.a.cfg.Photos && !m.a.cfg.PhotoShop && m.actionClassifier != nil {
		return
	}
	result, ok := m.classify(ctx, msg.GroupID, msg.Image, msg.ImageMIME, msg.Text)
	if !ok {
		return
	}
	if result.Kind != photo.Receipt && result.Kind != photo.Poster {
		m.replyGroup(ctx, msg, "В группе разбираю только чеки и афиши. Документы, лекарства и переписки лучше пришли мне в личку.")
		return
	}
	if result.Extracted.HasSensitive {
		m.replyGroup(ctx, msg, "На этом фото есть чувствительные данные — я их не сохраняю. Пришли, пожалуйста, безопасный фрагмент в личку.")
		return
	}
	id := m.remember(msg.GroupID, msg.GroupID, msg.Author.ID, result)
	// Group bill-splitting replies ("нас 3", "я 1,3", "итог") are matched
	// deterministically, Russian-only, with no model fallback
	// (internal/group/bill.go) — unlike the personal path, translating
	// these button labels/prompts without also updating those matchers
	// would silently break the flow for anyone else, so this stays
	// Russian regardless of lang (which groups don't track anyway: see
	// docs/tasks/52-i18n.md §3, groups aren't detected/classified).
	options, ok := groupPhotoOptions(id, "", result)
	if !ok {
		m.forget(id)
		m.replyGroup(ctx, msg, summaryFor(result, ""))
		return
	}
	if err := m.rich.ShowOptions(ctx, msg.GroupID, &msg, options); err != nil {
		m.forget(id)
		m.replyGroup(ctx, msg, "Не получилось показать действия для фото. Пришли его ещё раз, пожалуйста.")
	}
}

func (m *photoManager) classify(ctx context.Context, owner string, image []byte, mime, caption string) (photo.Classification, bool) {
	ctx = usage.With(ctx, owner, usage.FeaturePhoto)
	// owner is msg.GroupID for a group photo — m.a.userLang then resolves
	// to "" (ru), same as before, since groups aren't language-classified.
	lang := m.a.userLang(owner)
	normalized, err := photo.Normalize(photo.Input{Bytes: image, MIME: mime, Caption: caption})
	if err != nil {
		_ = m.r.Send(ctx, owner, i18n.T(lang, "photo.cant_parse_image", err.Error()))
		return photo.Classification{}, false
	}
	stop := showTyping(ctx, m.r, owner)
	result, err := m.classifier.Classify(ctx, normalized)
	stop()
	if err != nil {
		m.a.log.Warn("photo: classify", "owner", owner, "err", err)
		_ = m.r.Send(ctx, owner, i18n.T(lang, "photo.classify_failed"))
		return photo.Classification{}, false
	}
	if result.Kind == photo.Unknown || result.Confidence < .5 {
		_ = m.r.Send(ctx, owner, i18n.T(lang, "photo.unsure_what_it_is"))
		return photo.Classification{}, false
	}
	return result, true
}

func (m *photoManager) remember(owner, groupID, author string, result photo.Classification) string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		b = []byte(fmt.Sprintf("%x", m.now().UnixNano()))
	}
	id := hex.EncodeToString(b)
	m.mu.Lock()
	defer m.mu.Unlock()
	for key, item := range m.pending {
		if !m.now().Before(item.expires) {
			delete(m.pending, key)
		}
	}
	m.pending[id] = pendingPhoto{owner: owner, groupID: groupID, author: author, result: result, expires: m.now().Add(photoTTL)}
	return id
}

func (m *photoManager) take(id, owner, groupID, author string, keep bool) (pendingPhoto, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.pending[id]
	if !ok || !m.now().Before(p.expires) || p.owner != owner || p.groupID != groupID || (p.author != "" && p.author != author) {
		delete(m.pending, id)
		return pendingPhoto{}, false
	}
	if !keep {
		delete(m.pending, id)
	}
	return p, true
}

// attachImage keeps the original photo bytes alongside a pending entry —
// only задача 38's Product ambiguity buttons need them (see pendingPhoto).
func (m *photoManager) attachImage(id string, image []byte, mime string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if p, ok := m.pending[id]; ok {
		p.rawImage, p.rawMIME = image, mime
		m.pending[id] = p
	}
}

func (m *photoManager) forget(id string) {
	m.mu.Lock()
	delete(m.pending, id)
	m.mu.Unlock()
}

// ForgetOwner removes in-process image analysis and any pending action for a
// person. Raw images are never durable, but their extracted result must not
// outlive a full erasure request either.
func (m *photoManager) ForgetOwner(owner string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, item := range m.pending {
		if item.owner == owner || item.author == owner {
			delete(m.pending, id)
		}
	}
}

func photoAction(text string) (id, verb string, ok bool) {
	parts := strings.Split(strings.TrimSpace(text), ":")
	returnValue := len(parts) == 3 && parts[0] == "photo" && parts[1] != "" && parts[2] != ""
	if !returnValue {
		return "", "", false
	}
	return parts[1], parts[2], true
}

func (m *photoManager) HandlePersonal(ctx context.Context, owner, text string) bool {
	if m.photoDateReply(ctx, owner, nil, owner, text) {
		return true
	}
	lang := m.a.userLang(owner)
	if people, ok := parsePeople(text); ok {
		if id, pending, found := m.awaiting(owner, "people"); found {
			m.forget(id)
			_ = m.r.Send(ctx, owner, i18n.T(lang, "photo.split_total", pending.result.Extracted.Total, roundPhotoMoney(pending.result.Extracted.Total/float64(people))))
			return true
		}
	}
	// задача 38: "Добавить надпись" asks a free-text question first — the
	// answer isn't a "photo:id:verb" choice, so it's checked separately,
	// same shape as the receipt headcount above.
	if id, pending, found := m.awaiting(owner, "caption_text"); found {
		m.forget(id)
		if m.a.photoEdit == nil {
			_ = m.r.Send(ctx, owner, i18n.T(lang, "photo.edit_not_configured"))
			return true
		}
		m.a.photoEdit.Run(ctx, owner, pending.rawImage, pending.rawMIME, photoedit.AddCaption, text, text)
		return true
	}
	id, verb, ok := photoAction(text)
	if !ok {
		return false
	}
	keep := verb == "receipt_equal" || verb == "offer_edit" || verb == "edit_add_caption"
	p, found := m.take(id, owner, "", "", keep)
	if !found {
		_ = m.r.Send(ctx, owner, i18n.T(lang, "photo.card_expired"))
		return true
	}
	switch verb {
	case "dismiss":
		return true
	case "receipt_equal":
		m.mu.Lock()
		p.await = "people"
		m.pending[id] = p
		m.mu.Unlock()
		_ = m.r.Send(ctx, owner, i18n.T(lang, "photo.ask_people_count"))
	case "offer_shop":
		m.shop(ctx, owner, p.result.Extracted.Product)
	case "offer_calories":
		if m.a.helperMeal == nil || !m.a.helperMealPhotoCheckIn(ctx, m.r, owner, p.rawImage, p.rawMIME, "") {
			_ = m.r.Send(ctx, owner, i18n.T(lang, "photo.calories_unavailable"))
		}
	case "offer_edit":
		m.mu.Lock()
		p.await = "edit_choice"
		m.pending[id] = p
		m.mu.Unlock()
		if err := m.rich.ShowOptions(ctx, owner, nil, photoEditActionOptions(id, lang)); err != nil {
			_ = m.r.Send(ctx, owner, i18n.T(lang, "photo.show_actions_failed_short"))
		}
	case "edit_remove_bg", "edit_white_bg", "edit_enhance", "edit_business_bg":
		if m.a.photoEdit == nil {
			_ = m.r.Send(ctx, owner, i18n.T(lang, "photo.edit_not_configured"))
			break
		}
		m.a.photoEdit.Run(ctx, owner, p.rawImage, p.rawMIME, editActionFor(verb), "", "")
	case "edit_add_caption":
		m.mu.Lock()
		p.await = "caption_text"
		m.pending[id] = p
		m.mu.Unlock()
		_ = m.r.Send(ctx, owner, i18n.T(lang, "photo.ask_caption_text"))
	case "medicine_reminders":
		m.addReminders(ctx, owner, p.result.Extracted.Reminders, true)
	case "utility_reminder", "poster_reminder":
		m.addReminder(ctx, owner, p.result.Extracted.DueAt, reminderText(p.result, lang))
	case "poster_calendar":
		m.addCalendar(ctx, owner, p.result)
	case "poster_phone":
		m.savePosterPhone(ctx, owner, p.result)
	case "document_summary":
		_ = m.r.Send(ctx, owner, summaryFor(p.result, lang))
	case "chat_draft":
		draft := strings.TrimSpace(p.result.Extracted.ReplyDraft)
		if draft == "" {
			draft = i18n.T(lang, "photo.no_draft_text")
		}
		_ = m.r.Send(ctx, owner, i18n.T(lang, "photo.reply_draft", draft))
	default:
		return false
	}
	return true
}

func (m *photoManager) awaiting(owner, state string) (string, pendingPhoto, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, p := range m.pending {
		if p.owner == owner && p.groupID == "" && p.await == state && m.now().Before(p.expires) {
			return id, p, true
		}
	}
	return "", pendingPhoto{}, false
}

// editActionFor maps a photo:id:edit_* button choice to its
// internal/photoedit action — verb is only ever one of the four edit_*
// cases in HandlePersonal's switch, so the default branch is unreachable
// in practice; it exists only so this stays a total function.
func editActionFor(verb string) photoedit.Action {
	switch verb {
	case "edit_remove_bg":
		return photoedit.RemoveBackground
	case "edit_white_bg":
		return photoedit.WhiteBackground
	case "edit_business_bg":
		return photoedit.BusinessBackground
	default:
		return photoedit.Enhance
	}
}

func (m *photoManager) HandleGroup(ctx context.Context, msg group.Message) bool {
	if m.photoDateReply(ctx, msg.GroupID, &msg, msg.Author.ID, msg.Text) {
		return true
	}
	if bill, ok := m.groups.store.ActiveBill(msg.GroupID); ok {
		if bill.Mode == "equal" {
			if people, ok := group.ParseBillPeople(msg.Text); ok {
				if _, err := m.groups.store.SetBillPeople(bill.ID, people); err == nil {
					result, _ := m.groups.store.CloseBill(bill.ID)
					m.replyGroup(ctx, msg, group.FormatBillResult(result))
				} else {
					m.replyGroup(ctx, msg, "Не получилось разделить счёт. Напиши число от 2 до 100.")
				}
				return true
			}
		}
		if bill.Mode == "items" {
			if indices, ok := group.ParseBillClaim(msg.Text, len(bill.Items)); ok {
				if _, err := m.groups.store.ClaimBill(bill.ID, msg.Author.ID, msg.Author.Name, indices); err != nil {
					m.replyGroup(ctx, msg, "Не понял позиции — попробуй ещё раз: «я 1,3».")
				} else {
					m.replyGroup(ctx, msg, "Записал. Когда все отметятся, напиши «Ziz, итог».")
				}
				return true
			}
		}
		if group.IsBillSummary(msg.Text) {
			result, err := m.groups.store.CloseBill(bill.ID)
			if err != nil {
				m.replyGroup(ctx, msg, "Не смог посчитать этот счёт.")
			} else {
				m.replyGroup(ctx, msg, group.FormatBillResult(result))
			}
			return true
		}
	}
	id, verb, ok := photoAction(msg.Text)
	if !ok {
		return false
	}
	p, found := m.take(id, msg.GroupID, msg.GroupID, msg.Author.ID, false)
	if !found {
		m.replyGroup(ctx, msg, "Эта карточка уже устарела. Пришлите фото ещё раз.")
		return true
	}
	switch verb {
	case "dismiss":
		return true
	case "receipt_equal", "receipt_items":
		mode := "equal"
		if verb == "receipt_items" {
			mode = "items"
		}
		items := make([]group.BillItem, len(p.result.Extracted.Items))
		for i, item := range p.result.Extracted.Items {
			items[i] = group.BillItem{Name: item.Name, Price: item.Price}
		}
		bill, err := m.groups.store.CreateBill(msg.GroupID, mode, p.result.Extracted.Total, items, m.now())
		if err != nil {
			m.replyGroup(ctx, msg, "Не хватает понятной суммы или позиций чека. Пришлите фото чётче.")
			return true
		}
		if mode == "equal" {
			m.replyGroup(ctx, msg, "На сколько человек делим? Напишите «нас 3».")
			return true
		}
		lines := []string{"Отметьте, кто что ел: напишите «я 1,3»."}
		for i, item := range bill.Items {
			lines = append(lines, fmt.Sprintf("%d) %s — %.0f ₸", i+1, item.Name, item.Price))
		}
		lines = append(lines, "Когда все отметятся — «Ziz, итог».")
		m.replyGroup(ctx, msg, strings.Join(lines, "\n"))
	case "poster_reminder":
		m.addReminderGroup(ctx, msg, p.result.Extracted.StartsAt, reminderText(p.result, ""))
	default:
		return false
	}
	return true
}
