package controllers

import (
	"fmt"

	"github.com/piheta/sept/backend/models"
	"github.com/piheta/sept/backend/services"
)

type SignalingController struct {
	sn_con_handler *services.SnConnection
}

func NewSignalingController(sn_con_handler *services.SnConnection) *SignalingController {
	return &SignalingController{
		sn_con_handler: sn_con_handler,
	}
}

// SearchDht looks up a user by username via the signaling server.
func (sc *SignalingController) SearchDht(username string) (models.User, error) {
	userChan, err := sc.sn_con_handler.UserSearchRequest(username)
	if err != nil {
		return models.User{}, fmt.Errorf("failed to search DHT: %v", err)
	}
	return <-userChan, nil
}

// RequestFriend sends a friend request to the user with the given username and
// returns the proposed chat ID. The peer must accept before the WebRTC offer is
// dispatched.
func (sc *SignalingController) RequestFriend(username string) (string, error) {
	return sc.sn_con_handler.SendFriendRequest(username)
}

// AcceptFriend writes friend rows locally, pre-creates the answerer peer, and
// replies to the original requester with an accept message. Returns the new
// chat so the frontend can refresh its list.
func (sc *SignalingController) AcceptFriend(requesterID string) (models.Chat, error) {
	return sc.sn_con_handler.AcceptFriendRequest(requesterID)
}

// RejectFriend drops a pending inbound friend request without notifying the
// requester.
func (sc *SignalingController) RejectFriend(requesterID string) error {
	return sc.sn_con_handler.RejectFriendRequest(requesterID)
}
