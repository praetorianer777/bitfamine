package web_test

import "testing"

func TestNotificationsAreOffWithoutAServer(t *testing.T) {
	c := newClient(t)
	c.login("alice", false)
	if status, body := c.do("GET", "/api/me/notifications", nil); status != 200 || body["available"] != false {
		t.Fatalf("%d %v", status, body)
	}
	if status, body := c.do("PUT", "/api/me/notifications", map[string]any{"locale": "de"}); status != 400 || body["error"] != "notifications_off" {
		t.Fatalf("%d %v", status, body)
	}
}
