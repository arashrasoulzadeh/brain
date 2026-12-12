package project

import (
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
)

var slugPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,62}$`)

func ValidateSlug(slug string) error {
	if slug == "_system" || !slugPattern.MatchString(slug) {
		return ErrInvalidID
	}
	return nil
}

func normalizedProject(id, name, slug string, settings map[string]any) (Project, error) {
	if err := ValidateID(id); err != nil {
		return Project{}, err
	}
	if slug == "" {
		slug = id
	}
	if err := ValidateSlug(slug); err != nil {
		return Project{}, err
	}
	if name == "" {
		name = id
	}
	if strings.TrimSpace(name) != name || len(name) > 128 || strings.ContainsAny(name, "\x00\r\n") {
		return Project{}, ErrInvalidID
	}
	if settings == nil {
		settings = map[string]any{}
	}
	return Project{ID: id, Active: true, Name: name, Slug: slug, Settings: settings}, nil
}

func (s *Store) CreateWithDetails(id, name, slug string, settings map[string]any) error {
	p, err := normalizedProject(id, name, slug, settings)
	if err != nil {
		return err
	}
	data, err := json.Marshal(p.Settings)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db != nil {
		// The collision check must share the write statement's snapshot. A
		// process-local mutex does not serialize independent store handles.
		result, err := s.db.Exec(`INSERT INTO projects(id,active,name,slug,settings)
			SELECT ?,1,?,?,? WHERE NOT EXISTS (SELECT 1 FROM projects WHERE id IN (?,?) OR slug IN (?,?))`,
			id, p.Name, p.Slug, string(data), id, p.Slug, id, p.Slug)
		return namespaceWriteResult(result, err)
	}
	for _, existing := range s.projects {
		if existing.ID == id || existing.ID == p.Slug || existing.Slug == id || existing.Slug == p.Slug {
			return ErrDuplicate
		}
	}
	s.projects[id] = p
	if err := s.persistLocked(); err != nil {
		delete(s.projects, id)
		return err
	}
	return nil
}

func (s *Store) ResolveNamespace(namespace string) (Project, error) {
	if namespace == "_system" || (ValidateID(namespace) != nil && ValidateSlug(namespace) != nil) {
		return Project{}, ErrInvalidID
	}
	if s.db != nil {
		// Imported or independently written data may contain an ID/slug
		// collision. Select only an unambiguous identity in one snapshot.
		return readSQLiteProject(s.db.QueryRow(`SELECT id, active, name, slug, settings FROM projects
			WHERE (id=? OR slug=?) AND (SELECT COUNT(*) FROM projects WHERE id=? OR slug=?)=1`,
			namespace, namespace, namespace, namespace))
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	var match Project
	for _, p := range s.projects {
		if p.ID == namespace || p.Slug == namespace {
			if match.ID != "" {
				return Project{}, ErrNotFound
			}
			match = p
		}
	}
	if match.ID == "" {
		return Project{}, ErrNotFound
	}
	if !match.Active {
		return Project{}, ErrInactive
	}
	return match, nil
}

func (s *Store) Configure(id, name, slug string, settings map[string]any) error {
	if err := ValidateID(id); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var current Project
	if s.db != nil {
		var settingsJSON string
		err := s.db.QueryRow(`SELECT id,active,name,slug,settings FROM projects WHERE id=?`, id).
			Scan(&current.ID, &current.Active, &current.Name, &current.Slug, &settingsJSON)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if err := json.Unmarshal([]byte(settingsJSON), &current.Settings); err != nil {
			return err
		}
	} else {
		var exists bool
		current, exists = s.projects[id]
		if !exists {
			return ErrNotFound
		}
	}
	setName, setSlug, setSettings := name != "", slug != "", settings != nil
	if name == "" {
		name = current.Name
	}
	if slug == "" {
		slug = current.Slug
	}
	p, err := normalizedProject(id, name, slug, settings)
	if err != nil {
		return err
	}
	p.Active = current.Active
	if settings == nil {
		p.Settings = current.Settings
	}
	data, err := json.Marshal(p.Settings)
	if err != nil {
		return err
	}
	if s.db != nil {
		// Omitted fields must use the current write snapshot, not values
		// read before a concurrent configuration on another store handle.
		result, err := s.db.Exec(`UPDATE projects SET
			name=CASE WHEN ? THEN ? WHEN name='' THEN id ELSE name END,
			slug=CASE WHEN ? THEN ? WHEN slug='' THEN id ELSE slug END,
			settings=CASE WHEN ? THEN ? ELSE settings END
			WHERE id=? AND NOT EXISTS (SELECT 1 FROM projects AS other WHERE other.id<>projects.id
			AND (other.id IN (projects.id, CASE WHEN ? THEN ? WHEN projects.slug='' THEN projects.id ELSE projects.slug END)
			OR other.slug IN (projects.id, CASE WHEN ? THEN ? WHEN projects.slug='' THEN projects.id ELSE projects.slug END)))`,
			setName, p.Name, setSlug, p.Slug, setSettings, string(data), id, setSlug, p.Slug, setSlug, p.Slug)
		return namespaceWriteResult(result, err)
	}
	for otherID, existing := range s.projects {
		if otherID != id && (existing.ID == slug || existing.Slug == slug) {
			return ErrDuplicate
		}
	}
	s.projects[id] = p
	if err := s.persistLocked(); err != nil {
		s.projects[id] = current
		return err
	}
	return nil
}

// A conditional namespace write affects no row when another project owns
// either identity. Preserve constraint errors from the database as well.
func namespaceWriteResult(result sql.Result, err error) error {
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return ErrDuplicate
		}
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return ErrDuplicate
	}
	return nil
}
