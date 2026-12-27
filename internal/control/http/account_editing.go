package panelhttp

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/control/web"
	"github.com/nakroteck/nakpanel/internal/types"
)

// AccountEditor corrects and removes customers and subscriptions.
type AccountEditor interface {
	UpdateCustomer(context.Context, auth.SessionUser, types.UpdateCustomerReq) (types.Customer, error)
	DeleteCustomer(ctx context.Context, owner auth.SessionUser, customerID int64, confirmation string) error
	SubscriptionContents(ctx context.Context, owner auth.SessionUser, subscriptionID int64) (types.SubscriptionContents, error)
	DeleteSubscription(context.Context, auth.SessionUser, types.DeleteSubscriptionReq) error
	RetrySubscriptionDeletion(ctx context.Context, owner auth.SessionUser, subscriptionID int64) error
}

// accountForm checks the role, the address and the form before an edit.
func (s *Server) accountForm(w http.ResponseWriter, r *http.Request) (AccountEditor, auth.SessionUser, int64, bool) {
	user, ok := s.requireProvider(w, r)
	if !ok {
		return nil, user, 0, false
	}
	editor, available := s.quotas.(AccountEditor)
	if !available {
		http.Error(w, "Customer management is not configured", http.StatusServiceUnavailable)
		return nil, user, 0, false
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return nil, user, 0, false
	}
	if err := r.ParseForm(); err != nil {
		formFailure(w, r, "The form could not be read. Reload the page and try again.")
		return nil, user, 0, false
	}
	return editor, user, id, true
}

func (s *Server) handleUpdateCustomer(w http.ResponseWriter, r *http.Request) {
	editor, user, id, ok := s.accountForm(w, r)
	if !ok {
		return
	}
	customer, err := editor.UpdateCustomer(r.Context(), user, types.UpdateCustomerReq{
		CustomerID: id, Email: r.Form.Get("customer_email"), DisplayName: r.Form.Get("customer_name"),
		Company: r.Form.Get("company"), Notes: r.Form.Get("notes"),
	})
	if err != nil {
		formError(w, r, "Could not save the customer", err)
		return
	}
	s.recordAudit(r.Context(), user, customer.ID, 0, "customer.updated", "customer", customer.ID, nil)
	redirectAfterPost(w, r, "/customers/"+strconv.FormatInt(id, 10)+"?notice=customer-saved")
}

func (s *Server) handleDeleteCustomer(w http.ResponseWriter, r *http.Request) {
	editor, user, id, ok := s.accountForm(w, r)
	if !ok {
		return
	}
	if err := editor.DeleteCustomer(r.Context(), user, id, r.Form.Get("confirmation")); err != nil {
		formError(w, r, "Could not delete the customer", err)
		return
	}
	s.recordAudit(r.Context(), user, 0, 0, "customer.deleted", "customer", id, nil)
	redirectAfterPost(w, r, "/customers?notice=customer-deleted")
}

func (s *Server) handleDeleteSubscription(w http.ResponseWriter, r *http.Request) {
	editor, user, id, ok := s.accountForm(w, r)
	if !ok {
		return
	}
	if err := editor.DeleteSubscription(r.Context(), user, types.DeleteSubscriptionReq{
		SubscriptionID: id, Fingerprint: r.Form.Get("contents"), Confirmation: strings.TrimSpace(r.Form.Get("confirmation")),
	}); err != nil {
		formError(w, r, "Could not delete the subscription", err)
		return
	}
	s.recordAudit(r.Context(), user, 0, id, "subscription.deletion_requested", "subscription", id, nil)
	redirectAfterPost(w, r, "/subscriptions?notice=subscription-deleting")
}

func (s *Server) handleRetrySubscriptionDeletion(w http.ResponseWriter, r *http.Request) {
	editor, user, id, ok := s.accountForm(w, r)
	if !ok {
		return
	}
	if err := editor.RetrySubscriptionDeletion(r.Context(), user, id); err != nil {
		formError(w, r, "Could not continue the deletion", err)
		return
	}
	s.recordAudit(r.Context(), user, 0, id, "subscription.deletion_retried", "subscription", id, nil)
	redirectAfterPost(w, r, "/subscriptions?notice=subscription-deleting")
}

// loadSubscriptionContents reads what a deletion would remove, fresh for each
// view. While a deletion is under way, every tab says how it is doing.
func (s *Server) loadSubscriptionContents(ctx context.Context, user auth.SessionUser, data dashboard.Data, view *web.WorkspaceView) error {
	if view.Route != "subscription-detail" {
		return nil
	}
	deleting := slices.ContainsFunc(data.Subscriptions, func(subscription types.SubscriptionSummary) bool {
		return subscription.ID == view.DetailID && subscription.Deleting
	})
	editor, ok := s.quotas.(AccountEditor)
	if !ok || user.Role == auth.RoleClient || view.SupportCustomerID > 0 {
		if view.Tab == "delete" {
			view.Tab = "overview"
		}
		return nil
	}
	if view.Tab != "delete" && !deleting {
		return nil
	}
	contents, err := editor.SubscriptionContents(ctx, user, view.DetailID)
	if err != nil {
		return errors.New("subscription contents are unavailable")
	}
	view.SubscriptionContents = &contents
	return nil
}
