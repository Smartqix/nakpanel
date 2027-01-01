package certificates

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/smtp"
	"strconv"
	"time"
)

// ProbeLocal verifies the served identity on a managed listener. DNS only
// supplies the TLS name, never the destination for this privileged probe.
func ProbeLocal(ctx context.Context, hostname string, port int) (*x509.Certificate, error) {
	if port != 993 && port != 465 && port != 587 && port != 443 {
		return nil, errors.New("unsupported TLS endpoint")
	}
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	config := &tls.Config{ServerName: hostname, MinVersion: tls.VersionTLS12}
	var state tls.ConnectionState
	if port == 587 {
		client, err := smtp.NewClient(conn, hostname)
		if err != nil {
			return nil, err
		}
		defer client.Close()
		if err = client.StartTLS(config); err != nil {
			return nil, err
		}
		state, _ = client.TLSConnectionState()
	} else {
		secure := tls.Client(conn, config)
		if err := secure.HandshakeContext(ctx); err != nil {
			return nil, err
		}
		state = secure.ConnectionState()
	}
	if len(state.VerifiedChains) == 0 || len(state.PeerCertificates) == 0 {
		return nil, errors.New("listener did not present a trusted certificate")
	}
	return state.PeerCertificates[0], nil
}
