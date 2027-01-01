package panelhttp

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/control/provision"
	controlquota "github.com/nakroteck/nakpanel/internal/control/quota"
	"github.com/nakroteck/nakpanel/internal/control/web"
	controlwordpress "github.com/nakroteck/nakpanel/internal/control/wordpress"
	"github.com/nakroteck/nakpanel/internal/site"
	"github.com/nakroteck/nakpanel/internal/types"
)

type websiteCreateInput struct {
	Delivery       types.WebDelivery
	PHPVersion     string
	SubscriptionID int64
	Domain         string
	Kind           string
	Guide          string
	WordPress      controlwordpress.InstallInput
	GeneratedPass  bool
	SecureWithSSL  bool
	IncludeWWW     bool
}

func parseWebsiteCreateInput(r *http.Request) (websiteCreateInput, error) {
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	var err error
	if mediaType == "multipart/form-data" {
		err = r.ParseMultipartForm(32 << 10)
		if r.MultipartForm != nil {
			defer r.MultipartForm.RemoveAll()
		}
	} else {
		err = r.ParseForm()
	}
	if err != nil {
		return websiteCreateInput{}, err
	}
	input := websiteCreateInput{
		IncludeWWW:     r.PostForm.Get("include_www") == "true",
		SecureWithSSL:  r.Form.Get("secure_with_ssl") == "true",
		SubscriptionID: parseFormInt64Default(r, "subscription_id", 0),
		Domain:         strings.ToLower(strings.TrimSpace(r.Form.Get("domain"))),
		Kind:           strings.ToLower(strings.TrimSpace(r.Form.Get("website_type"))),
	}
	if input.SubscriptionID <= 0 || input.Domain == "" {
		return input, errors.New("select a subscription and enter a domain")
	}
	return parseWebsiteOptions(r, input)
}

func parseWebsiteOptions(r *http.Request, input websiteCreateInput) (websiteCreateInput, error) {
	switch input.Kind {
	case "node", "python":
		return input, nil
	case "alias", "forward", "dns", "mail", "static":
		input.Delivery = types.WebDelivery{Mode: input.Kind, Target: site.NormalizeDomain(r.PostForm.Get("destination"))}
		if input.Kind == "static" && r.PostForm.Get("spa") == "true" {
			input.Delivery.Mode = "spa"
		}
		return input, site.ValidateDelivery(site.NormalizeDomain(input.Domain), input.Delivery, input.SecureWithSSL)
	case "php", "git", "laravel":
		if input.Kind == "php" {
			input.Guide = r.PostForm.Get("source")
			switch input.Guide {
			case "", "blank", "zip", "git":
			default:
				return input, errors.New("invalid deployment source")
			}
		}
		input.PHPVersion = strings.TrimSpace(r.PostForm.Get("php_version"))
		return input, nil
	case "wordpress":
		input.WordPress = controlwordpress.InstallInput{
			Title:         strings.TrimSpace(r.Form.Get("site_title")),
			AdminUser:     strings.TrimSpace(r.Form.Get("admin_user")),
			AdminEmail:    strings.TrimSpace(r.Form.Get("admin_email")),
			AdminPassword: r.Form.Get("admin_password"),
			Version:       "latest",
		}
		if input.WordPress.Title == "" {
			input.WordPress.Title = input.Domain
		}
		if input.WordPress.AdminUser == "" {
			input.WordPress.AdminUser = "siteadmin"
		}
		if input.WordPress.AdminPassword == "" {
			secret := make([]byte, 24)
			if _, err := rand.Read(secret); err != nil {
				return input, err
			}
			input.WordPress.AdminPassword = base64.RawURLEncoding.EncodeToString(secret)
			input.GeneratedPass = true
		}
		validated, err := controlwordpress.ValidateInstallInput(input.WordPress)
		input.WordPress = validated
		return input, err
	default:
		return input, errors.New("choose a website type")
	}
}

func (s *Server) handleCreateWebsite(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	if actor.Role != auth.RoleAdmin && actor.Role != auth.RoleClient && actor.Role != auth.RoleReseller {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Pragma", "no-cache")
	input, err := parseWebsiteCreateInput(r)
	if err != nil {
		s.writeWebsiteCreateError(w, r, actor, http.StatusBadRequest, "Review the website details and try again.", input)
		return
	}
	if s.sites == nil || (input.Kind == "wordpress" && s.wordpress == nil) {
		s.writeWebsiteCreateError(w, r, actor, http.StatusServiceUnavailable, "Website setup is temporarily unavailable.", input)
		return
	}
	if actor.Role == auth.RoleAdmin {
		if supportID := parseFormInt64Default(r, "support_customer_id", 0); supportID > 0 {
			if s.workspace == nil {
				http.NotFound(w, r)
				return
			}
			customerID, lookupErr := s.workspace.CustomerIDForSubscription(r.Context(), input.SubscriptionID)
			if lookupErr != nil || customerID != supportID {
				http.NotFound(w, r)
				return
			}
		}
	}
	r = r.WithContext(provision.WithSiteRuntimeCheck(r.Context()))
	if msg := s.websiteGate(r, actor, 0, input); msg != "" {
		s.writeWebsiteCreateError(w, r, actor, http.StatusBadRequest, msg, input)
		return
	}
	if input.Kind == "wordpress" {
		if err := s.wordpress.PreflightNewSite(r.Context(), actor, input.SubscriptionID); err != nil {
			if errors.Is(err, controlwordpress.ErrNotFound) {
				http.NotFound(w, r)
				return
			}
			s.writeWebsiteCreateError(w, r, actor, http.StatusBadRequest, wordpressPreflightMessage(err), input)
			return
		}
	}
	siteID, err := s.sites.CreateSiteFor(r.Context(), actor, actor.ID, types.CreateSiteReq{
		Limits: types.SiteResourceLimits{Delivery: input.Delivery}, PHPVersion: input.PHPVersion,
		IncludeWWW: input.IncludeWWW, SecureWithSSL: input.SecureWithSSL,
		SubscriptionID: input.SubscriptionID,
		Domain:         input.Domain,
	})
	if err != nil {
		if refusedAccess(err) {
			http.NotFound(w, r)
			return
		}
		if field, message := explainFormError("Could not create website", err); field != "" && wantsSPAJSON(r) {
			writeSPAJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": message, "field": field})
			return
		}
		s.writeWebsiteCreateError(w, r, actor, http.StatusBadRequest, websiteCreateMessage(err), input)
		return
	}
	customerID := int64(0)
	if s.workspace != nil {
		customerID, _ = s.workspace.CustomerIDForSubscription(r.Context(), input.SubscriptionID)
	}
	s.recordAudit(r.Context(), actor, customerID, input.SubscriptionID, "site.queued", "site", siteID, map[string]any{"domain": input.Domain, "website_type": input.Kind, "source": input.Guide})
	result, statusURL := s.finishWebsite(r, actor, siteID, input)
	if wantsSPAJSON(r) {
		writeSPAJSON(w, http.StatusAccepted, map[string]any{
			"ok": true, "site_id": siteID, "website_type": input.Kind, "operation_id": result.OperationID,
			"redirect": result.Redirect, "notice": result.Message, "partial": result.Partial,
			"admin_user": result.AdminUser, "admin_password": result.AdminPassword,
			"status_url": statusURL, "setup_url": result.SetupURL, "kind": "website", "domain": input.Domain, "ssl_requested": input.SecureWithSSL,
		})
		return
	}
	if input.Kind != "wordpress" {
		http.Redirect(w, r, result.SetupURL, http.StatusSeeOther)
		return
	}
	s.renderWebsiteCreatePage(w, r, actor, http.StatusAccepted, input, "", &result)
}

func (s *Server) finishWebsite(r *http.Request, actor auth.SessionUser, siteID int64, input websiteCreateInput) (web.SiteCreationResult, string) {
	result := web.SiteCreationResult{SiteID: siteID, Domain: input.Domain, Kind: input.Kind, Message: "Website setup is underway."}
	result.Redirect = "/sites/" + strconv.FormatInt(siteID, 10)
	switch input.Kind {
	case "node", "python":
		result.Redirect += "?tab=applications&runtime=" + input.Kind
		result.Message = "Hosting is being prepared. Review your application package and verify its health before switching traffic."
	case "dns", "mail":
		result.Redirect += "?tab=" + input.Kind
		result.Message = map[string]string{"mail": "Setting up the mail domain. Verify delivery records and create a mailbox next.", "dns": "Preparing DNS. Review the zone and confirm delegation at your registrar."}[input.Kind]
	case "alias", "forward":
		result.Message = "Redirect reserved. Point the source domain to this server and verify HTTPS."
	case "static":
		result.Message = "When setup finishes, open Files and upload index.html and its assets to public_html."
	case "php":
		result.Message = "When setup finishes, upload your PHP files to public_html using Files or SFTP."
	case "laravel":
		result.Redirect += "/git"
		result.Message = "Next, connect Git with No deployment. Pull your code, then select Laravel in Applications."
	case "git":
		result.Redirect += "/git"
		result.Message = "Hosting is being prepared. Connect the repository when the website is ready."
	case "wordpress":
		_, operation, installErr := s.wordpress.Install(r.Context(), actor, siteID, input.WordPress)
		if installErr != nil {
			result.Partial = true
			result.Redirect += "/wordpress"
			result.Message = "Hosting was created, but WordPress setup could not start. Open the website to retry installation."
		} else {
			result.OperationID = operation.ID
			result.Redirect += "/wordpress"
			result.Message = "Hosting and WordPress setup are underway."
			result.AdminUser = input.WordPress.AdminUser
			if input.GeneratedPass {
				result.AdminPassword = input.WordPress.AdminPassword
			}
		}
	}
	input.WordPress.AdminPassword = ""
	result.Redirect = supportRedirectPath(r, actor, result.Redirect)
	result.SetupURL = supportRedirectPath(r, actor, "/sites/"+strconv.FormatInt(siteID, 10)+"/setup")
	statusURL := result.SetupURL + "/status"
	next := setupNext(input.Kind)
	if input.Guide != "" {
		next = input.Guide
	}
	if next == "zip" || next == "blank" || next == "git" || next == "laravel" {
		result.Redirect = supportRedirectPath(r, actor, "/sites/"+strconv.FormatInt(siteID, 10)+"?tab=overview&guide="+next)
		result.Message = "Hosting is being prepared. Continue with the deployment checklist when ready."
	}
	if next != "" {
		result.SetupURL += "?next=" + next
		statusURL += "?next=" + next
	}
	return result, statusURL
}

func (s *Server) websiteGate(r *http.Request, actor auth.SessionUser, planID int64, input websiteCreateInput) string {
	kind := input.Kind
	if input.Guide == "git" {
		kind = "git"
	}
	native := kind == "node" || kind == "python"
	if native && (actor.Role != auth.RoleAdmin || s.nativeApps == nil || r.Form.Has("support_customer_id")) {
		return "Native application setup requires a server administrator."
	}
	if planID == 0 && !native && kind != "git" && kind != "laravel" && kind != "wordpress" {
		return ""
	}
	policy, caps, err := s.sites.WebsitePolicy(r.Context(), actor, planID, input.SubscriptionID, native || kind == "wordpress")
	if errors.Is(err, context.DeadlineExceeded) {
		return websiteCreateMessage(err)
	}
	if err != nil {
		return websitePolicyMessage(err)
	}
	if msg := web.WebsiteBlock(kind, policy, caps); msg != "" {
		return msg
	}
	if planID > 0 {
		// Site creation requires a ready PHP runtime even for a non-PHP
		// delivery mode. Check before committing a customer and subscription.
		limits := controlquota.Limits{PHPAllowlist: strings.Join(policy.PHP.AllowedVersions, ","), DefaultPHPVersion: policy.PHP.DefaultVersion}
		if _, err := controlquota.ResolveReadyPHPVersion(limits, input.PHPVersion, controlquota.ReadyPHPVersions(caps)); err != nil {
			return "Choose a ready PHP version allowed by this plan before creating the subscription."
		}
		if input.SecureWithSSL && (!policy.Permissions.TLS || !caps.ACMEAvailable) {
			return "Free SSL is unavailable for this plan or server. Review SSL settings or continue without SSL."
		}
	}
	return ""
}

func wordpressPreflightMessage(err error) string {
	switch {
	case errors.Is(err, controlwordpress.ErrDisabled):
		return "WordPress is not included in this subscription. Choose PHP website or ask your provider to enable WordPress."
	case errors.Is(err, controlwordpress.ErrLimitReached):
		return "This subscription has reached its WordPress website limit."
	case errors.Is(err, controlwordpress.ErrDatabaseLimit):
		return "WordPress needs a database, but this subscription has reached its database limit."
	case errors.Is(err, controlwordpress.ErrInactive):
		return "This subscription is not active."
	default:
		return "WordPress setup could not be checked right now. Try again shortly."
	}
}

// websitePolicyMessage explains why the plan or subscription could not be used.
func websitePolicyMessage(err error) string {
	if errors.Is(err, provision.ErrForbidden) || errors.Is(err, sql.ErrNoRows) {
		return "Your account cannot use this plan or subscription. Choose another one, or ask your provider for access."
	}
	return "The limits of this plan or subscription could not be read. Nothing was created. Try again."
}

func websiteCreateMessage(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "Server readiness checks timed out. Check the hosting status before retrying."
	case errors.Is(err, provision.ErrAliasTarget), errors.Is(err, provision.ErrDomainReserved), errors.Is(err, provision.ErrSubdomainRequired):
		return err.Error()
	case errors.Is(err, controlquota.ErrExceeded):
		return limitMessage(err.Error())
	case errors.Is(err, controlquota.ErrNoActiveSubscription):
		return "Select an active subscription before adding a website."
	default:
		if field, message := explainFormError("Could not create website", err); field != "" {
			return message
		}
		return "Website could not be created. Check the domain and subscription, then try again."
	}
}

func (s *Server) writeWebsiteCreateError(w http.ResponseWriter, r *http.Request, actor auth.SessionUser, status int, message string, input websiteCreateInput) {
	input.WordPress.AdminPassword = ""
	if wantsSPAJSON(r) {
		writeSPAError(w, status, message)
		return
	}
	s.renderWebsiteCreatePage(w, r, actor, status, input, message, nil)
}

func (s *Server) renderWebsiteCreatePage(w http.ResponseWriter, r *http.Request, actor auth.SessionUser, status int, input websiteCreateInput, message string, result *web.SiteCreationResult) {
	supportID := int64(0)
	if actor.Role == auth.RoleAdmin {
		supportID = parseFormInt64Default(r, "support_customer_id", 0)
	}
	sections := sectionsForRoute("site-new", "", supportID, true)
	if input.Kind == "mail" {
		sections |= dashboard.LoadServices
	}
	data, err := s.loadDashboardSections(r.Context(), actor, sections)
	if err != nil {
		http.Error(w, "Could not load website setup", http.StatusServiceUnavailable)
		return
	}
	view := web.WorkspaceView{
		Route: "site-new", Title: dashboardTitle(actor.Role), CSRFToken: csrfToken(r),
		SelectedSubscription: input.SubscriptionID, SiteCreateError: message, SiteCreateDomain: input.Domain,
		SiteCreateKind: input.Kind, DeploymentGuide: input.Guide, SiteCreateTarget: input.Delivery.Target, SiteCreateTitle: input.WordPress.Title, SiteCreateEmail: input.WordPress.AdminEmail,
		SiteCreated:   result,
		SiteCreateSSL: &input.SecureWithSSL, SiteCreateWWW: input.IncludeWWW, SiteCreateSPA: input.Delivery.Mode == "spa", SiteCreatePHP: input.PHPVersion,
	}
	if s.wordpress == nil && view.SiteCreateKind == "wordpress" {
		view.SiteCreateKind = "php"
	}
	actions := s.dashboardActions(actor)
	if actor.Role == auth.RoleAdmin {
		view.SupportCustomerID = supportID
		if view.SupportCustomerID > 0 {
			for _, customer := range data.Customers {
				if customer.ID == view.SupportCustomerID {
					name := customer.DisplayName
					if name == "" {
						name = customer.Email
					}
					view.SupportCustomerName = name
					view.Title = "Support view"
					actions = s.dashboardActions(auth.SessionUser{Role: auth.RoleClient})
					break
				}
			}
			if view.SupportCustomerName == "" {
				http.NotFound(w, r)
				return
			}
			data = filterDashboardForCustomer(data, view.SupportCustomerID)
			if view.SelectedSubscription > 0 && !workspaceDetailVisible("subscription-detail", view.SelectedSubscription, data) {
				http.NotFound(w, r)
				return
			}
		}
	}
	if r.Header.Get("X-Nakpanel-Fragment") == "main" && status < http.StatusBadRequest {
		w.Header().Set("Cache-Control", "no-store")
		addFragmentVary(w)
		s.loadOperationsView(r, actor, &view)
		view.InstantNavDisabled = s.disableInstantNav
		var body bytes.Buffer
		if err := web.RoutedFragment("Add domain", actor, data, actions, view).Render(web.WithPanelHostname(r.Context(), r.Host), &body); err != nil {
			http.Error(w, "Could not render website setup", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
		_, _ = body.WriteTo(w)
		return
	}
	view.InstantNavDisabled = s.disableInstantNav
	w.Header().Add("Vary", "X-Nakpanel-Fragment")
	var body bytes.Buffer
	if err := web.RoutedDashboardPage("Add domain", actor, data, actions, view).Render(web.WithPanelHostname(r.Context(), r.Host), &body); err != nil {
		http.Error(w, "Could not render website setup", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if status >= http.StatusBadRequest {
		w.Header().Set("X-Nakpanel-Complete-Error-Page", "1")
	}
	w.WriteHeader(status)
	_, _ = body.WriteTo(w)
}
