package contacts

import "context"

// Repository defines the interface for contact data access
type Repository interface {
	ListWorkspaceMatters(ctx context.Context, schema, tenantID, actor, matterID string) ([]MatterWorkspaceRow, error)
	SetMatterMetadata(ctx context.Context, schema, tenantID, matterID, actor string, metadata MatterMetadata, expected *MatterMetadata, tags *[]string) error
	CanViewMatter(ctx context.Context, schema, tenantID, matterID, userID string) (bool, error)
	ListVisibleMatters(ctx context.Context, schema, tenantID, contactID, userID string) ([]Matter, error)
	GetVisibleMatter(ctx context.Context, schema, tenantID, matterID, userID string) (*Matter, error)
	GetMatterAccess(ctx context.Context, schema, tenantID, matterID, actorID string) (*MatterAccess, error)
	SetMatterAccess(ctx context.Context, schema, tenantID, matterID, actorID string, restricted bool, userIDs []string) error
	CreateMatter(ctx context.Context, schema string, matter *Matter) error
	ListMatters(ctx context.Context, schema, tenantID, contactID string) ([]Matter, error)
	GetMatter(ctx context.Context, schema, tenantID, matterID string) (*Matter, error)
	SearchMatters(ctx context.Context, schema, tenantID, userID, query string) ([]MatterSearchResult, error)
	Create(ctx context.Context, schemaName string, contact *Contact) error
	GetByID(ctx context.Context, schemaName, tenantID, contactID string) (*Contact, error)
	List(ctx context.Context, schemaName, tenantID string, filter *ContactFilter) ([]Contact, error)
	// Update saves the contact; tags are written only when writeTags is set.
	Update(ctx context.Context, schemaName string, contact *Contact, writeTags bool) error
	Delete(ctx context.Context, schemaName, tenantID, contactID string) error
}
