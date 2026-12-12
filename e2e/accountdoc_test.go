//go:build e2e

package e2e_test

type docBot struct {
	UserName string `json:"userName"`
	Picture  string `json:"picture"`
}

type docGroup struct {
	ID         int64    `json:"id"`
	AccessHash int64    `json:"accessHash"`
	Title      string   `json:"title"`
	About      string   `json:"about"`
	Forum      bool     `json:"forum"`
	Members    []string `json:"members"`
	Admins     []string `json:"admins"`
	Rights     []string `json:"rights"`
}

type docChat struct {
	Kind     string `json:"kind"`
	ID       int64  `json:"id"`
	UserName string `json:"userName"`
}

type docCommunity struct {
	ID      int64     `json:"id"`
	Title   string    `json:"title"`
	Chats   []docChat `json:"chats"`
	Picture string    `json:"picture"`
}

type docPost struct {
	GroupID   int64  `json:"groupId"`
	ThreadID  int64  `json:"threadId"`
	MessageID int64  `json:"messageId"`
	Text      string `json:"text"`
}

type accountDoc struct {
	SignedIn    bool           `json:"signedIn"`
	Bots        []docBot       `json:"bots"`
	Groups      []docGroup     `json:"groups"`
	Communities []docCommunity `json:"communities"`
	Posts       []docPost      `json:"posts"`
}
