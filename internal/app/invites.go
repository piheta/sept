package app

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"log/slog"
	"strings"
	"sync"
	"time"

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
	// iconSide is how many pixels the picture in an invite has. Cards show it at 36, and sharp
	// screens have two or three for each. That makes a few KB, and a node has 256 MB for invites.
	iconSide = 96
)

var errAway = errors.New("this server can't be reached. Check your connection, or ask for a new invite")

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
	if inv.Icon, err = a.smallIcon(id); err != nil {
		slog.Warn("no picture in the invite", "error", err)
	}
	return a.leaveInvite(inv, alone)
}

// smallIcon makes a small one of a server's picture, without what is beside the middle. Of one that
// moves, it's the still one.
func (a *App) smallIcon(id string) ([]byte, error) {
	s, err := a.store.Server(id)
	if err != nil || s.Icon == "" {
		return nil, err
	}
	still, _, _ := strings.Cut(s.Icon, ".")
	data, err := a.store.Picture(still)
	if err != nil {
		return nil, err
	}
	from, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	all := from.Bounds()
	side := min(all.Dx(), all.Dy())
	corner := all.Min.Add(image.Pt((all.Dx()-side)/2, (all.Dy()-side)/2))
	size := min(side, iconSide)
	to := image.NewRGBA(image.Rect(0, 0, size, size))
	for i := range size * size {
		part := image.Rect(i%size*side/size, i/size*side/size, (i%size+1)*side/size, (i/size+1)*side/size).Add(corner)
		to.Set(i%size, i/size, average(from, part))
	}
	var out bytes.Buffer
	err = jpeg.Encode(&out, to, &jpeg.Options{Quality: 80})
	return out.Bytes(), err
}

func average(from image.Image, part image.Rectangle) color.Color {
	var r, g, b, n uint32
	for y := part.Min.Y; y < part.Max.Y; y++ {
		for x := part.Min.X; x < part.Max.X; x++ {
			r1, g1, b1, _ := from.At(x, y).RGBA()
			r, g, b, n = r+r1>>8, g+g1>>8, b+b1>>8, n+1
		}
	}
	return color.RGBA{uint8(r / n), uint8(g / n), uint8(b / n), 255}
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

func (a *App) JoinServer(link string) (id string, err error) {
	inv, err := a.openInvite(link)
	if err == nil {
		id, err = a.take(inv)
	}
	if errors.Is(err, invite.ErrEnded) { // after a new key, its node still has it
		_, node, _ := wayOf(link)
		a.mu.Lock()
		a.cards[link] = &card{InviteCard: InviteCard{Node: hostOf(node), Problem: "ended"}, asked: time.Now()}
		a.mu.Unlock()
	}
	return id, err
}

func (a *App) openInvite(link string) (invite.Invite, error) {
	code, node, err := wayOf(link)
	if err != nil {
		return invite.Invite{}, err
	}
	return a.readBox(code, node)
}

// wayOf returns the code in a link, and the address of the node where the invite waits.
func wayOf(link string) (code, node string, err error) {
	text, ok := strings.CutPrefix(strings.TrimSpace(link), linkPrefix)
	if code, node, err = unspell(text); !ok || err != nil {
		return "", "", invite.ErrInvalid
	}
	return code, node, nil
}

// readBox gets the invite that a code leads to. Whoever made it can have put anything in there.
func (a *App) readBox(code, node string) (inv invite.Invite, err error) {
	box, err := client.Box(a.ctx, node, a.id, proto.Box{ID: invite.Box(code).Room()})
	if err != nil {
		slog.Info("open invite", "node", hostOf(node), "error", err)
		if refused, ok := errors.AsType[*client.Refused](err); ok && refused.TooOld {
			return inv, err
		}
		return inv, errAway
	}
	if inv, err = invite.Unpack(code, box.Data); err != nil {
		return inv, err
	}
	if inv.Name, err = store.CleanName(inv.Name); err != nil || !store.NamesItsNode(inv) {
		return inv, invite.ErrInvalid
	}
	if store.CheckPicture(inv.Icon) != nil {
		inv.Icon = nil
	}
	return inv, nil
}

// An invite in a chat shows as a card with what it leads to. Only the node where it waits can tell us
// that, and it sees who asks, and when. See usual for where we ask by ourselves.

const (
	cardsAtOnce = 3           // that we ask a node for by ourselves. A slow one holds up no other
	maxCards    = 500         // that we remember
	cardAgain   = time.Minute // until we ask a node again that we couldn't reach
)

// card is what came of asking for an invite. It's held while we do, so nobody asks twice.
type card struct {
	sync.Mutex
	InviteCard
	err   error
	asked time.Time
}

// ReadInvite returns what to show of an invite, and asks the node for that once. server is where the
// message with it is, or "" if it's anywhere else. With ask, someone wants to know what it leads to, and
// we go wherever the link says.
func (a *App) ReadInvite(server, link string, ask bool) (InviteCard, error) {
	code, node, err := wayOf(link)
	if err != nil {
		return InviteCard{}, err
	}
	host := hostOf(node)
	a.mu.Lock()
	known, c := a.usual(server, host), a.cards[link]
	if c == nil && (ask || known != nil) {
		if len(a.cards) >= maxCards {
			clear(a.cards)
		}
		c = &card{}
		a.cards[link] = c
	}
	a.mu.Unlock()
	if c == nil {
		return InviteCard{Node: host}, nil
	}
	c.Lock()
	defer c.Unlock()
	if !c.asked.IsZero() && (c.Problem != "away" || !ask && time.Since(c.asked) < cardAgain) {
		return c.InviteCard, c.err
	}
	if !ask {
		if known == nil {
			return InviteCard{Node: host}, nil
		}
		node = known.conn.Address
		known.asking <- struct{}{}
		defer func() { <-known.asking }()
	}
	inv, err := a.readBox(code, node)
	c.asked, c.InviteCard, c.err = time.Now(), InviteCard{Node: host}, nil
	switch {
	case err == nil: // the server can be on another node than the invite
		c.InviteCard = InviteCard{Node: hostOf(inv.Node), ID: inv.Server(""), Name: inv.Name}
		if len(inv.Icon) > 0 {
			c.Icon = "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(inv.Icon)
		}
	case errors.Is(err, invite.ErrEnded):
		c.Problem = "ended"
	case errors.Is(err, errAway):
		c.Problem = "away"
	default:
		c.err = err
	}
	return c.InviteCard, c.err
}

// usual returns our connection to the node of a server or a private chat, if an invite that someone wrote
// there waits on the same node. Only then we ask for it by ourselves, as that node knows already that we are
// there. We use our own address of it, whatever token or key the link has. Expects a.mu.
func (a *App) usual(server, host string) *link {
	if s := a.servers[server]; s != nil && hostOf(s.link.conn.Address) == host {
		return s.link
	}
	return nil
}
