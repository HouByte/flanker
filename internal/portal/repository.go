package portal

import (
	"context"
	"time"

	"github.com/HouByte/flanker/internal/platform"
)

// Repository persists publications and visitor sessions.
type Repository interface {
	ListPublications(ctx context.Context) ([]Publication, error)
	GetPublication(ctx context.Context, publicationID platform.ID, includeDeleted bool) (Publication, error)
	GetPublicationBySlug(ctx context.Context, slug string, includeDeleted bool) (Publication, error)
	CreatePublication(ctx context.Context, publication Publication) (Publication, error)
	UpdatePublication(ctx context.Context, expectedRevision platform.Revision, publication Publication) (Publication, error)
	DeletePublication(ctx context.Context, publicationID platform.ID, expectedRevision platform.Revision, now time.Time) (Publication, error)

	CreateSession(ctx context.Context, session Session) (Session, error)
	GetSession(ctx context.Context, sessionID platform.ID, includeDeleted bool) (Session, error)
	UpdateSessionActivity(ctx context.Context, sessionID platform.ID, title string, now time.Time) (Session, error)
	ListSessionsByVisitor(ctx context.Context, visitorKey string) ([]Session, error)
	ListPortalSessions(ctx context.Context, publicationID *platform.ID) ([]Session, error)
	GetPortalSettings(ctx context.Context) (PortalSettings, error)
	UpdatePortalSettings(ctx context.Context, expectedRevision platform.Revision, settings PortalSettings) (PortalSettings, error)
}
