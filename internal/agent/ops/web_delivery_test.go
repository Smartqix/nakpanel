package ops

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/types"
)

func TestWebDeliveryLifecycle(t *testing.T) {
	for _, mode := range []string{"dns", "mail", "alias", "forward", "static", "spa"} {
		t.Run(mode, func(t *testing.T) {
			ctx := context.Background()
			tmp := t.TempDir()
			paths := SitePathConfig{HomeRoot: filepath.Join(tmp, "home"), NginxAvailableDir: filepath.Join(tmp, "available"), NginxEnabledDir: filepath.Join(tmp, "enabled"), NginxConfDir: filepath.Join(tmp, "conf"), NginxLogDir: filepath.Join(tmp, "logs"), PHPFPMLogDir: filepath.Join(tmp, "php-logs"), PHPTmpDir: filepath.Join(tmp, "tmp")}
			r := &recordingReloader{}
			p := NewSiteProvisioner(SiteProvisionerOptions{Paths: paths, UserManager: &recordingUserManager{}, Reloader: r})
			d := types.WebDelivery{Mode: mode}
			if d.Redirect() {
				d.Target = "destination.test"
			}
			req := types.CreateSiteReq{SiteID: 42, SubscriptionID: 1, Username: "nps12", Domain: "source.test", PHPVersion: "8.4", SharedAccount: true, Limits: types.SiteResourceLimits{Delivery: d}}
			plan, err := NewSitePlan(req, paths)
			if err != nil {
				t.Fatal(err)
			}
			if err = p.CreateSite(ctx, req); err != nil {
				t.Fatal(err)
			}
			if _, err = os.Stat(filepath.Join(plan.Docroot, "index.php")); !os.IsNotExist(err) {
				t.Fatal("PHP placeholder created")
			}
			if !noPHPRuntime(plan) {
				t.Fatal("PHP artifacts created")
			}
			runtime := types.ApplySiteRuntimeReq{SiteID: req.SiteID, Username: req.Username, Domain: req.Domain, SharedAccount: true, CurrentPHPVersion: "8.4", DesiredPHPVersion: "8.4", Limits: req.Limits}
			if !d.NoWebsite() {
				runtime.TLSCertPath = "/cert.pem"
				runtime.TLSKeyPath = "/key.pem"
				runtime.HTTPSRedirect = true
			}
			for _, state := range []string{"active", "suspended", "active"} {
				runtime.State = state
				if err = p.ApplySiteRuntime(ctx, runtime); err != nil {
					t.Fatal(err)
				}
				if drift, err := p.SiteRuntimeDrift(ctx, runtime); err != nil || drift {
					t.Fatalf("drift %v %v", drift, err)
				}
				raw, _ := os.ReadFile(plan.NginxConfig)
				conf := string(raw)
				if strings.Contains(conf, "fastcgi_pass") || strings.Contains(conf, "return 503") != (state == "suspended") {
					t.Fatal(conf)
				}
				if state == "active" {
					if d.Redirect() != strings.Contains(conf, "return 301 https://destination.test$request_uri;") || d.NoWebsite() != !strings.Contains(conf, "listen 443 ssl") {
						t.Fatal(conf)
					}
					if mode == "static" || mode == "spa" {
						if !strings.Contains(conf, "index index.html;") || !strings.Contains(conf, "phtml") || (mode == "spa") != strings.Contains(conf, "/index.html =404") {
							t.Fatal(conf)
						}
					}
				}
			}
			for _, name := range r.services {
				if name != "nginx" {
					t.Fatal(name)
				}
			}
		})
	}
}
