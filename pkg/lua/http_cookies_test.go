package lua

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A login that sets several cookies: a plugin sees each of them in response.cookies, by
// name, on every HTTP path; headers keep the first Set-Cookie as before (#370).
func cookieServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "userId", Value: "u1", Path: "/"})
		http.SetCookie(w, &http.Cookie{Name: "serviceToken", Value: "t0k3n", Path: "/"})
		http.SetCookie(w, &http.Cookie{Name: "dup", Value: "first"})
		http.SetCookie(w, &http.Cookie{Name: "dup", Value: "last"})
		if r.URL.Path == "/login" {
			http.SetCookie(w, &http.Cookie{Name: "hop", Value: "1"})
			http.Redirect(w, r, "/home", http.StatusFound)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	t.Cleanup(srv.Close)
	return srv
}

const wantCookies = "u1|t0k3n|last"

func TestPluginHTTPCookiesSync(t *testing.T) {
	srv := cookieServer(t)
	engine := sandboxEngine(t, "@t/old", `{api = 1, lan = true}`)
	r, e := runPlugin(t, engine, "@t/old", `
		local res = HTTP:new():get("`+srv.URL+`/")
		local c = res.cookies
		return c.userId .. "|" .. c.serviceToken .. "|" .. c.dup
	`)
	if e != "nil" || r != wantCookies {
		t.Fatalf("%q %s", r, e)
	}
	h, e := runPlugin(t, engine, "@t/old", `return tostring(HTTP:new():get("`+srv.URL+`/").headers)`)
	if !strings.Contains(h, `"Set-Cookie":"userId=u1; Path=/"`) {
		t.Errorf("headers changed: %s %s", h, e)
	}
}

func TestPluginHTTPCookiesAsync(t *testing.T) {
	srv := cookieServer(t)
	engine := sandboxEngine(t, "@t/old", `{api = 1, lan = true}`)
	engine.StartTimers()
	defer engine.StopTimers()
	if _, e := runPlugin(t, engine, "@t/old", `
		local p = Plugin:new("x")
		p.out = {}
		local function show(resp)
			local c = resp.cookies
			return c.userId .. "|" .. c.serviceToken .. "|" .. c.dup .. "#" .. tostring(resp.headers["set-cookie"] or resp.headers["Set-Cookie"])
		end
		p:httpRequest({ url = "`+srv.URL+`/" }, function(resp) p.out.helper = show(resp) end)
		p:httpRequest({ url = "`+srv.URL+`/login", followRedirects = false }, function(resp, err)
			p.out.stay = resp.status .. "#" .. tostring(resp.cookies.hop) .. "#" .. show(resp) .. "#" .. tostring(err)
		end)
		p:httpRequest({ url = "`+srv.URL+`/login" }, function(resp)
			p.out.follow = resp.status .. "#" .. tostring(resp.cookies.hop) .. "#" .. show(resp)
		end)
		HTTP:new():asyncGet("`+srv.URL+`/", function(resp) p.out.client = show(resp) end)
	`); e != "nil" {
		t.Fatal(e)
	}
	keys := []string{"helper", "stay", "follow", "client"}
	got := map[string]string{}
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline) && len(got) < len(keys); {
		pumpTimers(engine, 50*time.Millisecond)
		for _, k := range keys {
			if v, _ := engine.Execute(`tostring(Plugin._lookup("@t/old").out.` + k + `)`); v != "nil" {
				got[k] = v
			}
		}
	}
	want := wantCookies + "#userId=u1; Path=/"
	if got["helper"] != want || got["client"] != want {
		t.Errorf("helper %q, client %q, want %q", got["helper"], got["client"], want)
	}
	// without following, the redirect's own cookies are there; following, only the last response's
	if got["stay"] != "302#1#"+want+"#nil" {
		t.Errorf("login without following the redirect: %q", got["stay"])
	}
	if got["follow"] != "200#nil#"+want {
		t.Errorf("login following the redirect: %q", got["follow"])
	}
}
