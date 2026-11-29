package plugin

import (
	"context"
	"database/sql"

	"brain/internal/database"
	"brain/internal/project"
)

// Keep native inventory inside the relational storage adapter. Other plugin
// inventories continue to use their existing compatibility provider.
func (p relationalStoragePlanner) AdminInventory(projectID, pluginID, kind, capability, after string, limit int) (AdminInventoryPage, error) {
	return p.AdminInventorySearch(projectID, pluginID, kind, capability, after, "", limit, nil)
}

func (p relationalStoragePlanner) AdminInventoryScoped(projectID, pluginID, kind, capability, after string, limit int, filter AdminInventoryFilter) (AdminInventoryPage, error) {
	return p.AdminInventorySearch(projectID, pluginID, kind, capability, after, "", limit, &filter)
}

func (p relationalStoragePlanner) AdminInventorySearch(projectID, pluginID, kind, capability, after, search string, limit int, filter *AdminInventoryFilter) (AdminInventoryPage, error) {
	if pluginID != "database" {
		return p.legacyStoragePlanner.AdminInventorySearch(projectID, pluginID, kind, capability, after, search, limit, filter)
	}
	if kind != "table_names" || capability != "database.schema.read" {
		return AdminInventoryPage{}, ErrGrantDenied
	}
	if p.relational == nil {
		return AdminInventoryPage{}, ErrAdminInventoryUnavailable
	}
	scope := database.TableInventoryScope{AllowAll: true}
	if filter != nil {
		scope = database.TableInventoryScope{
			AllowAll: filter.AllowAll, DenyAll: filter.DenyAll, Restricted: filter.Restricted,
			Allowed: filter.Allowed, Denied: filter.Denied, GrantKeys: filter.GrantKeys,
		}
	}
	// The registry holds its readiness and installation read locks and has
	// already checked the actual operator and exact inventory policy. The
	// internal database actor only enumerates catalog metadata; it never
	// inherits an operator identity or reads application rows.
	ctx := project.WithCaller(context.Background(), projectID, "system:admin-inventory")
	var names []string
	err := p.relational.WithinProject(ctx, true, func(ctx context.Context, tx *sql.Tx, ns database.Namespace) error {
		var err error
		names, err = database.ListTablesFiltered(ctx, tx, ns, after, search, limit, scope)
		return err
	}, func() error { return nil })
	if err != nil {
		return AdminInventoryPage{}, relationalError(err)
	}
	page := AdminInventoryPage{Rows: make([]AdminInventoryRow, 0, limit)}
	for _, name := range names {
		if len(page.Rows) == limit {
			page.Next = page.Rows[limit-1].Key
			break
		}
		page.Rows = append(page.Rows, AdminInventoryRow{Key: name})
	}
	return page, nil
}
