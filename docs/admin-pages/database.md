# Database

Route: `/{project}/ui/database`

The project-scoped Tables workspace requires a ready, enabled Tables plugin and applicable grants. Select an authorized table from inventory to browse its paginated rows and observed column profile. Add, edit or delete rows directly; create an empty table or add, rename or drop JSON fields with explicit confirmation.

The workspace carries the revision of the selected snapshot internally. There is no need to copy revision tokens or enter row indexes. If another writer changes the table, the server returns HTTP 409, refuses the stale mutation, and the workspace reloads the data. Select the intended row or column again; mutations are never silently replayed against changed indexes.

Row appends are atomic SQLite statements. Replace/delete and bulk field changes remain compare-and-swap protected. Tables are still JSON snapshot storage, not a SQL console or enforced relational schema. The profile describes observed types; adding a field affects existing rows only and does not constrain future inserts. Bulk changes remain bounded to 10,000 rows and 4 MiB. The browser refuses row edits involving unsafe integer values rather than silently rounding them.

All reads and writes go through the existing project and resource authorization paths. The original manifest API remains available for clients requiring explicit revision tokens.

See the [admin route index](README.md) and [HTTP API](../http-api.md).
