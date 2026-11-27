package outreach

import "errors"

func (s *Service) address(t *Thread) (string, error) {
	if err := s.enabled(); err != nil {
		return "", err
	}
	if s.Mode == ModeTest {
		return "wa:" + NormalizePhone(s.TestTo), nil
	}
	if t.ReplyMode == ModeLive && t.ReplyTo != "" {
		return t.ReplyTo, nil
	}
	phone := NormalizePhone(t.Phone)
	if phone == "" {
		return "", errors.New("неверный номер заведения")
	}
	return "wa:" + phone, nil
}
