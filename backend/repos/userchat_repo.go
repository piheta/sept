package repos

import (
	"database/sql"
)

type UserchatRepo struct {
	db *sql.DB
}

func NewUserchatRepo(db *sql.DB) *UserchatRepo {
	return &UserchatRepo{db: db}
}

func (ucr *UserchatRepo) AddUserToChat(user_id string, chat_id string) error {
	query := `INSERT OR IGNORE INTO user_chats (user_id, chat_id) VALUES (?, ?)`
	_, err := ucr.db.Exec(query, user_id, chat_id)
	return err
}

// GetOtherUserInChat returns the user_id of the other participant in a 1:1 chat.
// Returns sql.ErrNoRows if no other user is found.
func (ucr *UserchatRepo) GetOtherUserInChat(chat_id string, self_id string) (string, error) {
	query := `SELECT user_id FROM user_chats WHERE chat_id = ? AND user_id != ? LIMIT 1`
	var otherID string
	err := ucr.db.QueryRow(query, chat_id, self_id).Scan(&otherID)
	return otherID, err
}

func (ucr *UserchatRepo) SetDB(db *sql.DB) {
	ucr.db = db
}
