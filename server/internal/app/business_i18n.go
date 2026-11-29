package app

import "fmt"

func (m *businessManager) companyOwnerLang(owner int64) string {
	return m.a.userLang(fmt.Sprintf("tg:%d", owner))
}
