package ops

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/nakroteck/nakpanel/internal/types"
)

func TestMailQueueReadsBoundedMetadataAndDetail(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, password, ok := r.BasicAuth()
		if !ok || user != "admin" || password != "mail-secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/queue/messages":
			if r.URL.Query().Get("values") != "1" || r.URL.Query().Get("limit") != "200" {
				t.Errorf("unsafe or unbounded queue query: %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"data":{"items":[
				{"id":217700302698266624,"return_path":"sender@example.test","created":"2026-07-20T10:00:00Z","size":1451,"domains":[{"name":"remote.test","status":"scheduled","retry_num":0,"next_retry":"2026-07-23T10:00:00Z","expires":"2026-07-27T10:00:00Z","recipients":[{"address":"one@remote.test","status":"scheduled"}]}]},
				{"id":217700302698266625,"return_path":"alerts@other.test","created":"2026-07-20T11:00:00Z","size":921,"domains":[{"name":"remote.test","status":{"temp_fail":"connection refused"},"retry_num":2,"next_retry":"2026-07-23T11:00:00Z","expires":"2026-07-27T11:00:00Z","recipients":[{"address":"two@remote.test","status":{"temp_fail":"connection refused"}}]}]}
			],"total":2,"status":true}}`))
		case "/api/queue/messages/217700302698266624":
			_, _ = w.Write([]byte(`{"data":{"id":217700302698266624,"return_path":"sender@example.test","created":"2026-07-20T10:00:00Z","size":1451,"domains":[{"name":"remote.test","status":"scheduled","retry_num":0,"recipients":[{"address":"one@remote.test","status":"scheduled"}]}]}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	secretPath := filepath.Join(t.TempDir(), "admin-secret")
	if err := os.WriteFile(secretPath, []byte("mail-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	provisioner := NewMailProvisioner(MailProvisionerOptions{
		AdminSecretPath: secretPath, ManagementURL: server.URL,
	})

	queue, err := provisioner.QueryMailQueue(context.Background(), types.MailQueueQueryReq{
		State: types.MailQueueStateDeferred, RecipientDomain: "remote.test", Limit: 20,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(queue.Messages) != 1 || queue.Messages[0].ID != "217700302698266625" ||
		queue.Messages[0].State != types.MailQueueStateDeferred || queue.Messages[0].SizeBytes != 921 {
		t.Fatalf("filtered queue = %+v", queue)
	}

	message, err := provisioner.InspectQueuedMail(context.Background(), types.InspectQueuedMailReq{
		MessageID: "217700302698266624",
	})
	if err != nil {
		t.Fatal(err)
	}
	if message.ID != "217700302698266624" || message.ReturnPath != "sender@example.test" ||
		len(message.Domains) != 1 || len(message.Domains[0].Recipients) != 1 {
		t.Fatalf("queued message = %+v", message)
	}
}

func TestMailQueueReadRejectsExpressionsAndInvalidIDs(t *testing.T) {
	t.Parallel()
	provisioner := NewMailProvisioner(MailProvisionerOptions{})
	for _, req := range []types.MailQueueQueryReq{
		{Limit: 201},
		{Limit: 10, State: "held"},
		{Limit: 10, SenderDomain: "example.test?text=*"},
		{Limit: 10, RecipientDomain: "../example.test"},
	} {
		if _, err := provisioner.QueryMailQueue(context.Background(), req); err == nil {
			t.Fatalf("unsafe queue query was accepted: %+v", req)
		}
	}
	for _, id := range []string{"0", "../1", "1?filter=*", "q_abc", strings.Repeat("9", 21)} {
		if _, err := provisioner.InspectQueuedMail(context.Background(), types.InspectQueuedMailReq{MessageID: id}); err == nil {
			t.Fatalf("unsafe queue id %q was accepted", id)
		}
	}
}

type queueRoundTrip func(*http.Request) (*http.Response, error)

func (f queueRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestMailQueueRetryAndEnvelope(t *testing.T) {
	for _, tc := range []struct {
		name     string
		first    error
		status   int
		payload  string
		attempts int
		success  bool
	}{
		{"reset", syscall.ECONNRESET, 200, `{"data":{"items":[]}}`, 2, true},
		{"interrupted", io.ErrUnexpectedEOF, 200, `{"data":{"items":[]}}`, 2, true},
		{"timeout", context.DeadlineExceeded, 200, "", 1, false},
		{"throttle", nil, 429, "", 1, false},
		{"incomplete", nil, 200, `{"error":"not available"}`, 1, false},
		{"null", nil, 200, `{"data":{"items":null}}`, 1, false},
		{"invalid total", nil, 200, `{"data":{"items":[{"id":101}],"total":0}}`, 1, false},
		{"invalid item", nil, 200, `{"data":{"items":[{}],"total":1}}`, 1, false},
		{"trailing", nil, 200, `{"data":{"items":[]}}{}`, 1, false},
		{"oversized", nil, 200, strings.Repeat(" ", maxMailQueueResponseBytes+1), 3, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			secret := filepath.Join(t.TempDir(), "fixture")
			if err := os.WriteFile(secret, []byte("fixture"), 0600); err != nil {
				t.Fatal(err)
			}
			calls := 0
			client := &http.Client{Transport: queueRoundTrip(func(req *http.Request) (*http.Response, error) {
				calls++
				if req.Method != "GET" || req.URL.Query().Get("from") != "example.test" {
					t.Fatal("changed request")
				}
				if calls == 1 && tc.first != nil {
					return nil, tc.first
				}
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.payload))}, nil
			})}
			p := NewMailProvisioner(MailProvisionerOptions{AdminSecretPath: secret, HTTPClient: client})
			q, err := p.QueryMailQueue(context.Background(), types.MailQueueQueryReq{Limit: 1, SenderDomain: "example.test"})
			if tc.name == "oversized" && !errors.Is(err, types.ErrMailQueueOversize) {
				t.Fatalf("missing queue limit signal: %v", err)
			}
			if calls != tc.attempts || (err == nil) != tc.success || (tc.success && q.Messages == nil) {
				t.Fatalf("attempts=%d error=%v queue=%+v", calls, err, q)
			}
		})
	}
}

func TestMailQueueCanceledReadDoesNotRetry(t *testing.T) {
	secret := filepath.Join(t.TempDir(), "fixture")
	if err := os.WriteFile(secret, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	client := &http.Client{Transport: queueRoundTrip(func(req *http.Request) (*http.Response, error) {
		calls++
		cancel()
		return nil, syscall.ECONNRESET
	})}
	p := NewMailProvisioner(MailProvisionerOptions{AdminSecretPath: secret, HTTPClient: client})
	if _, err := p.QueryMailQueue(ctx, types.MailQueueQueryReq{Limit: 1}); !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatalf("canceled read issued %d attempts: %v", calls, err)
	}
}

func TestMailQueueLargeSnapshotUsesSmallerPageAndCreationTime(t *testing.T) {
	secret := filepath.Join(t.TempDir(), "fixture")
	if err := os.WriteFile(secret, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	calls := 0
	client := &http.Client{Transport: queueRoundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Query().Has("before") {
			t.Fatal("Stalwart before applies to next delivery, not creation")
		}
		var data string
		switch r.URL.Query().Get("limit") {
		case "200":
			data = strings.Repeat(" ", maxMailQueueResponseBytes+1)
		case "25":
			data = `{"data":{"items":[{"id":18446744073709551615,"created":"2020-01-01T08:00:00Z","domains":[{"status":{"temp_fail":"timeout"},"next_retry":"2099-01-01T00:00:00Z"}]},{"id":2,"created":"2099-01-01T08:00:00Z"}],"total":40}}`
		default:
			t.Fatal("unexpected fallback")
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(data))}, nil
	})}
	p := NewMailProvisioner(MailProvisionerOptions{AdminSecretPath: secret, HTTPClient: client})
	queue, err := p.QueryMailQueue(context.Background(), types.MailQueueQueryReq{Limit: 50, OlderThanMins: 60})
	if err != nil || calls != 2 || len(queue.Messages) != 1 || queue.Messages[0].ID != "18446744073709551615" || queue.Messages[0].State != "deferred" || !queue.Truncated {
		t.Fatalf("snapshot mismatch: %+v %v", queue, err)
	}
}

func TestMailQueueBoundsExpandedEnvelope(t *testing.T) {
	secret := filepath.Join(t.TempDir(), "fixture")
	if err := os.WriteFile(secret, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	// '<' must be escaped by the Go encoder even when the upstream JSON is compact.
	address := strings.Repeat("<", 400000)
	payload := `{"data":{"items":[{"id":1,"return_path":"` + address + `"},{"id":2,"return_path":"` + address + `"}],"total":2}}`
	client := &http.Client{Transport: queueRoundTrip(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(payload))}, nil
	})}
	p := NewMailProvisioner(MailProvisionerOptions{AdminSecretPath: secret, HTTPClient: client})
	queue, err := p.QueryMailQueue(context.Background(), types.MailQueueQueryReq{Limit: 50})
	if err != nil || len(queue.Messages) != 1 || !queue.Truncated {
		t.Fatalf("expanded payload: %d messages, truncated=%v: %v", len(queue.Messages), queue.Truncated, err)
	}
}
