package web

import "github.com/rauan/ziz/internal/httpx"

// SetTrustedProxies must be called before serving requests.
func (s *Server) SetTrustedProxies(raw string) error {
	trusted, err := httpx.ParseTrustedProxies(raw)
	if err != nil {
		return err
	}
	s.trustedProxies = trusted
	return nil
}
