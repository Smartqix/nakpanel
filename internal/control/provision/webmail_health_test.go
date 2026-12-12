package provision

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSharedWebmailRequiresTrustedRoundcubeAndFreshProbe(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/wrong" {
			w.Header().Set("X-Nakpanel-Webmail", "roundcube")
		}
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "/", 302)
			return
		}
		if r.URL.Path == "/broken" {
			w.WriteHeader(503)
		}
		if r.URL.Path == "/missing" {
			return
		}
		fmt.Fprint(w, `<form><input name="_user"><input name='_pass' type="password"></form>`)
	}))
	defer srv.Close()
	for _, path := range []string{"/", "/wrong", "/missing", "/redirect", "/broken"} {
		if webmailLoginReady(context.Background(), srv.Client(), srv.URL+path) != (path == "/") {
			t.Errorf("path %s", path)
		}
	}
	if webmailLoginReady(context.Background(), http.DefaultClient, srv.URL+"/") {
		t.Error("accepted untrusted TLS")
	}
	now := time.Now()
	for _, age := range []int64{-1, 0, 300, 600, 620} {
		if (verifiedWebmail("webmail.provider.test", now.Unix()-age, now) != "") != (age >= 0 && age < 600) {
			t.Fatal(age)
		}
	}
}
