package pagecheck

import "testing"

func TestPath(t *testing.T) {
	open := map[string]string{
		"/":                                      "/",
		"/?utm_source=mail":                      "/",
		"/checkout":                              "/checkout",
		"/pricing#plans":                         "/pricing",
		"/products/iphone-15-pro-max-256gb":      "/products/iphone-15-pro-max-256gb",
		"/products/12345678":                     "/products/12345678",
		"/blog/2026/12/how-we-moved-4-databases": "/blog/2026/12/how-we-moved-4-databases",
		"/@jo":                                   "/@jo",
		"/index.php":                             "/index.php",
		"/wiki/HowToBuildAHouse":                 "/wiki/HowToBuildAHouse",
		"/hakk%C4%B1m%C4%B1zda":                  "/hakk%C4%B1m%C4%B1zda",
		"/%E3%81%82%E3%81%84%E3%81%86%E3%81%88%E3%81%8A%E3%81%8B%E3%81%8D%E3%81%8F%E3%81%91%E3%81%93%E3%81%95%E3%81%97%E3%81%99%E3%81%9B%E3%81%9D%E3%81%9F": "/%E3%81%82%E3%81%84%E3%81%86%E3%81%88%E3%81%8A%E3%81%8B%E3%81%8D%E3%81%8F%E3%81%91%E3%81%93%E3%81%95%E3%81%97%E3%81%99%E3%81%9B%E3%81%9D%E3%81%9F",
		"/de/rechtsschutzversicherungsgesellschaften": "/de/rechtsschutzversicherungsgesellschaften",
		"/login":                        "/login",
		"/resettlement":                 "/resettlement",
		"/a//b":                         "/a//b",
		"/status/19025837465":           "/status/19025837465",
		"/blog/how-to-install-postgres": "/blog/how-to-install-postgres",
		"/docs/run-your-first-job":      "/docs/run-your-first-job",
		"/releases/v2.10.4":             "/releases/v2.10.4",
		"/join":                         "/join",
		"/archive":                      "/archive",
	}
	for uri, want := range open {
		if got := Path(uri); got != want {
			t.Errorf("Path(%q) = %q, want %q", uri, got, want)
		}
	}
	closed := []string{
		"", "*", "http://other.example/", "/logout", "/account/sign-out", "/account/signOut", "/log_out", "/users/logoff/",
		"/unsubscribe", "/newsletter/Unsubscribe/jo", "/opt-out", "/posts/12/delete", "/posts/deletePost", "/orders/9/cancel",
		"/confirm/12", "/email-confirmation", "/verify", "/auth/callback", "/oauth/start", "/reset-password", "/invite/Ab3d", "/api/token",
		"/admin/deleteall", "/cache/clear", "/admin/run-backup", "/orders/9/refund", "/install.php", "/cart/empty", "/db/seed", "/reboot",
		"/r/x7Kq2Zb9", "/s/a1b2c",
		"/u/jo@example.com", "/u/jo%40example.com",
		"/s/550e8400-e29b-41d4-a716-446655440000",
		"/r/9f86d081884c7d659a2feaa0c55ad015",
		"/r/V1StGXR8_Z5jdHi6B-myT",
		"/r/clh3g8x0w0000qz8f1a2b3c4d",
		"/r/01J9ZQ4T3K8M5N6P7R8S9TAVWX",
		"/r/eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N",
		"/r/kqzxvbnmwrtplkjhgfds",
		"/r/12345678901234567890",
		"/.env", "/.git/config", "/a/../b", "/a%2f..%2fb", "/a%0ab", "/bad%zz", "/bad%ff",
		"/" + string(make([]byte, 300)),
	}
	for _, uri := range closed {
		if got := Path(uri); got != "" {
			t.Errorf("Path(%q) = %q, want it left out", uri, got)
		}
	}
}
