package telegram

import (
	"context"
	"fmt"
	"net"

	"github.com/drs/gre-panel/internal/settings"
)

// safeDialContext returns a dial function that refuses to connect to a private,
// loopback or otherwise non-public address. It resolves the host itself and
// dials a resolved address, so the address it checks is the address it connects
// to -- a name that resolves to a public address at validation time and a
// private one a moment later (DNS rebinding) is still refused, because the
// check and the dial share one resolution.
func safeDialContext(dialer *net.Dialer) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		ips, err := net.LookupIP(host)
		if err != nil {
			return nil, fmt.Errorf("resolving the API host: %w", err)
		}
		var lastErr error
		for _, ip := range ips {
			if !settings.IsPublicIP(ip) {
				lastErr = fmt.Errorf("refusing to connect to the private or reserved address %s", ip)
				continue
			}
			conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if dialErr == nil {
				return conn, nil
			}
			lastErr = dialErr
		}
		if lastErr == nil {
			lastErr = fmt.Errorf("the API host resolved to no public address")
		}
		return nil, lastErr
	}
}