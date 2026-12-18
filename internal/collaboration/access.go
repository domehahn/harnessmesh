package collaboration

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/domehahn/harnessmesh/internal/protocol"
	"github.com/domehahn/harnessmesh/internal/tenant"
)

// ErrSpaceAccessDenied is the sentinel every SpaceAccessError unwraps to, so
// transports can map an authorization refusal to 403 with errors.Is without
// string matching.
var ErrSpaceAccessDenied = errors.New("collaboration access denied")

// SpaceAccessError reports why an authenticated participant was refused
// access to a collaboration space or session.
type SpaceAccessError struct {
	Participant string
	SpaceID     string
	Reason      string
}

func (e *SpaceAccessError) Error() string {
	return fmt.Sprintf("participant %q may not access %q: %s", e.Participant, e.SpaceID, e.Reason)
}

func (e *SpaceAccessError) Unwrap() error { return ErrSpaceAccessDenied }

// SpaceTenant returns the tenant a collaboration space was created under
// (CreateSpace records it in Metadata["tenant"] when the creating request
// carried a tenant identity), or "" for an untenanted (single-tenant/local)
// space.
func SpaceTenant(space *protocol.CollaborationSpace) string {
	if space == nil || space.Metadata == nil {
		return ""
	}
	v, _ := space.Metadata["tenant"].(string)
	return strings.TrimSpace(v)
}

// IsSpaceMember reports whether participantID is a member of space: either a
// listed participant or the space's designated writer.
func IsSpaceMember(space *protocol.CollaborationSpace, participantID string) bool {
	participantID = strings.TrimSpace(participantID)
	if space == nil || participantID == "" {
		return false
	}
	if space.WriterParticipant != "" && space.WriterParticipant == participantID {
		return true
	}
	if _, ok := space.Participants[participantID]; ok {
		return true
	}
	for _, p := range space.Participants {
		if p.ID == participantID {
			return true
		}
	}
	return false
}

// checkTenantBoundary enforces the tenant model that exists in HarnessMesh:
// a resource tagged with a tenant is visible only to a request whose
// authenticated tenant.Identity carries the same tenant, and a request that
// carries a tenant identity can never see an untagged or other-tenant
// resource. A request with no tenant identity (local static-token
// transports) can only see untagged resources. This fails closed in both
// directions, mirroring the dashboard's tenant filter.
func checkTenantBoundary(ctx context.Context, resourceTenant string) (string, bool) {
	identity, err := tenant.FromContext(ctx)
	if err != nil {
		if resourceTenant != "" {
			return "resource is tenant-scoped but the request carries no tenant identity", false
		}
		return "", true
	}
	if resourceTenant != identity.Tenant {
		return "resource belongs to a different tenant", false
	}
	return "", true
}

// CheckSpaceAccess authorizes participantID (which must already be bound to
// the authenticated identity by the caller - never taken from a request
// field) against an already-loaded space: tenant boundary first, then space
// membership.
func (e *Engine) CheckSpaceAccess(ctx context.Context, space *protocol.CollaborationSpace, participantID string) error {
	if space == nil {
		return &protocol.SpaceNotFoundError{}
	}
	if strings.TrimSpace(participantID) == "" {
		return &SpaceAccessError{Participant: participantID, SpaceID: space.ID, Reason: "no authenticated participant"}
	}
	if reason, ok := checkTenantBoundary(ctx, SpaceTenant(space)); !ok {
		return &SpaceAccessError{Participant: participantID, SpaceID: space.ID, Reason: reason}
	}
	if !IsSpaceMember(space, participantID) {
		return &SpaceAccessError{Participant: participantID, SpaceID: space.ID, Reason: "not a member of the space"}
	}
	return nil
}

// AuthorizeSpaceAccess loads spaceID and authorizes participantID against it
// (see CheckSpaceAccess). A missing space yields *protocol.SpaceNotFoundError.
func (e *Engine) AuthorizeSpaceAccess(ctx context.Context, spaceID, participantID string) (*protocol.CollaborationSpace, error) {
	if strings.TrimSpace(spaceID) == "" {
		return nil, fmt.Errorf("space_id is required")
	}
	space, err := e.store.GetSpace(ctx, spaceID)
	if err != nil {
		return nil, err
	}
	if space == nil {
		return nil, &protocol.SpaceNotFoundError{SpaceID: spaceID}
	}
	if err := e.CheckSpaceAccess(ctx, space, participantID); err != nil {
		return nil, err
	}
	return space, nil
}

// AuthorizeSessionAccess authorizes participantID for session-scoped
// resources (findings, evidence/artifacts).
//
// Spaces and sessions share one ID namespace: the store mirrors every space
// into the sessions table (without its participants or tenant), and bridge
// clients commonly use a space ID as the session ID. So if sessionID names a
// collaboration space, the space is the authoritative record and is
// authorized with CheckSpaceAccess. Otherwise the session's tenant must
// match the request's tenant and participantID must be one of the
// session's participants (or its writer). If neither exists the result is a
// not-found error - access is never granted to an unknown scope.
func (e *Engine) AuthorizeSessionAccess(ctx context.Context, sessionID, participantID string) error {
	if strings.TrimSpace(sessionID) == "" {
		return fmt.Errorf("session_id is required")
	}
	if strings.TrimSpace(participantID) == "" {
		return &SpaceAccessError{Participant: participantID, SpaceID: sessionID, Reason: "no authenticated participant"}
	}
	space, err := e.store.GetSpace(ctx, sessionID)
	var spaceNotFound *protocol.SpaceNotFoundError
	switch {
	case err == nil && space != nil:
		return e.CheckSpaceAccess(ctx, space, participantID)
	case err != nil && !errors.As(err, &spaceNotFound):
		return err
	}

	sess, err := e.store.GetSession(ctx, sessionID)
	if err != nil {
		return err
	}
	if sess == nil {
		return &protocol.SessionNotFoundError{SessionID: sessionID}
	}
	if reason, ok := checkTenantBoundary(ctx, strings.TrimSpace(sess.TenantID)); !ok {
		return &SpaceAccessError{Participant: participantID, SpaceID: sessionID, Reason: reason}
	}
	if sess.WriterParticipant != "" && sess.WriterParticipant == participantID {
		return nil
	}
	if _, ok := sess.Participants[participantID]; ok {
		return nil
	}
	for _, p := range sess.Participants {
		if p.AgentName == participantID {
			return nil
		}
	}
	return &SpaceAccessError{Participant: participantID, SpaceID: sessionID, Reason: "not a participant of the session"}
}

// CheckChannelRead reports whether participantID may read channelID of an
// already-authorized space. Unknown channels and channels visible to all
// members are readable; selected-participant / selected-capability channels
// require the participant to be on the channel's allow list.
func (e *Engine) CheckChannelRead(ctx context.Context, space *protocol.CollaborationSpace, channelID, participantID string) error {
	if space == nil || channelID == "" {
		return nil
	}
	ch, err := e.store.GetChannel(ctx, space.ID, channelID)
	if err != nil || ch == nil {
		return nil
	}
	if accessErr := e.checkChannelAccess(space, ch, participantID); accessErr != nil {
		return &SpaceAccessError{Participant: participantID, SpaceID: space.ID, Reason: accessErr.Error()}
	}
	return nil
}
