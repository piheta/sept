package services

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"sync"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/piheta/sept/backend/db"
	"github.com/piheta/sept/backend/models"
	"github.com/piheta/sept/backend/repos"
	"github.com/pion/webrtc/v4"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// Peer represents a single WebRTC connection to another user.
type Peer struct {
	UserID string
	IP     string
	Pc     *webrtc.PeerConnection
	Dc     *webrtc.DataChannel
}

type pendingOutgoing struct {
	TargetUserID string
	TargetIP     string
	ChatID       string
}

type pendingIncoming struct {
	RequesterID string
	IP          string
	Username    string
	ChatID      string
}

type SnConnection struct {
	ctx      context.Context
	ws       *websocket.Conn
	wsMu     sync.Mutex
	userChan chan models.User

	peers     map[string]*Peer
	peersByIP map[string]*Peer
	peersMu   sync.RWMutex

	pendingOut   map[string]pendingOutgoing
	pendingOutMu sync.Mutex

	pendingIn   map[string]pendingIncoming
	pendingInMu sync.Mutex
}

func NewSnConnection() *SnConnection {
	return &SnConnection{
		userChan:   make(chan models.User, 1),
		peers:      make(map[string]*Peer),
		peersByIP:  make(map[string]*Peer),
		pendingOut: make(map[string]pendingOutgoing),
		pendingIn:  make(map[string]pendingIncoming),
	}
}

func (s *SnConnection) SetContext(ctx context.Context) {
	s.ctx = ctx
}

// SnConnectionHandler dials the signaling server, announces this user,
// and processes inbound messages.
func (s *SnConnection) SnConnectionHandler() {
	var wg sync.WaitGroup
	wg.Add(1)
	go s.connectToSignalingServer(&wg)
	wg.Wait()
}

func (s *SnConnection) writeJSON(v interface{}) error {
	s.wsMu.Lock()
	defer s.wsMu.Unlock()
	if s.ws == nil {
		return fmt.Errorf("signaling websocket not connected")
	}
	return s.ws.WriteJSON(v)
}

func (s *SnConnection) connectToSignalingServer(wg *sync.WaitGroup) {
	defer wg.Done()

	ws, _, err := websocket.DefaultDialer.Dial("ws://127.0.0.1:8081/ws", nil)
	if err != nil {
		log.Printf("Failed to connect to signaling server: %v", err)
		return
	}
	s.wsMu.Lock()
	s.ws = ws
	s.wsMu.Unlock()
	defer func() {
		s.wsMu.Lock()
		_ = s.ws.Close()
		s.ws = nil
		s.wsMu.Unlock()
	}()

	annMsg, err := s.createAnnounceRequest()
	if err != nil {
		log.Printf("Failed to create announce request: %v", err)
		return
	}
	if err := s.writeJSON(annMsg); err != nil {
		log.Printf("Failed to send announce: %v", err)
		return
	}

	for {
		_, raw, err := ws.ReadMessage()
		if err != nil {
			log.Printf("Error reading signaling message: %v", err)
			return
		}
		var sigMessage models.SigMsg
		if err := json.Unmarshal(raw, &sigMessage); err != nil {
			log.Printf("Failed to unmarshal sigMessage: %v", err)
			continue
		}

		switch sigMessage.Type {
		case models.UserSearch:
			s.userSearchResponse(sigMessage)
		case models.UserAdd:
			s.onUserAddMsg(sigMessage)
		case models.Connection:
			s.onConnectionMsg(sigMessage)
		default:
			fmt.Println("Unknown message type:", sigMessage.Type)
		}
	}
}

func (s *SnConnection) createAnnounceRequest() (models.SigMsg, error) {
	cert, err := os.ReadFile(db.SEPT_DATA + "/user.jwt")
	if err != nil {
		return models.SigMsg{}, fmt.Errorf("failed to read cert: %v", err)
	}
	return models.SigMsg{
		Type: models.Announce,
		Data: models.AnnounceRequest{Cert: string(cert)},
	}, nil
}

// --- User search ---

func (s *SnConnection) UserSearchRequest(username string) (<-chan models.User, error) {
	req := models.SigMsg{
		Type: models.UserSearch,
		Data: models.UserSearchRequest{Username: username},
	}
	if err := s.writeJSON(req); err != nil {
		return nil, fmt.Errorf("failed to send search: %v", err)
	}
	return s.userChan, nil
}

func (s *SnConnection) userSearchResponse(msg models.SigMsg) {
	dataBytes, err := json.Marshal(msg.Data)
	if err != nil {
		log.Printf("Failed to marshal Data: %v", err)
		return
	}

	var dhtuser models.DhtUser
	if err := json.Unmarshal(dataBytes, &dhtuser); err != nil {
		log.Printf("Failed to unmarshal DhtUser: %v", err)
		return
	}
	if dhtuser.LoginCert == "" {
		s.userChan <- models.User{}
		return
	}
	if err := VerifyToken(dhtuser.LoginCert); err != nil {
		log.Printf("Token of found user is not valid: %v", err)
		s.userChan <- models.User{}
		return
	}
	user, err := ExtractUserFromJwt(dhtuser.LoginCert)
	if err != nil {
		log.Printf("Failed to extract found user: %v", err)
		s.userChan <- models.User{}
		return
	}
	user.Ip = dhtuser.IP
	s.userChan <- user
}

// --- Friend handshake ---

// SendFriendRequest looks up the target via DHT and sends a UserAdd request.
// Returns the proposed chat ID.
func (s *SnConnection) SendFriendRequest(targetUsername string) (string, error) {
	userCh, err := s.UserSearchRequest(targetUsername)
	if err != nil {
		return "", fmt.Errorf("search failed: %w", err)
	}
	target := <-userCh
	if target.ID == "" {
		return "", fmt.Errorf("user %s not found", targetUsername)
	}

	chatID := uuid.New().String()
	myCert, err := os.ReadFile(db.SEPT_DATA + "/user.jwt")
	if err != nil {
		return "", fmt.Errorf("failed to read own cert: %w", err)
	}

	s.pendingOutMu.Lock()
	s.pendingOut[target.ID] = pendingOutgoing{
		TargetUserID: target.ID,
		TargetIP:     target.Ip,
		ChatID:       chatID,
	}
	s.pendingOutMu.Unlock()

	msg := models.SigMsg{
		Type: models.UserAdd,
		Data: models.UserAddRequest{
			Phase:        "request",
			Cert:         string(myCert),
			ChatID:       chatID,
			DestUsername: targetUsername,
		},
	}
	if err := s.writeJSON(msg); err != nil {
		return "", fmt.Errorf("failed to send friend request: %w", err)
	}
	return chatID, nil
}

// AcceptFriendRequest writes the friend rows locally, pre-creates an answerer
// peer so the inbound SDP offer can be matched, and replies with an accept.
func (s *SnConnection) AcceptFriendRequest(requesterID string) (models.Chat, error) {
	s.pendingInMu.Lock()
	req, ok := s.pendingIn[requesterID]
	if ok {
		delete(s.pendingIn, requesterID)
	}
	s.pendingInMu.Unlock()
	if !ok {
		return models.Chat{}, fmt.Errorf("no pending request from %s", requesterID)
	}

	if err := s.persistFriend(req.RequesterID, req.Username, req.IP, req.ChatID); err != nil {
		return models.Chat{}, err
	}

	// Pre-create the answerer peer so the SDP offer that follows can be routed.
	if _, err := s.getOrCreatePeer(req.RequesterID, req.IP, false); err != nil {
		return models.Chat{}, fmt.Errorf("failed to create answerer peer: %w", err)
	}

	myCert, err := os.ReadFile(db.SEPT_DATA + "/user.jwt")
	if err != nil {
		return models.Chat{}, fmt.Errorf("failed to read own cert: %w", err)
	}

	reply := models.SigMsg{
		Type: models.UserAdd,
		Data: models.UserAddRequest{
			Phase:        "accept",
			Cert:         string(myCert),
			ChatID:       req.ChatID,
			DestUsername: req.Username,
		},
	}
	if err := s.writeJSON(reply); err != nil {
		return models.Chat{}, fmt.Errorf("failed to send accept: %w", err)
	}

	return models.Chat{ID: req.ChatID, Name: req.Username}, nil
}

func (s *SnConnection) RejectFriendRequest(requesterID string) error {
	s.pendingInMu.Lock()
	delete(s.pendingIn, requesterID)
	s.pendingInMu.Unlock()
	return nil
}

func (s *SnConnection) persistFriend(otherID, otherUsername, otherIP, chatID string) error {
	userRepo := repos.NewUserRepo(db.DB)
	chatRepo := repos.NewChatRepo(db.DB)
	userchatRepo := repos.NewUserchatRepo(db.DB)

	if err := userRepo.AddUser(models.User{
		ID:       otherID,
		Username: otherUsername,
		Ip:       otherIP,
		Avatar:   "https://fuibax.github.io/images/fulls/knight_sylvia.png",
	}); err != nil {
		return fmt.Errorf("failed to add friend user row: %w", err)
	}
	if err := chatRepo.AddChat(chatID, otherUsername, ""); err != nil {
		return fmt.Errorf("failed to add chat row: %w", err)
	}
	if err := userchatRepo.AddUserToChat(AuthedUser.ID, chatID); err != nil {
		return fmt.Errorf("failed to add self to chat: %w", err)
	}
	if err := userchatRepo.AddUserToChat(otherID, chatID); err != nil {
		return fmt.Errorf("failed to add friend to chat: %w", err)
	}
	return nil
}

func (s *SnConnection) onUserAddMsg(msg models.SigMsg) {
	dataBytes, err := json.Marshal(msg.Data)
	if err != nil {
		log.Printf("Failed to marshal UserAdd Data: %v", err)
		return
	}
	var ua models.UserAddRequest
	if err := json.Unmarshal(dataBytes, &ua); err != nil {
		log.Printf("Failed to unmarshal UserAdd: %v", err)
		return
	}
	sender, err := ExtractUserFromJwt(ua.Cert)
	if err != nil {
		log.Printf("Failed to extract sender from cert: %v", err)
		return
	}
	sender.Ip = ua.SrcIP

	switch ua.Phase {
	case "request":
		s.pendingInMu.Lock()
		s.pendingIn[sender.ID] = pendingIncoming{
			RequesterID: sender.ID,
			IP:          ua.SrcIP,
			Username:    sender.Username,
			ChatID:      ua.ChatID,
		}
		s.pendingInMu.Unlock()

		runtime.EventsEmit(s.ctx, "friend:request", map[string]string{
			"requester_id":       sender.ID,
			"requester_username": sender.Username,
			"chat_id":            ua.ChatID,
		})
	case "accept":
		s.pendingOutMu.Lock()
		pending, ok := s.pendingOut[sender.ID]
		if ok {
			delete(s.pendingOut, sender.ID)
		}
		s.pendingOutMu.Unlock()
		if !ok {
			log.Printf("Received accept from %s but no pending request", sender.ID)
			return
		}
		if pending.ChatID != ua.ChatID {
			log.Printf("Chat ID mismatch on accept: want %s got %s", pending.ChatID, ua.ChatID)
			return
		}
		if err := s.persistFriend(sender.ID, sender.Username, ua.SrcIP, ua.ChatID); err != nil {
			log.Printf("Failed to persist friend on accept: %v", err)
			return
		}
		runtime.EventsEmit(s.ctx, "friend:accepted", map[string]string{
			"friend_id":       sender.ID,
			"friend_username": sender.Username,
			"chat_id":         ua.ChatID,
		})

		peer, err := s.getOrCreatePeer(sender.ID, ua.SrcIP, true)
		if err != nil {
			log.Printf("Failed to create offerer peer for %s: %v", sender.ID, err)
			return
		}
		s.sendSDPOffer(peer)
	default:
		log.Printf("Unknown UserAdd phase: %s", ua.Phase)
	}
}

// --- WebRTC ---

// getOrCreatePeer returns an existing peer or creates a new one. When isOfferer is
// true a fresh datachannel is created; the answerer relies on OnDataChannel.
func (s *SnConnection) getOrCreatePeer(userID, ip string, isOfferer bool) (*Peer, error) {
	s.peersMu.Lock()
	defer s.peersMu.Unlock()

	if p, ok := s.peers[userID]; ok {
		if p.IP != ip && p.IP != "" {
			delete(s.peersByIP, p.IP)
		}
		p.IP = ip
		s.peersByIP[ip] = p
		return p, nil
	}

	cfg := webrtc.Configuration{
		ICEServers: []webrtc.ICEServer{
			{URLs: []string{"stun:stun.l.google.com:19302"}},
		},
	}
	pc, err := webrtc.NewPeerConnection(cfg)
	if err != nil {
		return nil, fmt.Errorf("create peer connection: %w", err)
	}
	p := &Peer{UserID: userID, IP: ip, Pc: pc}
	s.peers[userID] = p
	s.peersByIP[ip] = p

	pc.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c == nil {
			return
		}
		s.sendICECandidate(p, c)
	})
	pc.OnICEConnectionStateChange(func(state webrtc.ICEConnectionState) {
		fmt.Printf("[%s] ICE state: %s\n", userID, state.String())
	})
	pc.OnConnectionStateChange(func(state webrtc.PeerConnectionState) {
		fmt.Printf("[%s] Peer state: %s\n", userID, state.String())
	})
	pc.OnDataChannel(func(dc *webrtc.DataChannel) {
		fmt.Printf("[%s] inbound data channel %s\n", userID, dc.Label())
		s.bindDataChannel(p, dc)
	})

	if isOfferer {
		dc, err := pc.CreateDataChannel("sept", nil)
		if err != nil {
			return nil, fmt.Errorf("create data channel: %w", err)
		}
		s.bindDataChannel(p, dc)
	}

	return p, nil
}

func (s *SnConnection) bindDataChannel(p *Peer, dc *webrtc.DataChannel) {
	p.Dc = dc

	dc.OnOpen(func() {
		fmt.Printf("[%s] data channel open: %s\n", p.UserID, dc.Label())
	})
	dc.OnClose(func() {
		fmt.Printf("[%s] data channel closed\n", p.UserID)
	})
	dc.OnMessage(func(msg webrtc.DataChannelMessage) {
		var m models.Message
		if err := json.Unmarshal(msg.Data, &m); err != nil {
			log.Printf("Failed to unmarshal p2p message: %v", err)
			return
		}
		messageRepo := repos.NewMessageRepo(db.DB)
		if err := messageRepo.AddMessage(m); err != nil {
			log.Printf("Failed to persist inbound message: %v", err)
			return
		}
		runtime.EventsEmit(s.ctx, "message:new")
	})
}

// SendP2PMessage sends a JSON-encoded message on the datachannel for the given peer.
func (s *SnConnection) SendP2PMessage(peerUserID string, message models.Message) error {
	s.peersMu.RLock()
	p, ok := s.peers[peerUserID]
	s.peersMu.RUnlock()
	if !ok || p.Dc == nil {
		return fmt.Errorf("no open channel to peer %s", peerUserID)
	}
	b, err := json.Marshal(message)
	if err != nil {
		return fmt.Errorf("marshal p2p message: %w", err)
	}
	return p.Dc.Send(b)
}

// --- SDP / ICE plumbing ---

func (s *SnConnection) onConnectionMsg(sigMessage models.SigMsg) {
	dataBytes, err := json.Marshal(sigMessage.Data)
	if err != nil {
		log.Printf("Failed to marshal Connection data: %v", err)
		return
	}
	var cr models.ConnectionRequest
	if err := json.Unmarshal(dataBytes, &cr); err != nil {
		log.Printf("Failed to unmarshal ConnectionRequest: %v", err)
		return
	}
	switch cr.Type {
	case "offer":
		s.onSDPOffer(cr)
	case "answer":
		s.onSDPAnswer(cr)
	case "candidate":
		s.onICECandidate(cr)
	}
}

func (s *SnConnection) sendSDPOffer(p *Peer) {
	offer, err := p.Pc.CreateOffer(nil)
	if err != nil {
		log.Printf("CreateOffer: %v", err)
		return
	}
	if err := p.Pc.SetLocalDescription(offer); err != nil {
		log.Printf("SetLocalDescription: %v", err)
		return
	}
	msg := models.SigMsg{
		Type: models.Connection,
		Data: models.ConnectionRequest{
			Type:   "offer",
			DestIP: p.IP,
			Data:   base64.StdEncoding.EncodeToString([]byte(offer.SDP)),
		},
	}
	if err := s.writeJSON(msg); err != nil {
		log.Printf("send offer: %v", err)
	}
}

func (s *SnConnection) sendSDPAnswer(p *Peer, answer string) {
	msg := models.SigMsg{
		Type: models.Connection,
		Data: models.ConnectionRequest{
			Type:   "answer",
			DestIP: p.IP,
			Data:   answer,
		},
	}
	if err := s.writeJSON(msg); err != nil {
		log.Printf("send answer: %v", err)
	}
}

func (s *SnConnection) sendICECandidate(p *Peer, c *webrtc.ICECandidate) {
	candidateJSON, err := json.Marshal(c.ToJSON())
	if err != nil {
		log.Printf("marshal candidate: %v", err)
		return
	}
	msg := models.SigMsg{
		Type: models.Connection,
		Data: models.ConnectionRequest{
			Type:      "candidate",
			DestIP:    p.IP,
			Data:      string(candidateJSON),
			Candidate: c,
		},
	}
	if err := s.writeJSON(msg); err != nil {
		log.Printf("send candidate: %v", err)
	}
}

func (s *SnConnection) onSDPOffer(cr models.ConnectionRequest) {
	s.peersMu.RLock()
	p, ok := s.peersByIP[cr.SrcIP]
	s.peersMu.RUnlock()
	if !ok {
		log.Printf("Received offer from unknown peer at %s — friend handshake must precede WebRTC", cr.SrcIP)
		return
	}
	offerBytes, err := base64.StdEncoding.DecodeString(cr.Data)
	if err != nil {
		log.Printf("decode offer: %v", err)
		return
	}
	if err := p.Pc.SetRemoteDescription(webrtc.SessionDescription{
		Type: webrtc.SDPTypeOffer,
		SDP:  string(offerBytes),
	}); err != nil {
		log.Printf("SetRemoteDescription offer: %v", err)
		return
	}
	answer, err := p.Pc.CreateAnswer(nil)
	if err != nil {
		log.Printf("CreateAnswer: %v", err)
		return
	}
	if err := p.Pc.SetLocalDescription(answer); err != nil {
		log.Printf("SetLocalDescription answer: %v", err)
		return
	}
	s.sendSDPAnswer(p, base64.StdEncoding.EncodeToString([]byte(answer.SDP)))
}

func (s *SnConnection) onSDPAnswer(cr models.ConnectionRequest) {
	s.peersMu.RLock()
	p, ok := s.peersByIP[cr.SrcIP]
	s.peersMu.RUnlock()
	if !ok {
		log.Printf("Received answer from unknown peer at %s", cr.SrcIP)
		return
	}
	answerBytes, err := base64.StdEncoding.DecodeString(cr.Data)
	if err != nil {
		log.Printf("decode answer: %v", err)
		return
	}
	if err := p.Pc.SetRemoteDescription(webrtc.SessionDescription{
		Type: webrtc.SDPTypeAnswer,
		SDP:  string(answerBytes),
	}); err != nil {
		log.Printf("SetRemoteDescription answer: %v", err)
	}
}

func (s *SnConnection) onICECandidate(cr models.ConnectionRequest) {
	s.peersMu.RLock()
	p, ok := s.peersByIP[cr.SrcIP]
	s.peersMu.RUnlock()
	if !ok {
		log.Printf("Received candidate from unknown peer at %s", cr.SrcIP)
		return
	}
	var candidate webrtc.ICECandidateInit
	if err := json.Unmarshal([]byte(cr.Data), &candidate); err != nil {
		log.Printf("unmarshal candidate: %v", err)
		return
	}
	if err := p.Pc.AddICECandidate(candidate); err != nil {
		log.Printf("AddICECandidate: %v", err)
	}
}
