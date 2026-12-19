package config

import "testing"

func TestBackendsAreReadByName(t *testing.T) {
	t.Setenv("BITFAMINE_LLM_URL", "http://main")
	t.Setenv("BITFAMINE_LLM_BACKENDS", "q5, Router")
	t.Setenv("BITFAMINE_LLM_Q5_URL", "http://q5")
	t.Setenv("BITFAMINE_LLM_Q5_SLOTS", "2")
	t.Setenv("BITFAMINE_LLM_ROUTER_URL", "https://router")
	t.Setenv("BITFAMINE_LLM_ROUTER_MODEL", "big")
	s, err := FromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if q5 := s.LLM.Backends["q5"]; q5.URL != "http://q5" || q5.Slots != 2 {
		t.Errorf("q5 %+v", q5)
	}
	if r := s.LLM.Backends["router"]; r.URL != "https://router" || r.Model != "big" || r.Slots != 1 {
		t.Errorf("router %+v", r)
	}
	t.Setenv("BITFAMINE_LLM_BACKENDS", "empty")
	if _, err := FromEnv(); err == nil {
		t.Error("a backend without URL was accepted")
	}
}
