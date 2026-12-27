package main

import "testing"

func TestTokenStaysPrivate(t *testing.T) {
	for server, want := range map[string]bool{
		"https://r.example": true, "http://localhost:18080": true, "http://127.0.0.1:1": true, "http://[::1]:1": true,
		"http://r.example": false, "http://10.0.0.5:8080": false, "http://localhost.evil.example": false, "": false,
	} {
		if got := private(server); got != want {
			t.Errorf("private(%q) = %t, want %t", server, got, want)
		}
	}
}
