package contacts_sql

type ContactItem struct {
	PlayerID  string `json:"playerId"`
	Username  string `json:"username"`
	AvatarURL string `json:"avatarUrl,omitempty"`
}

type UserSearchResult struct {
	PlayerID  string `json:"playerId"`
	Username  string `json:"username"`
	IsContact bool   `json:"isContact"`
	AvatarURL string `json:"avatarUrl,omitempty"`
}
