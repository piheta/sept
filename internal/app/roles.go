package app

import (
	"cmp"
	"errors"
	"reflect"
	"slices"

	"github.com/piheta/sept/internal/store"
)

// The owner of a server makes its roles, and gives them to people, see store/roles.go.

// SaveRole changes a role, or without an id makes a new one, which comes last.
func (a *App) SaveRole(server string, role Role) (string, error) {
	name, err := store.CleanName(role.Name)
	if err != nil {
		return "", err
	}
	fresh := role.ID == ""
	role.Name, role.ID = name, cmp.Or(role.ID, newID())
	return role.ID, a.changeRoles(server, func(r *store.Roles) error {
		if fresh {
			r.List = append(r.List, store.Role(role))
		} else if i := slices.IndexFunc(r.List, func(v store.Role) bool { return v.ID == role.ID }); i >= 0 {
			r.List[i] = store.Role(role)
		} else {
			return errors.New("that role is gone")
		}
		return nil
	})
}

// DeleteRole takes a role from everyone who has it.
func (a *App) DeleteRole(server, id string) error {
	return a.changeRoles(server, func(r *store.Roles) error {
		r.List = slices.DeleteFunc(r.List, func(v store.Role) bool { return v.ID == id })
		return nil
	})
}

// GiveRole gives someone a role, or takes it from them.
func (a *App) GiveRole(server, person, id string, on bool) error {
	return a.changeRoles(server, func(r *store.Roles) error {
		has := slices.DeleteFunc(r.Has[person], func(v string) bool { return v == id })
		if on {
			has = append(has, id)
		}
		r.Has[person] = has
		return nil
	})
}

// ArrangeRoles puts the roles in the given order. Those that it leaves out come after the others.
func (a *App) ArrangeRoles(server string, order []string) error {
	place := func(r store.Role) int {
		if i := slices.Index(order, r.ID); i >= 0 {
			return i
		}
		return len(order)
	}
	return a.changeRoles(server, func(r *store.Roles) error {
		slices.SortStableFunc(r.List, func(a, b store.Role) int { return cmp.Compare(place(a), place(b)) })
		return nil
	})
}

// changeRoles has change do that, and tells everyone unless nothing is different. It takes a
// connection, as our app also names what others did with their roles until now, see store.keep.
func (a *App) changeRoles(server string, change func(*store.Roles) error) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	s, err := a.server(server)
	if err != nil {
		return err
	}
	if !s.caughtUp {
		return errors.New("not connected to this server's node")
	}
	before, err := a.store.Roles(server)
	roles, err2 := a.store.Roles(server)
	if err := errors.Join(err, err2); err != nil {
		return err
	}
	if err := change(&roles); err != nil {
		return err
	}
	for person, ids := range roles.Has {
		ids = slices.DeleteFunc(ids, func(id string) bool { // which another change deleted
			return !slices.ContainsFunc(roles.List, func(v store.Role) bool { return v.ID == id })
		})
		if roles.Has[person] = ids; len(ids) == 0 {
			delete(roles.Has, person)
		}
	}
	if reflect.DeepEqual(roles, before) {
		return nil
	}
	if err := a.writeLocked(server, store.Entry{Kind: store.KindPart, Type: store.PartRoles, Roles: &roles}, "", a.flush); err != nil {
		return err
	}
	a.recount(s)
	return nil
}
