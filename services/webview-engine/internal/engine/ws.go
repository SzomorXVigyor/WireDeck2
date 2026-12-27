package engine

import (
	"context"
	"time"

	"github.com/google/uuid"

	"wiredeck/pkg/internalclient"
)

// WebSocket ticket prep (pre-upgrade auth)

func (s *Service) IssueWSTicket(scopeID, userID uuid.UUID, az *internalclient.SiteAuthzResponse) (string, time.Time, error) {
	physSiteID := scopeID
	t := WSTicket{
		UserID:  userID,
		SiteID:  physSiteID,
		ScopeID: scopeID,
	}
	if az != nil {
		if az.SiteID != uuid.Nil {
			t.SiteID = az.SiteID
		}
		if az.ScopeType == "PORTAL" && az.PortalID != nil {
			pid := *az.PortalID
			t.PortalID = &pid
			t.AllowedEndpoints = append([]string(nil), az.AllowedEndpoints...)
			t.DisplayName = az.DisplayName
			if az.Capabilities != nil {
				t.HideOperatorIdentity = az.Capabilities.Alarms.HideOperatorIdentity
			}
		}
	}
	return s.hub.IssueScopedTicket(t)
}

func (s *Service) PrepareWS(ctx context.Context, rawTicket string) (WSTicket, error) {
	ticket, err := s.hub.ConsumeTicket(rawTicket)
	if err != nil {
		return WSTicket{}, ErrInvalidTicket
	}
	scopeID := ticket.ScopeID
	if scopeID == uuid.Nil {
		scopeID = ticket.SiteID
	}
	authz, err := s.cache.CheckAuthz(ctx, scopeID, ticket.UserID)
	if err != nil || !authz.Allowed || !authz.WebviewEnabled || (!s.devDirectDial && !authz.IsActive) {
		return WSTicket{}, ErrForbidden
	}
	if authz.ScopeType == "PORTAL" && authz.PortalID != nil {
		pid := *authz.PortalID
		ticket.SiteID = authz.SiteID
		ticket.ScopeID = pid
		ticket.PortalID = &pid
		ticket.AllowedEndpoints = append([]string(nil), authz.AllowedEndpoints...)
		ticket.DisplayName = authz.DisplayName
		isOp := authz.IsPlatformAdmin || authz.Role == "SITE_OPERATOR"
		ticket.HideOperatorIdentity = !isOp
		if !isOp && authz.Capabilities != nil && authz.Capabilities.Alarms.HideOperatorIdentity {
			ticket.HideOperatorIdentity = true
		}
	}
	return ticket, nil
}

// Lifecycle drain, member revocation, and site deletion

func (s *Service) DrainSite(siteID uuid.UUID) {
	s.providers.DrainSite(siteID)
	s.hub.DisconnectSite(siteID)
}

// HandleMemberRemoved immediately disconnects the user's active telemetry WebSockets on that site.
func (s *Service) HandleMemberRemoved(siteID, userID uuid.UUID) {
	if s.hub != nil {
		s.hub.DisconnectUserSite(siteID, userID)
	}
}

// HandleUserRevoked disconnects all of the user's active telemetry WebSockets.
func (s *Service) HandleUserRevoked(userID uuid.UUID) {
	if s.hub != nil {
		s.hub.DisconnectUser(userID)
	}
}
