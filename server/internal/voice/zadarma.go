package voice

import (
	"context"
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/rauan/ziz/internal/redact"
)

// ZadarmaBalance reads the account balance through the Zadarma API (for
// `ziz doctor`). Signature: base64(hex(hmac_sha1(method + params + md5(params), secret))).
func ZadarmaBalance(ctx context.Context, key, secret string) (string, error) {
	bal, cur, err := zadarmaBalanceAmount(ctx, "https://api.zadarma.com", key, secret)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%.2f %s", bal, cur), nil
}

// ZadarmaBalanceAmount is the numeric form, used by Service.call to refuse
// placing a call when the account is out of money.
func ZadarmaBalanceAmount(ctx context.Context, key, secret string) (float64, string, error) {
	return zadarmaBalanceAmount(ctx, "https://api.zadarma.com", key, secret)
}

func zadarmaBalanceAmount(ctx context.Context, base, key, secret string) (float64, string, error) {
	const method = "/v1/info/balance/"
	params := ""
	sum := md5.Sum([]byte(params))
	mac := hmac.New(sha1.New, []byte(secret))
	mac.Write([]byte(method + params + hex.EncodeToString(sum[:])))
	sign := base64.StdEncoding.EncodeToString([]byte(hex.EncodeToString(mac.Sum(nil))))

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+method, nil)
	if err != nil {
		return 0, "", redact.Secret(err, key, secret)
	}
	req.Header.Set("Authorization", key+":"+sign)
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return 0, "", redact.Secret(err, key, secret)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	var r struct {
		Status   string  `json:"status"`
		Balance  float64 `json:"balance"`
		Currency string  `json:"currency"`
		Message  string  `json:"message"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return 0, "", fmt.Errorf("zadarma: %s", resp.Status)
	}
	if r.Status != "success" {
		return 0, "", fmt.Errorf("zadarma: %s", r.Message)
	}
	return r.Balance, r.Currency, nil
}
