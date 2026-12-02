package wallapop

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestInboxAndConversationEmptySlicesSerializeAsEmptyArrays(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/bff/messaging/inbox":
			_, _ = w.Write([]byte(`{"user_hash":"mehash000001","unread_messages":0,"conversations":[],"next_from":""}`))
		case "/bff/messaging/conversation/convhash0001":
			_, _ = w.Write([]byte(`{"hash":"convhash0001","with_user":{"hash":"otherhash001","name":"Ana"},"item":{"hash":"itemhash0001","title":"Bike","price":{"amount":50,"currency":"EUR"}},"messages":{"messages":[],"next_from":""},"unread_messages":0,"channel":"ch1"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := New("test")
	c.APIBase = srv.URL
	c.Tokens = staticTokenSource("tok")

	inbox, err := c.Inbox(context.Background(), false, 30, 30, "")
	if err != nil {
		t.Fatalf("Inbox failed: %v", err)
	}
	rawInbox, err := json.Marshal(inbox)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawInbox), `"conversations":[]`) || strings.Contains(string(rawInbox), `"conversations":null`) {
		t.Fatalf("empty Inbox serialized null conversations: %s", rawInbox)
	}

	conv, err := c.Conversation(context.Background(), "convhash0001")
	if err != nil {
		t.Fatalf("Conversation failed: %v", err)
	}
	rawConv, err := json.Marshal(conv)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawConv), `"messages":[]`) || strings.Contains(string(rawConv), `"messages":null`) {
		t.Fatalf("empty Conversation serialized null messages: %s", rawConv)
	}
}
