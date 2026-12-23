package home

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/servera-build/servera/internal/protocol"
)

// CheckEdge looks whether a server's edge answers for a host over HTTPS with a certificate a browser
// takes, before any name leads there.
func CheckEdge(ctx context.Context, r protocol.CheckEdgeRequest) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, "tcp", r.Address)
	}
	c := &http.Client{
		Transport:     &http.Transport{DialContext: dial, TLSClientConfig: &tls.Config{InsecureSkipVerify: r.Insecure}, DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+r.Host+"/healthz", nil)
	if err != nil {
		return err
	}
	resp, err := c.Do(req)
	var refused *tls.CertificateVerificationError
	var op *net.OpError
	switch {
	case errors.As(err, &refused):
		return fmt.Errorf("%s has no certificate for %s yet", r.Address, r.Host)
	case errors.As(err, &op) && op.Op == "dial":
		return fmt.Errorf("%s does not answer: open TCP 80 and 443 in the provider's firewall", r.Address)
	case err != nil:
		return fmt.Errorf("%s does not serve %s yet: %w", r.Address, r.Host, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answers for %s with HTTP %d", r.Address, r.Host, resp.StatusCode)
	}
	return nil
}
