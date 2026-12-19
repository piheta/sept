package controllers

import (
	"fmt"

	"github.com/piheta/sept/backend/models"
	"github.com/piheta/sept/backend/repos"
	"github.com/piheta/sept/backend/services"
)

type MessageController struct {
	message_repo   *repos.MessageRepo
	userchat_repo  *repos.UserchatRepo
	sn_con_handler *services.SnConnection
}

func NewMessageController(messageRepo *repos.MessageRepo, userchatRepo *repos.UserchatRepo, snCon *services.SnConnection) *MessageController {
	return &MessageController{
		message_repo:   messageRepo,
		userchat_repo:  userchatRepo,
		sn_con_handler: snCon,
	}
}

func (mc *MessageController) SendMessage(content string, chat_id string) ([]models.Message, error) {
	msg := models.Message{
		ChatID:  chat_id,
		UserID:  services.AuthedUser.ID,
		Content: content,
	}
	signedMsg, err := services.SignMessage(msg)
	if err != nil {
		return nil, fmt.Errorf("failed to sign message: %w", err)
	}

	peerID, err := mc.userchat_repo.GetOtherUserInChat(chat_id, services.AuthedUser.ID)
	if err == nil && peerID != "" {
		if sendErr := mc.sn_con_handler.SendP2PMessage(peerID, signedMsg); sendErr != nil {
			fmt.Printf("p2p send to %s failed: %v\n", peerID, sendErr)
		}
	}

	if err := mc.message_repo.AddMessage(signedMsg); err != nil {
		return nil, fmt.Errorf("failed to persist message: %w", err)
	}
	return mc.message_repo.GetMessagesByChatID(chat_id)
}

func (mc *MessageController) GetMessagesByChatID(chat_id string) ([]models.Message, error) {
	return mc.message_repo.GetMessagesByChatID(chat_id)
}
