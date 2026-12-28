package risk

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/wargasipil/trade_harness/permission"
)

// PermissionSource gives the Guard the approved menu and each track's
// current permission. The Guard validates the permission against the menu
// (permission.Validate) and then asks permission.Allows on every entry.
type PermissionSource interface {
	// Menu is the human-approved regime -> playbook menu.
	Menu(ctx context.Context) (*permission.Menu, error)
	// Permission is the track's current permission; nil with a nil error
	// means there is none (no entries).
	Permission(ctx context.Context, track string) (*permission.Permission, error)
}

// Static is an in-memory PermissionSource (tests, and a fast loop that is
// handed permissions directly). It is safe for concurrent use.
type Static struct {
	mu    sync.Mutex
	menu  *permission.Menu
	perms map[string]*permission.Permission
}

// NewStatic returns a Static source with a menu.
func NewStatic(menu *permission.Menu) *Static {
	return &Static{menu: menu, perms: map[string]*permission.Permission{}}
}

// Set makes p the current permission of its track (a copy is kept).
func (s *Static) Set(p permission.Permission) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p.Allowed = append([]string(nil), p.Allowed...)
	s.perms[p.Track] = &p
}

// Clear removes a track's permission.
func (s *Static) Clear(track string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.perms, track)
}

// Menu implements PermissionSource.
func (s *Static) Menu(context.Context) (*permission.Menu, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.menu == nil {
		return nil, errors.New("no menu")
	}
	return s.menu, nil
}

// Permission implements PermissionSource.
func (s *Static) Permission(_ context.Context, track string) (*permission.Permission, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.perms[track]
	if !ok {
		return nil, nil
	}
	c := *p
	c.Allowed = append([]string(nil), p.Allowed...)
	return &c, nil
}

// Files reads the menu and permissions from files on every call, so a
// newer permission written by the slow loop counts at once:
//
//	<Dir>/menu.json     the approved menu (a human writes it)
//	<Dir>/<track>.json  the track's current permission (the slow loop writes it)
//
// The default Dir is <data>/permission.
type Files struct {
	Dir string
}

// PermissionDir is the default permission dir under a data dir.
func PermissionDir(data string) string { return filepath.Join(data, "permission") }

// Menu implements PermissionSource.
func (f Files) Menu(context.Context) (*permission.Menu, error) {
	return permission.LoadMenu(filepath.Join(f.Dir, "menu.json"))
}

// Permission implements PermissionSource.
func (f Files) Permission(_ context.Context, track string) (*permission.Permission, error) {
	if !trackRE.MatchString(track) {
		return nil, fmt.Errorf("bad track %q", track)
	}
	b, err := os.ReadFile(filepath.Join(f.Dir, track+".json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var p permission.Permission
	if err := strictDecode(b, &p); err != nil {
		return nil, fmt.Errorf("%s.json: %w", track, err)
	}
	return &p, nil
}
