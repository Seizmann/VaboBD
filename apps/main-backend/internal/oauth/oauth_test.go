package oauth

import "testing"

func TestParseScopes(t *testing.T) {
	if got, ok := parseScopes(""); !ok || len(got) != 1 || got[0] != ScopeRead {
		t.Fatalf("empty scope = %v %v", got, ok)
	}
	if got, ok := parseScopes("mcp:write"); !ok || len(got) != 2 {
		t.Fatalf("write should imply read: %v %v", got, ok)
	}
	if _, ok := parseScopes("mcp:read admin"); ok {
		t.Fatal("unknown scope accepted")
	}
}

func TestValidRedirectURI(t *testing.T) {
	good := []string{
		"https://claude.ai/api/mcp/auth_callback",
		"http://localhost:3000/callback",
		"http://127.0.0.1:8080/cb",
	}
	bad := []string{
		"http://evil.example.com/cb",
		"https://example.com/cb#frag",
		"javascript:alert(1)",
		"https://user@example.com/cb",
		"not a url",
	}
	for _, u := range good {
		if !validRedirectURI(u) {
			t.Errorf("rejected good URI %s", u)
		}
	}
	for _, u := range bad {
		if validRedirectURI(u) {
			t.Errorf("accepted bad URI %s", u)
		}
	}
}
