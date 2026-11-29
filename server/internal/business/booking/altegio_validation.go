package booking

import (
	"context"
	"net/http"
)

// ValidateCompany checks that the company token can access the location; the
// public catalog is partner-only and therefore cannot validate the user token.
func (a *Altegio) ValidateCompany(ctx context.Context) error {
	var data any
	return a.request(ctx, http.MethodGet, "/locations/"+a.location+"/appointments?count=1", nil, &data, true)
}
