package main

import "testing"

func TestIsLoopbackBaseURL(t *testing.T) {
	cases := []struct {
		raw  string
		want bool
	}{
		{"http://localhost:11434", true},
		{"http://127.0.0.1:8080/v1", true},
		{"http://[::1]:11434", true},
		{"https://api.openai.com/v1", false},
		{"https://gateway.example.com/v1", false},
		{"", false},
		{"://bad", false},
	}
	for _, c := range cases {
		if got := isLoopbackBaseURL(c.raw); got != c.want {
			t.Errorf("isLoopbackBaseURL(%q) = %v, want %v", c.raw, got, c.want)
		}
	}
}
