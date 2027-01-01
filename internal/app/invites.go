package app

import (
	"errors"
	"log/slog"
	"strings"

	"github.com/piheta/sept/internal/client"
	"github.com/piheta/sept/internal/invite"
	"github.com/piheta/sept/internal/proto"
	"github.com/piheta/sept/internal/store"
)

// A link that lets people into a server has a code, see invite.Pack, and the address of the node
// where the invite waits. Whoever joins has to connect to that node anyway.

const (
	linkPrefix  = "sept://join/"
	inviteLogin = "sept-invites-v1 " // see proto.Box
)

// spell adds the address of a node to a code, unless it's the one that every app knows.
func spell(code, node string) string {
	if len(publicNodes) > 0 && node == publicNodes[0] {
		return code
	}
	return code + "@" + node
}

func unspell(text string) (code, node string, err error) {
	code, node, spelled := strings.Cut(strings.TrimSpace(text), "@")
	if !spelled && len(publicNodes) > 0 {
		return code, publicNodes[0], nil
	}
	node, err = invite.NormalizeNode(node)
	return code, node, err
}

// Invite returns a link that lets people into a server for a week. With alone, those that this
// device made before stop working.
func (a *App) Invite(id string, alone bool) (Invite, error) {
	a.mu.Lock()
	_, err := a.server(id)
	a.mu.Unlock()
	if err != nil {
		return Invite{}, err
	}
	inv, err := a.store.Invite(id)
	if err == nil && inv.Key != nil && len(inv.Key.Secret) == 0 {
		err = errOut
	}
	if err != nil {
		return Invite{}, err
	}
	return a.leaveInvite(inv, alone)
}

func (a *App) leaveInvite(inv invite.Invite, alone bool) (Invite, error) {
	code, sealed := inv.Pack()
	box, err := client.Box(a.ctx, inv.Node, a.id.For(inviteLogin+inv.Server("")),
		proto.Box{ID: invite.Box(code).Room(), Data: sealed, Alone: alone})
	if _, refused := errors.AsType[*client.Refused](err); refused || box.Error != "" {
		return Invite{}, err
	} else if err != nil {
		slog.Info("leave invite", "node", hostOf(inv.Node), "error", err)
		return Invite{}, errors.New("this server can't be reached. Check your connection, and try again")
	}
	return Invite{Link: linkPrefix + spell(code, inv.Node), Others: box.Others}, nil
}

func (a *App) JoinServer(link string) (string, error) {
	inv, err := a.openInvite(link)
	if err != nil {
		return "", err
	}
	return a.take(inv)
}

func (a *App) openInvite(link string) (inv invite.Invite, err error) {
	text, ok := strings.CutPrefix(strings.TrimSpace(link), linkPrefix)
	code, node, err := unspell(text)
	if !ok || err != nil {
		return inv, invite.ErrInvalid
	}
	box, err := client.Box(a.ctx, node, a.id, proto.Box{ID: invite.Box(code).Room()})
	if err != nil {
		slog.Info("open invite", "node", hostOf(node), "error", err)
		if refused, ok := errors.AsType[*client.Refused](err); ok && refused.TooOld {
			return inv, err
		}
		return inv, errors.New("this server can't be reached. Check your connection, or ask for a new invite")
	}
	if inv, err = invite.Unpack(code, box.Data); err != nil {
		return inv, err
	}
	if inv.Name, err = store.CleanName(inv.Name); err != nil {
		return inv, invite.ErrInvalid
	}
	return inv, nil
}
