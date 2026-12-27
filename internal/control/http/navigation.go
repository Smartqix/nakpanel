package panelhttp

import (
	"context"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/control/operations"
	"github.com/nakroteck/nakpanel/internal/control/web"
)

// deploymentGuideRedirect retains only an allowed hint from a same-site
// form. Never use the referring URL as the destination or as access authority.
func deploymentGuideRedirect(r *http.Request, user auth.SessionUser, target string) string {
	if r.Method != http.MethodPost || !strings.HasPrefix(target, "/sites/") {
		return target
	}
	from, err := url.Parse(sameOriginReturnPath(r))
	if err != nil || path.Clean(from.Path) != from.Path {
		return target
	}
	guide := web.DeploymentGuide(from.Query().Get("guide"))
	if guide == "" {
		return target
	}
	dest, err := url.Parse(target)
	if err != nil || dest.Query().Has("guide") {
		return target
	}
	id, tool, _ := strings.Cut(strings.TrimPrefix(dest.Path, "/sites/"), "/")
	siteID, err := strconv.ParseInt(id, 10, 64)
	if err != nil || siteID <= 0 || id != strconv.FormatInt(siteID, 10) {
		return target
	}
	switch tool {
	case "", "git", "applications", "wordpress", "access", "redis":
	default:
		return target
	}
	scope := "/sites/" + id
	if customerID := parseFormInt64Default(r, "support_customer_id", 0); user.Role == auth.RoleAdmin && customerID > 0 {
		scope = "/support/customers/" + strconv.FormatInt(customerID, 10) + scope
	}
	if from.Path != scope && !strings.HasPrefix(from.Path, scope+"/") {
		return target
	}
	values := dest.Query()
	values.Set("guide", guide)
	dest.RawQuery = values.Encode()
	return dest.String()
}

func wantsWorkspaceFragment(r *http.Request) bool {
	return (r.Method == http.MethodGet || r.Method == http.MethodPost) && r.Header.Get("X-Nakpanel-Fragment") == "main"
}

func workspaceFragmentTarget(r *http.Request) (string, bool) {
	if !wantsWorkspaceFragment(r) {
		return "", false
	}
	target := strings.TrimSpace(r.Header.Get("X-Nakpanel-Target"))
	keepShell := r.Header.Get("X-Nakpanel-Keep-Shell") == "true" || target != ""
	return target, keepShell
}

func isPrefetchRequest(r *http.Request) bool {
	for _, header := range []string{"Sec-Purpose", "Purpose"} {
		for _, value := range r.Header.Values(header) {
			for _, purpose := range strings.FieldsFunc(strings.ToLower(value), func(c rune) bool { return c == ',' || c == ';' || c == ' ' }) {
				if purpose == "prefetch" {
					return true
				}
			}
		}
	}
	return false
}

// Prefetch responses cannot change browser cookies, including cookies written
// by handlers outside the workspace authentication flow.
func prefetchRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isPrefetchRequest(r) {
			next.ServeHTTP(w, r)
			return
		}
		defer w.Header().Del("Set-Cookie")
		next.ServeHTTP(prefetchResponseWriter{ResponseWriter: w}, r)
	})
}

type prefetchResponseWriter struct{ http.ResponseWriter }

func (w prefetchResponseWriter) WriteHeader(status int) {
	w.Header().Del("Set-Cookie")
	w.ResponseWriter.WriteHeader(status)
}

func (w prefetchResponseWriter) Write(body []byte) (int, error) {
	w.Header().Del("Set-Cookie")
	return w.ResponseWriter.Write(body)
}

func (w prefetchResponseWriter) Flush() {
	w.Header().Del("Set-Cookie")
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (w prefetchResponseWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func addFragmentVary(w http.ResponseWriter) {
	existing := w.Header().Values("Vary")
	for _, h := range []string{"X-Nakpanel-Fragment", "X-Nakpanel-Target", "X-Nakpanel-Keep-Shell"} {
		if !slices.Contains(existing, h) {
			w.Header().Add("Vary", h)
		}
	}
}

// Apply the same fragment authentication contract to specialized workspace handlers
// (files, setup, removal) as to the central workspace handler.
func (s *Server) fragmentRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fragment := r.Header.Get("X-Nakpanel-Fragment") == "main"
		if fragment {
			addFragmentVary(w)
			w.Header().Set("Cache-Control", "no-store")
			if _, ok := s.currentUser(w, r); !ok {
				return
			}
		}
		// The client sends urlencoded bodies like a native submission; only forms
		// declared multipart arrive here as multipart. Parse those once so
		// ParseForm-based handlers still see their fields, within the smaller of
		// the ordinary form limit and the route's limitPostBody reader. Upload
		// handlers authenticate and parse their own multipart bodies.
		if fragment && r.Method == http.MethodPost && strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") && !strings.HasSuffix(r.URL.Path, "/files/upload") && !isMailImportMultipartPreview(r) && !strings.HasSuffix(r.URL.Path, "/certificates/custom") {
			r.Body = http.MaxBytesReader(w, r.Body, maxFormBodyBytes)
			err := r.ParseMultipartForm(maxFormBodyBytes)
			if r.MultipartForm != nil {
				defer r.MultipartForm.RemoveAll()
			}
			if err != nil || r.MultipartForm == nil || len(r.MultipartForm.File) != 0 {
				http.Error(w, "Invalid navigation form; upload files using the normal form", http.StatusBadRequest)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) renderRoutedPage(w http.ResponseWriter, r *http.Request, title string, user auth.SessionUser, data dashboard.Data, actions web.DashboardActions, view web.WorkspaceView) {
	target, keepShell := workspaceFragmentTarget(r)
	view.KeepShell = keepShell
	if view.Route == "site-detail" || view.Route == "site-files" || view.Route == "site-file-edit" {
		view.DeploymentGuide = web.DeploymentGuide(r.URL.Query().Get("guide"))
	}
	if view.Route == "site-detail" && view.Tab == "overview" && view.DeploymentGuide == "" {
		if reader, ok := s.workspace.(interface {
			SetupHint(context.Context, int64, int64) string
		}); ok {
			for _, current := range data.Sites {
				if current.ID != view.DetailID || current.SubscriptionID <= 0 || current.Delivery.Mode != "" {
					continue
				}
				hint := setupNext(reader.SetupHint(r.Context(), current.ID, current.SubscriptionID))
				if hint == "wordpress" || ((hint == "node" || hint == "python") && user.Role == auth.RoleAdmin && view.SupportCustomerID == 0) {
					view.SiteSetupNext = hint
				}
				break
			}
		}
	}
	if view.Route == "site-detail" && view.Tab == "overview" && s.operations != nil && workspaceDetailVisible(view.Route, view.DetailID, data) {
		resource := operations.Resource{Kind: operations.ResourceSite, ID: view.DetailID}
		page, err := s.operations.Page(r.Context(), user, "issues", operations.Filter{Resource: resource, Status: "open", Limit: 3})
		view.SiteIssuesUnavailable = err != nil
		for _, issue := range page.Issues {
			if issue.Resource == resource && issue.State != "resolved" {
				view.SiteIssues = append(view.SiteIssues, issue)
			}
		}
	}
	view.Target = target
	if !keepShell || view.Route == "activity" || view.Route == "dashboard" {
		s.loadOperationsView(r, user, &view)
	}
	view.InstantNavDisabled = s.disableInstantNav
	view.PasswordConfirmed = s.sessions != nil && s.sessions.RecentlyAuthenticated(user, passwordConfirmationWindow)
	if wantsWorkspaceFragment(r) {
		addFragmentVary(w)
		w.Header().Set("Cache-Control", "no-store")
		renderPage(w, r, web.RoutedFragment(title, user, data, actions, view))
		return
	}
	addFragmentVary(w)
	renderPage(w, r, web.RoutedDashboardPage(title, user, data, actions, view))
}

// The shared shell's attention and badge helpers read sites, jobs and alerts,
// never SubscriptionServices. Detail/tool bodies use only their subscription.
func workspaceServiceContext(ctx context.Context, route, rawID string) context.Context {
	id, err := strconv.ParseInt(rawID, 10, 64)
	if err != nil || id <= 0 {
		return ctx
	}
	switch route {
	case "subscription-detail":
		return dashboard.WithServiceScope(ctx, id, 0)
	case "site-detail", "site-files", "site-file-edit", "site-setup":
		return dashboard.WithServiceScope(ctx, 0, id)
	default:
		return ctx
	}
}
