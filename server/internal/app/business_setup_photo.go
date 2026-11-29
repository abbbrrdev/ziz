package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/photo"
	"github.com/rauan/ziz/internal/photoaction"
)

func (m *businessManager) companyPricePhoto(ctx context.Context, chat, owner int64, image []byte, mime, caption string) bool {
	if m.setup == nil || chat != owner {
		return false
	}
	conn, ok := m.store.OwnerConnection(owner)
	if !ok || !m.setup.WaitingPrice(owner, conn.ID) {
		return false
	}
	in, err := photo.Normalize(photo.Input{Bytes: image, MIME: mime, Caption: caption})
	if err != nil {
		_ = m.tg.Send(ctx, chat, i18n.T(m.companyOwnerLang(owner), "business_mode.photo_read_failed"))
		return true
	}
	classifier := photoaction.New(cloudPhotoLLM(m.a.cfg, m.a.usage))
	result, err := classifier.ClassifyPriceList(ctx, in, m.a.userLang(fmt.Sprintf("tg:%d", owner)))
	if err != nil || result.Kind != photoaction.PriceList || result.Confidence < 0.7 {
		_ = m.tg.Send(ctx, chat, i18n.T(m.companyOwnerLang(owner), "business_mode.photo_uncertain"))
		return true
	}
	var lines []string
	for _, item := range result.Fields.PriceList {
		if item.Price == nil || item.DurationMinutes == nil || *item.Price != float64(int64(*item.Price)) {
			_ = m.tg.Send(ctx, chat, i18n.T(m.companyOwnerLang(owner), "business_mode.photo_incomplete"))
			return true
		}
		lines = append(lines, fmt.Sprintf("%s — %d — %d", item.Name, int64(*item.Price), *item.DurationMinutes))
	}
	text := strings.Join(lines, "\n")
	reply, ready, handled, err := m.setup.Input(owner, conn.ID, text, m.companyOwnerLang(owner))
	if err != nil || !handled {
		_ = m.tg.Send(ctx, chat, i18n.T(m.companyOwnerLang(owner), "business_mode.photo_save_failed"))
		return true
	}
	_ = m.tg.Send(ctx, chat, i18n.T(m.companyOwnerLang(owner), "business_mode.photo_read_result", text))
	m.sendSetupReply(ctx, chat, owner, conn.ID, reply, ready)
	return true
}
