package cli

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Losses that one round noticed have IDs that begin alike: what the list prints has to name one.
func TestALossIsNamedByItsShortID(t *testing.T) {
	const a, b = "01a29e38-759d-7c02-8a7e-3f1d5e2b9c01", "01a29e38-759d-7f11-9b3c-77aa01c4d2e9"
	if (dataLoss{ID: a}).short() == (dataLoss{ID: b}).short() {
		t.Fatal("two losses of the same millisecond have the same short ID")
	}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `[{"id":"`+a+`","state":"open"},{"id":"`+b+`","state":"open"}]`)
	}))
	defer api.Close()
	tg := &target{client: &Client{URL: api.URL, HTTP: api.Client()}}
	for _, id := range []string{a, b} {
		for _, arg := range []string{id, dataLoss{ID: id}.short()} {
			if l, err := tg.loss(t.Context(), []string{arg}, dataLoss.missing); err != nil || l.ID != id {
				t.Errorf("%s: %q, %v", arg, l.ID, err)
			}
		}
	}
	if _, err := tg.loss(t.Context(), nil, dataLoss.missing); err == nil || !strings.Contains(err.Error(), "several") {
		t.Errorf("without an ID: %v", err)
	}
}
