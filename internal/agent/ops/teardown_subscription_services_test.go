package ops

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"

	"github.com/nakroteck/nakpanel/internal/types"
)

// accountServicesFixture gives subscription 2 mail, DNS, webmail, a certificate
// and a database, next to subscription 3, which must not change.
type accountServicesFixture struct {
	siteTeardownFixture
	request   types.TeardownSubscriptionReq
	gone      []string
	mailboxes map[string]bool
	database  sqlmock.Sqlmock
	provision *SubscriptionTeardownProvisioner
}

type fixedDependencies []string

func (d fixedDependencies) SiteServiceDependencies(context.Context) ([]string, error) { return d, nil }

func newAccountServicesFixture(t *testing.T, dependencies fixedDependencies) *accountServicesFixture {
	t.Helper()
	f := &accountServicesFixture{siteTeardownFixture: newSiteTeardownFixture(t), mailboxes: map[string]bool{"box@addon.test": true, "keep@foreign.test": true}}
	root := filepath.Dir(f.opts.Paths.HomeRoot)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/api/principal/")
		switch {
		case !f.mailboxes[name]:
			w.Write([]byte(`{"error":"notFound"}`))
		case r.Method == http.MethodDelete:
			delete(f.mailboxes, name)
			w.Write([]byte(`{"data":null}`))
		default:
			w.Write([]byte(`{"data":{"name":"` + name + `","type":"individual"}}`))
		}
	}))
	t.Cleanup(server.Close)
	secret := filepath.Join(t.TempDir(), "admin-secret")
	writeRemovalFixture(t, secret)
	f.runner.outputs["stalwart-mail"] = []byte("0.11.8")
	f.runner.outputs["systemctl"] = []byte("LoadState=not-found\nActiveState=inactive\n")
	f.opts.Dependencies = dependencies
	f.opts.Mail = NewMailProvisioner(MailProvisionerOptions{DKIMDir: filepath.Join(root, "dkim"), AdminSecretPath: secret, ManagementURL: server.URL, Runner: f.runner})
	f.opts.DNS = NewDNSProvisioner(DNSProvisionerOptions{ZoneDir: filepath.Join(root, "zones"), IncludeDir: filepath.Join(root, "zones.d"), AggregatePath: filepath.Join(root, "named.conf.nakpanel"), ValidatorRunner: f.runner})
	f.opts.MariaDB, f.database, _ = removalDatabaseFixture(t, true)
	for _, domain := range []string{"addon.test", "foreign.test"} {
		paths := []string{filepath.Join(f.opts.Mail.dkimDir, domain, "nak1.key"), filepath.Join(f.opts.DNS.zoneDir, "db."+domain), filepath.Join(f.opts.DNS.includeDir, domain+".conf"), filepath.Join(f.opts.DNS.includeDir, domain+".nakpanel-revision.json"), filepath.Join(f.opts.Paths.NginxAvailableDir, "webmail."+domain+".conf")}
		for _, path := range paths {
			writeRemovalFixture(t, path)
		}
		if domain == "addon.test" {
			f.gone = append(f.gone, paths...)
		} else {
			f.kept = append(f.kept, paths...)
		}
	}
	f.gone = append(f.gone, f.target.NginxConfig, f.target.NginxAccessLog, f.target.PHPFPMErrorLog, filepath.Join(f.opts.CertRoot, "addon.test"), filepath.Join(f.opts.Paths.HomeRoot, "nps2"))
	f.request = types.TeardownSubscriptionReq{
		SubscriptionID: 2, Username: "nps2", HomePath: filepath.Join(f.opts.Paths.HomeRoot, "nps2"),
		SiteIDs: []int64{1, 2}, Domains: []string{"primary.test", "addon.test"},
		Databases:   []types.TeardownDatabase{{ID: 50, Name: "np2_fixture", Principal: "np2_principal"}},
		MailDomains: []string{"addon.test"}, Mailboxes: []string{"box@addon.test"},
		WebmailHosts: []string{"webmail.addon.test"}, DNSZones: []string{"addon.test"},
	}
	f.provision = NewSubscriptionTeardownProvisioner(SubscriptionTeardownOptions{
		HomeRoot: f.opts.Paths.HomeRoot, Paths: f.opts.Paths, IdentityRegistry: f.opts.IdentityRegistry, Runner: f.runner,
		TaskStateDir: filepath.Join(root, "tasks"), GitRoot: f.opts.GitRoot, StagingRoot: f.opts.StagingRoot,
		ValkeyConfigRoot: filepath.Join(root, "valkey"), ValkeyRuntimeRoot: filepath.Join(root, "valkey-run"),
		PHPApplicationStateRoot: f.opts.PHPApplicationStateRoot, Services: NewSiteTeardownProvisioner(f.opts),
	})
	return f
}

func (f *accountServicesFixture) expectDatabaseRemoval() {
	count := func(n int) *sqlmock.Rows { return sqlmock.NewRows([]string{"count"}).AddRow(n) }
	f.database.ExpectQuery("information_schema.SCHEMATA").WillReturnRows(count(1))
	f.database.ExpectQuery("mysql.user").WillReturnRows(count(1))
	f.database.ExpectQuery(regexp.QuoteMeta(databaseSharedPrincipalSQL)).WillReturnRows(count(0))
	f.database.ExpectExec(regexp.QuoteMeta("DROP DATABASE IF EXISTS `np2_fixture`")).WillReturnResult(sqlmock.NewResult(0, 1))
	f.database.ExpectExec(regexp.QuoteMeta("DROP USER IF EXISTS 'np2_principal'@'localhost'")).WillReturnResult(sqlmock.NewResult(0, 1))
}

// othersUnchanged checks the files of subscription 3 only. The fixture also
// lists files of subscription 2, which this deletion is meant to remove.
func (f *accountServicesFixture) othersUnchanged(t *testing.T) {
	t.Helper()
	for _, path := range f.kept {
		if !strings.Contains(path, "foreign") && !strings.Contains(path, "nps3") {
			continue
		}
		if raw, err := os.ReadFile(path); err != nil || string(raw) != "fixture-original" {
			t.Fatalf("another subscription changed: %s %v", path, err)
		}
	}
	if !f.mailboxes["keep@foreign.test"] {
		t.Fatal("a mailbox of another subscription was removed")
	}
}

func TestAccountDeletionErasesSharedServices(t *testing.T) {
	f := newAccountServicesFixture(t, nil)
	f.expectDatabaseRemoval()
	if _, err := f.provision.TeardownSubscription(context.Background(), f.request); err != nil {
		t.Fatal(err)
	}
	if f.mailboxes["box@addon.test"] {
		t.Fatal("the mailbox and its messages are still on the mail server")
	}
	for _, path := range f.gone {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("%s is still on the server: %v", path, err)
		}
	}
	if !f.runner.saw("systemctl", "reload", "nginx.service") {
		t.Fatal("nginx kept serving the deleted websites")
	}
	if err := f.database.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
	f.othersUnchanged(t)
}

func TestAccountDeletionContinuesAfterAnInterruption(t *testing.T) {
	f := newAccountServicesFixture(t, nil)
	f.runner.failName = "stalwart-mail"
	if _, err := f.provision.TeardownSubscription(context.Background(), f.request); err == nil {
		t.Fatal("a mail server that did not answer was reported as cleaned")
	}
	if _, err := os.Stat(f.request.HomePath); err != nil {
		t.Fatal("files were erased although the deletion had stopped", err)
	}
	f.runner.failName = ""
	f.expectDatabaseRemoval()
	if _, err := f.provision.TeardownSubscription(context.Background(), f.request); err != nil {
		t.Fatal(err)
	}
	if f.mailboxes["box@addon.test"] {
		t.Fatal("the second attempt skipped the mailbox")
	}
	f.othersUnchanged(t)
}

func TestAccountDeletionRefusesWhatTheServerNeeds(t *testing.T) {
	for _, dependency := range []string{"addon.test", "panel.addon.test", "webmail.addon.test"} {
		f := newAccountServicesFixture(t, fixedDependencies{dependency})
		if _, err := f.provision.TeardownSubscription(context.Background(), f.request); err == nil || !strings.Contains(err.Error(), "required by a server service") {
			t.Fatalf("%s: got %v", dependency, err)
		}
		if raw, err := os.ReadFile(f.target.NginxConfig); err != nil || string(raw) != "fixture-original" {
			t.Fatalf("%s: a refused deletion changed the website: %v", dependency, err)
		}
	}
}

func TestAccountDeletionRefusesNamesOutsideTheAccount(t *testing.T) {
	for name, change := range map[string]func(*types.TeardownSubscriptionReq){
		"zone":        func(r *types.TeardownSubscriptionReq) { r.DNSZones = []string{"foreign.test"} },
		"webmail":     func(r *types.TeardownSubscriptionReq) { r.WebmailHosts = []string{"webmail.foreign.test"} },
		"mailbox":     func(r *types.TeardownSubscriptionReq) { r.Mailboxes = []string{"keep@foreign.test"} },
		"mail domain": func(r *types.TeardownSubscriptionReq) { r.MailDomains = []string{"../dkim"}; r.Mailboxes = nil },
	} {
		f := newAccountServicesFixture(t, nil)
		change(&f.request)
		if _, err := f.provision.TeardownSubscription(context.Background(), f.request); err == nil {
			t.Fatalf("%s outside the account was accepted", name)
		}
		f.othersUnchanged(t)
	}
}

// A create request that failed because the name was taken leaves a record. That
// name can be the server's own login, so only marked databases are dropped.
func TestAccountDeletionLeavesDatabasesThePanelNeverCreated(t *testing.T) {
	f := newAccountServicesFixture(t, nil)
	engine, mock, _ := removalDatabaseFixture(t, false)
	marker, _ := json.Marshal(databaseOwnership{DatabaseID: 50, Name: "np2_fixture", Principal: "np2_principal"})
	if err := os.WriteFile(filepath.Join(engine.ownershipDir, "50.json"), marker, 0600); err != nil {
		t.Fatal(err)
	}
	dropped, err := engine.removeAccountDatabase(context.Background(), 2, types.TeardownDatabase{ID: 51, Name: "roundcube", Principal: "root"})
	if err != nil || dropped {
		t.Fatalf("dropped=%v err=%v", dropped, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
	f.othersUnchanged(t)
}
