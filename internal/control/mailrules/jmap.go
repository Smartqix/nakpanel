package mailrules

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
)

const sieve = "urn:ietf:params:jmap:sieve"
const endpoint = "http://127.0.0.1:8446"

type client struct {
	address, password, account string
	http                       *http.Client
}
type script struct {
	ID, Name string
	IsActive bool
}
type object = map[string]any

// The configured management listener is loopback-only, but 8446 is not a
// privileged port. Check the peer of this connection before sending credentials.
func dialManagement(ctx context.Context, network, address string) (net.Conn, error) {
	if address != "127.0.0.1:8446" {
		return nil, ErrService
	}
	conn, err := new(net.Dialer).DialContext(ctx, "tcp4", address)
	if err != nil {
		return nil, ErrService
	}
	local := conn.LocalAddr().(*net.TCPAddr)
	// On a busy host connect can return before accept has created the
	// server-side file descriptor. No credentials are written while waiting.
	for attempt := 0; attempt < 4; attempt++ {
		table, e := os.Open("/proc/net/tcp")
		if e != nil {
			break
		}
		rows, e := io.ReadAll(io.LimitReader(table, 4<<20))
		table.Close()
		if e == nil && rootPeer(string(rows), local.Port) {
			return conn, nil
		}
		select {
		case <-ctx.Done():
			conn.Close()
			return nil, ErrService
		case <-time.After(20 * time.Millisecond):
		}
	}
	conn.Close()
	return nil, ErrService
}
func rootPeer(table string, port int) bool {
	remote := fmt.Sprintf("0100007F:%04X", port)
	for _, line := range strings.Split(table, "\n") {
		row := strings.Fields(line)
		if len(row) > 9 && row[1] == "0100007F:20FE" && row[2] == remote && row[3] == "01" && row[7] == "0" && row[9] != "0" {
			return true
		}
	}
	return false
}
func Apply(ctx context.Context, id int64, address, password string, settings Settings) error {
	if id <= 0 || password == "" || strings.Contains(address, ":") {
		return ErrInvalid
	}
	if err := settings.Validate(address, time.Now()); err != nil {
		return err
	}
	tr := &http.Transport{DialContext: dialManagement, DisableCompression: true, MaxResponseHeaderBytes: 16384}
	defer tr.CloseIdleConnections()
	c := client{address: address, password: password, http: &http.Client{Transport: tr, Timeout: 4 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return c.apply(ctx, fmt.Sprintf("nakpanel-%d", id), settings)
}

func (c *client) request(ctx context.Context, path, mime string, body []byte, out any) error {
	method := http.MethodPost
	if body == nil {
		method = http.MethodGet
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint+path, bytes.NewReader(body))
	if err != nil {
		return ErrService
	}
	if mime != "" {
		req.Header.Set("Content-Type", mime)
	}
	req.SetBasicAuth(c.address, c.password)
	resp, err := c.http.Do(req)
	if err != nil {
		return ErrService
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 {
		return ErrPassword
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return ErrService
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil || len(data) >= 1<<20 || json.Unmarshal(data, out) != nil {
		return ErrService
	}
	return nil
}

func (c *client) call(ctx context.Context, name string, args object, out any) error {
	args["accountId"] = c.account
	body, err := json.Marshal(object{"using": []string{"urn:ietf:params:jmap:core", sieve}, "methodCalls": [][]any{{name, args, "op"}}})
	if err != nil {
		return ErrService
	}
	var response struct{ MethodResponses [][]json.RawMessage }
	if err = c.request(ctx, "/jmap/", "application/json", body, &response); err != nil {
		return err
	}
	if len(response.MethodResponses) != 1 || len(response.MethodResponses[0]) != 3 {
		return ErrService
	}
	result := response.MethodResponses[0]
	var method, token string
	if json.Unmarshal(result[0], &method) != nil || json.Unmarshal(result[2], &token) != nil || token != "op" {
		return ErrService
	}
	if method == "error" {
		var failure struct{ Type string }
		if json.Unmarshal(result[1], &failure) == nil && failure.Type == "stateMismatch" {
			return ErrConflict
		}
		return ErrService
	}
	if method != name || json.Unmarshal(result[1], out) != nil {
		return ErrService
	}
	return nil
}

var accountID = regexp.MustCompile("^[a-zA-Z0-9_-]{1,64}$")

func (c *client) current(ctx context.Context, name string, allowOther bool) (script, string, error) {
	var scripts struct {
		AccountID, State string
		List             []script
	}
	if err := c.call(ctx, "SieveScript/get", object{"properties": []string{"id", "name", "isActive"}}, &scripts); err != nil {
		return script{}, "", err
	}
	if scripts.AccountID != c.account || scripts.State == "" || scripts.List == nil {
		return script{}, "", ErrService
	}
	var previous script
	for _, s := range scripts.List {
		if s.Name == name {
			if s.ID == "" || previous.ID != "" {
				return script{}, "", ErrConflict
			}
			previous = s
		} else if s.IsActive && !allowOther {
			return script{}, "", ErrConflict
		}
	}
	return previous, scripts.State, nil
}
func (c *client) apply(ctx context.Context, name string, settings Settings) error {
	var session struct {
		Username        string
		PrimaryAccounts map[string]string
	}
	if err := c.request(ctx, "/.well-known/jmap", "", nil, &session); err != nil {
		return err
	}
	c.account = session.PrimaryAccounts[sieve]
	if !accountID.MatchString(c.account) || session.Username != c.address {
		return ErrService
	}
	previous, state, err := c.current(ctx, name, settings.Empty())
	if err != nil {
		return err
	}
	if settings.Empty() && previous.ID == "" {
		return nil
	}
	set := object{"ifInState": state}
	if !settings.Empty() {
		var upload struct{ AccountID, BlobID string }
		if err = c.request(ctx, "/jmap/upload/"+c.account+"/", "application/sieve", []byte(settings.script()), &upload); err != nil {
			return err
		}
		if upload.AccountID != c.account || upload.BlobID == "" {
			return ErrService
		}
		if previous.ID == "" {
			set["create"] = object{"new": object{"name": name, "blobId": upload.BlobID}}
			set["onSuccessActivateScript"] = "#new"
		} else {
			set["update"] = object{previous.ID: object{"blobId": upload.BlobID}}
			set["onSuccessActivateScript"] = previous.ID
		}
	} else if previous.IsActive {
		set["onSuccessDeactivateScript"] = true
	}
	if !settings.Empty() || previous.IsActive {
		if err = c.change(ctx, set); err != nil {
			return err
		}
		previous, state, err = c.current(ctx, name, settings.Empty())
		if err != nil {
			return err
		}
		if previous.IsActive == settings.Empty() {
			return ErrService
		}
	}
	if settings.Empty() && previous.ID != "" {
		if err = c.change(ctx, object{"ifInState": state, "destroy": []string{previous.ID}}); err != nil {
			return err
		}
		previous, _, err = c.current(ctx, name, settings.Empty())
		if err != nil {
			return err
		}
		if previous.ID != "" {
			return ErrService
		}
	}
	return nil
}
func (c *client) change(ctx context.Context, args object) error {
	var result struct {
		AccountID, NewState                  string
		NotCreated, NotUpdated, NotDestroyed object
		Created, Updated                     object
		Destroyed                            []string
	}
	if err := c.call(ctx, "SieveScript/set", args, &result); err != nil {
		return err
	}
	if result.AccountID != c.account || result.NewState == "" || len(result.NotCreated)+len(result.NotUpdated)+len(result.NotDestroyed) != 0 {
		return ErrService
	}
	if args["create"] != nil && len(result.Created) != 1 || args["update"] != nil && len(result.Updated) != 1 || args["destroy"] != nil && len(result.Destroyed) != 1 {
		return ErrService
	}
	return nil
}
