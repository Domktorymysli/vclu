package lua

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/netip"
	"sync"
	"time"

	lua "github.com/yuin/gopher-lua"

	"github.com/Domktorymysli/vclu/pkg/httpdigest"
	"github.com/Domktorymysli/vclu/pkg/plugins"
)

// HTTPManager manages HTTP client instances for Lua
type HTTPManager struct {
	mu             sync.RWMutex
	clients        map[string]*http.Client
	asyncResponses map[string]*asyncHTTPResponse
	asyncInFlight  map[string]bool
	asyncMu        sync.Mutex
	onRequest      func(hasError bool)     // callback for metrics
	onPolicy       func(instanceID string) // an instance's lan or internet changed
	// instances (plugin ids) that may not connect to local addresses
	noLAN map[string]bool
	// instances that may connect only to these local addresses
	lanHosts map[string][]netip.Prefix
	// plugin instances that reach local addresses only on these ports (plugin.json's lan.ports)
	lanPorts map[string][]int
	// instances (API 2 plugins) that may reach only these internet hosts
	internet map[string]plugins.InternetHosts
	// plugin instances (their lan was set): not to vclu's own ports on this machine
	plugins  map[string]bool
	ownAddr  func(netip.Addr) bool // tests replace it
	ownPorts func() []int          // vclu's TCP ports (SetOwnPorts); nil: every port
	// tests: what counts as local, and names resolved without DNS
	isLocal     func(netip.Addr) bool
	testResolve map[string]string
}

// asyncResponseTTL bounds how long a response nobody collected (the waiter timed out or was
// aborted) stays in memory.
const asyncResponseTTL = 5 * time.Minute

// asyncHTTPResponse holds the response from an async HTTP request
type asyncHTTPResponse struct {
	Status  int
	Body    string
	Headers map[string]string
	Cookies map[string]string
	Error   string
	doneAt  time.Time
}

// digestAuth is a user and password for servers that ask for HTTP Digest; nil sends none.
type digestAuth struct {
	user, password string
}

// NewHTTPManager creates a new HTTP manager
func NewHTTPManager() *HTTPManager {
	return &HTTPManager{
		clients:        make(map[string]*http.Client),
		asyncResponses: make(map[string]*asyncHTTPResponse),
		asyncInFlight:  make(map[string]bool),
		noLAN:          make(map[string]bool),
		lanHosts:       make(map[string][]netip.Prefix),
		lanPorts:       make(map[string][]int),
		internet:       make(map[string]plugins.InternetHosts),
		plugins:        make(map[string]bool),
		ownAddr:        ownAddr,
		isLocal:        defaultIsLocal,
	}
}

// SetInternet limits an instance's internet hosts to hosts (empty: none); nil allows any.
func (hm *HTTPManager) SetInternet(instanceID string, hosts plugins.InternetHosts) {
	hm.mu.Lock()
	defer hm.policyChanged(instanceID)
	defer hm.mu.Unlock()
	if hosts == nil {
		delete(hm.internet, instanceID)
	} else {
		hm.internet[instanceID] = hosts
	}
}

// SetLANAllowed sets whether an instance may connect to local addresses.
func (hm *HTTPManager) SetLANAllowed(instanceID string, allowed bool) {
	hm.mu.Lock()
	defer hm.policyChanged(instanceID)
	defer hm.mu.Unlock()
	hm.plugins[instanceID] = true
	if allowed {
		delete(hm.noLAN, instanceID)
	} else {
		hm.noLAN[instanceID] = true
	}
}

// SetLANHosts narrows an instance's local addresses to hosts; nil allows any.
func (hm *HTTPManager) SetLANHosts(instanceID string, hosts []netip.Prefix) {
	hm.mu.Lock()
	defer hm.policyChanged(instanceID)
	defer hm.mu.Unlock()
	if hosts == nil {
		delete(hm.lanHosts, instanceID)
	} else {
		hm.lanHosts[instanceID] = hosts
	}
}

// SetOwnPorts: the TCP ports vclu listens on (panel, MQTT broker, HomeKit); a plugin's HTTP
// does not reach them on this machine's addresses. Without it, no port of this machine.
func (hm *HTTPManager) SetOwnPorts(fn func() []int) {
	hm.mu.Lock()
	hm.ownPorts = fn
	hm.mu.Unlock()
}

// currentOwnPorts: as set now (a cached client's dialer reads it on every dial); nil: every port.
func (hm *HTTPManager) currentOwnPorts() []int {
	hm.mu.RLock()
	fn := hm.ownPorts
	hm.mu.RUnlock()
	if fn == nil {
		return nil
	}
	return fn()
}

// SetLAN sets lan, its hosts and its ports at once, so no request sees the new permission
// with the old lists; nil ports: any local port.
func (hm *HTTPManager) SetLAN(instanceID string, allowed bool, hosts []netip.Prefix, ports []int) {
	hm.mu.Lock()
	defer hm.policyChanged(instanceID)
	defer hm.mu.Unlock()
	hm.plugins[instanceID] = true
	if allowed {
		delete(hm.noLAN, instanceID)
	} else {
		hm.noLAN[instanceID] = true
	}
	if hosts == nil {
		delete(hm.lanHosts, instanceID)
	} else {
		hm.lanHosts[instanceID] = hosts
	}
	if ports == nil {
		delete(hm.lanPorts, instanceID)
	} else {
		hm.lanPorts[instanceID] = ports
	}
}

// SetOnPolicy: called, without the lock, after an instance's lan or internet changed.
func (hm *HTTPManager) SetOnPolicy(fn func(instanceID string)) {
	hm.mu.Lock()
	hm.onPolicy = fn
	hm.mu.Unlock()
}

func (hm *HTTPManager) policyChanged(instanceID string) {
	hm.mu.RLock()
	fn := hm.onPolicy
	hm.mu.RUnlock()
	if fn != nil {
		fn(instanceID)
	}
}

// SetOnRequest sets the callback for HTTP request metrics
func (hm *HTTPManager) SetOnRequest(fn func(hasError bool)) {
	hm.mu.Lock()
	hm.onRequest = fn
	hm.mu.Unlock()
}

// policy: where the instance may connect now, as its HTTP does.
func (hm *HTTPManager) policy(instanceID string) dialPolicy {
	hm.mu.Lock()
	defer hm.mu.Unlock()
	return hm.policyLocked(instanceID)
}

func (hm *HTTPManager) policyLocked(instanceID string) dialPolicy {
	hosts, narrowed := hm.lanHosts[instanceID]
	internet, restricted := hm.internet[instanceID]
	p := dialPolicy{
		plugin: instanceID, noLAN: hm.noLAN[instanceID], narrowed: narrowed, lanHosts: hosts,
		restricted: restricted, internet: internet, isLocal: hm.isLocal, resolve: hm.testResolve,
	}
	if hm.plugins[instanceID] {
		p.ownAddr, p.ownPorts = hm.ownAddr, hm.currentOwnPorts
		ports, listed := hm.lanPorts[instanceID]
		p.lanPorts, p.lanPortsListed = ports, listed
		p.lanPort = p.pluginLANPort
	}
	return p
}

// getOrCreateClient gets or creates an HTTP client for the given instance
func (hm *HTTPManager) getOrCreateClient(instanceID string, timeout int, verifySSL, followRedirects bool) (*http.Client, dialPolicy) {
	hm.mu.Lock()
	defer hm.mu.Unlock()

	policy := hm.policyLocked(instanceID)
	hosts, narrowed, restricted, internet := policy.lanHosts, policy.narrowed, policy.restricted, policy.internet
	// Generate cache key based on settings
	cacheKey := fmt.Sprintf("%s_%d_%v_%v_%v_%v_%v_%v_%q_%v_%v_%v", instanceID, timeout, verifySSL, followRedirects,
		policy.noLAN, narrowed, hosts, restricted, internet, policy.ownAddr != nil, policy.lanPortsListed, policy.lanPorts)

	// Return existing client if available
	if client, ok := hm.clients[cacheKey]; ok {
		return client, policy
	}

	// Create new client with specified settings
	transport := &http.Transport{
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: !verifySSL,
		},
		MaxIdleConns:        10,
		MaxIdleConnsPerHost: 5,
		IdleConnTimeout:     30 * time.Second,
	}
	if policy.noLAN || narrowed || restricted || policy.resolve != nil || policy.ownAddr != nil {
		transport.DialContext = policy.dialContext
	}

	client := &http.Client{
		Timeout:   time.Duration(timeout) * time.Millisecond,
		Transport: transport,
	}

	if !followRedirects {
		client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		}
	} else if restricted {
		// every redirect's host is checked as the request's
		client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("stopped after 10 redirects")
			}
			return policy.checkURL(req.URL)
		}
	}

	hm.clients[cacheKey] = client
	return client, policy
}

// Request performs a synchronous HTTP request
func (hm *HTTPManager) Request(instanceID, method, url string, headers map[string]string, body string, timeout int, verifySSL, followRedirects bool) (int, string, map[string]string, error) {
	return hm.RequestContext(context.Background(), instanceID, method, url, headers, body, timeout, verifySSL, followRedirects)
}

// RequestContext is Request that also ends when ctx does (a callback's time limit).
func (hm *HTTPManager) RequestContext(ctx context.Context, instanceID, method, url string, headers map[string]string, body string, timeout int, verifySSL, followRedirects bool) (int, string, map[string]string, error) {
	status, respBody, respHeaders, _, err := hm.request(ctx, instanceID, method, url, headers, body, timeout, verifySSL, followRedirects, nil)
	return status, respBody, respHeaders, err
}

// request also returns the response's cookies by name (the last one of a repeated name);
// those of a redirect the client followed are not among them.
func (hm *HTTPManager) request(ctx context.Context, instanceID, method, url string, headers map[string]string, body string, timeout int, verifySSL, followRedirects bool, digest *digestAuth) (int, string, map[string]string, map[string]string, error) {
	client, policy := hm.getOrCreateClient(instanceID, timeout, verifySSL, followRedirects)
	if digest != nil && timeout > 0 {
		// both requests of the exchange within one timeout, as Lua waits for one; 0 is no
		// timeout, as the client's
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(timeout)*time.Millisecond)
		defer cancel()
	}

	var bodyReader io.Reader
	if body != "" {
		bodyReader = bytes.NewBufferString(body)
	}

	req, err := http.NewRequestWithContext(ctx, method, url, bodyReader)
	if err != nil {
		hm.recordRequest(true)
		return 0, "", nil, nil, fmt.Errorf("failed to create request: %w", err)
	}
	if err := policy.checkURL(req.URL); err != nil {
		hm.recordRequest(true)
		return 0, "", nil, nil, err
	}

	// Set headers
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	// Perform request
	var resp *http.Response
	if digest != nil {
		resp, err = httpdigest.Do(client, req, digest.user, digest.password)
	} else {
		resp, err = client.Do(req)
	}
	if err != nil {
		hm.recordRequest(true)
		return 0, "", nil, nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	// Read body
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		hm.recordRequest(true)
		return resp.StatusCode, "", nil, nil, fmt.Errorf("failed to read response: %w", err)
	}

	// Extract response headers
	respHeaders := make(map[string]string)
	for k, v := range resp.Header {
		if len(v) > 0 {
			respHeaders[k] = v[0]
		}
	}

	cookies := make(map[string]string)
	for _, c := range resp.Cookies() {
		cookies[c.Name] = c.Value
	}

	hm.recordRequest(false)
	return resp.StatusCode, string(respBody), respHeaders, cookies, nil
}

// recordRequest calls the metrics callback if set
func (hm *HTTPManager) recordRequest(hasError bool) {
	hm.mu.RLock()
	fn := hm.onRequest
	hm.mu.RUnlock()
	if fn != nil {
		fn(hasError)
	}
}

// AsyncRequest performs an asynchronous HTTP request. Its response is collected by requestID
// with GetAsyncResponse, so concurrent requests never see each other's results.
func (hm *HTTPManager) AsyncRequest(instanceID, requestID, method, url string, headers map[string]string, body string, timeout int, verifySSL, followRedirects bool) {
	hm.asyncRequest(instanceID, requestID, method, url, headers, body, timeout, verifySSL, followRedirects, nil)
}

func (hm *HTTPManager) asyncRequest(instanceID, requestID, method, url string, headers map[string]string, body string, timeout int, verifySSL, followRedirects bool, digest *digestAuth) {
	hm.asyncMu.Lock()
	if _, done := hm.asyncResponses[requestID]; hm.asyncInFlight[requestID] || done {
		log.Printf("[HTTP] Warning: async request id %s reused before its response was collected", requestID)
	}
	hm.asyncInFlight[requestID] = true
	hm.asyncMu.Unlock()

	go func() {
		status, respBody, respHeaders, cookies, err := hm.request(context.Background(), instanceID, method, url, headers, body, timeout, verifySSL, followRedirects, digest)

		resp := &asyncHTTPResponse{Status: status, Body: respBody, Headers: respHeaders, Cookies: cookies, doneAt: time.Now()}
		if err != nil {
			resp = &asyncHTTPResponse{Error: err.Error(), doneAt: resp.doneAt}
		}

		hm.asyncMu.Lock()
		delete(hm.asyncInFlight, requestID)
		for id, r := range hm.asyncResponses {
			if resp.doneAt.Sub(r.doneAt) > asyncResponseTTL {
				delete(hm.asyncResponses, id)
			}
		}
		hm.asyncResponses[requestID] = resp
		hm.asyncMu.Unlock()
	}()
}

// GetAsyncResponse retrieves and removes an async response; nil while it is not ready
func (hm *HTTPManager) GetAsyncResponse(requestID string) *asyncHTTPResponse {
	hm.asyncMu.Lock()
	defer hm.asyncMu.Unlock()

	resp, ok := hm.asyncResponses[requestID]
	if ok {
		delete(hm.asyncResponses, requestID)
	}
	return resp
}

// registerHTTPFunctions registers Go HTTP functions in Lua
func registerHTTPFunctions(L *lua.LState, hm *HTTPManager) {
	// __go_http_request(instanceId, method, url, headersJson, body, timeout, verifySSL, followRedirects, digestUser, digestPassword)
	// Returns: status, body, headersJson, error, cookiesJson
	L.SetGlobal("__go_http_request", L.NewFunction(func(L *lua.LState) int {
		instanceID := L.CheckString(1)
		method := L.CheckString(2)
		url := L.CheckString(3)
		headersJSON := L.OptString(4, "{}")
		body := L.OptString(5, "")
		timeout := L.OptInt(6, 30000)
		verifySSL := L.OptBool(7, true)
		followRedirects := L.OptBool(8, true)

		// Parse headers JSON
		var headers map[string]string
		if err := json.Unmarshal([]byte(headersJSON), &headers); err != nil {
			headers = make(map[string]string)
		}

		ctx := baseContext(L.Context()) // the request's goroutines may not ask the Lua-only budget
		if ctx == nil {
			ctx = context.Background()
		}
		status, respBody, respHeaders, cookies, err := hm.request(ctx, instanceID, method, url, headers, body, timeout, verifySSL, followRedirects, optDigest(L, 9))

		L.Push(lua.LNumber(status))
		L.Push(lua.LString(respBody))

		// Convert response headers to JSON
		respHeadersJSON, _ := json.Marshal(respHeaders)
		L.Push(lua.LString(string(respHeadersJSON)))

		if err != nil {
			L.Push(lua.LString(err.Error()))
		} else {
			L.Push(lua.LNil)
		}
		pushCookies(L, cookies)

		return 5
	}))

	// __go_http_async_request(instanceId, requestId, method, url, headersJson, body, timeout, verifySSL, followRedirects, digestUser, digestPassword)
	// Returns immediately, result retrieved later via __go_http_get_async_response
	L.SetGlobal("__go_http_async_request", L.NewFunction(func(L *lua.LState) int {
		instanceID := L.CheckString(1)
		requestID := L.CheckString(2)
		method := L.CheckString(3)
		url := L.CheckString(4)
		headersJSON := L.OptString(5, "{}")
		body := L.OptString(6, "")
		timeout := L.OptInt(7, 30000)
		verifySSL := L.OptBool(8, true)
		followRedirects := L.OptBool(9, true)

		// Parse headers JSON
		var headers map[string]string
		if err := json.Unmarshal([]byte(headersJSON), &headers); err != nil {
			headers = make(map[string]string)
		}

		hm.asyncRequest(instanceID, requestID, method, url, headers, body, timeout, verifySSL, followRedirects, optDigest(L, 10))

		return 0
	}))

	// __go_http_set_lan(instanceId, allowed, hosts, ports): PluginSandbox sets it for each plugin,
	// the hosts the user narrowed it to (a table of strings, nil: any local address) and the
	// local ports plugin.json's lan.ports allows (a table of numbers, nil: any port)
	L.SetGlobal("__go_http_set_lan", L.NewFunction(func(L *lua.LState) int {
		id := L.CheckString(1)
		var hosts []netip.Prefix
		if t, ok := L.Get(3).(*lua.LTable); ok {
			var names []string
			t.ForEach(func(_, v lua.LValue) { names = append(names, v.String()) })
			parsed, err := plugins.ParseHosts(names)
			if err != nil {
				log.Printf("[HTTP] %s: %v; no local address allowed", id, err)
				parsed = []netip.Prefix{}
			}
			hosts = parsed
		}
		var ports []int
		if t, ok := L.Get(4).(*lua.LTable); ok {
			ports = []int{}
			t.ForEach(func(_, v lua.LValue) {
				if n, ok := v.(lua.LNumber); ok {
					ports = append(ports, int(n))
				}
			})
		}
		hm.SetLAN(id, L.ToBool(2), hosts, ports)
		return 0
	}))

	// __go_http_set_internet(instanceId, hosts): the internet hosts of an API 2 plugin (a
	// table, empty: none); nil any
	L.SetGlobal("__go_http_set_internet", L.NewFunction(func(L *lua.LState) int {
		id := L.CheckString(1)
		var hosts plugins.InternetHosts
		if t, ok := L.Get(2).(*lua.LTable); ok {
			var names []string
			t.ForEach(func(_, v lua.LValue) { names = append(names, v.String()) })
			parsed, err := plugins.NormalizeInternetHosts(names)
			if err != nil {
				log.Printf("[HTTP] %s: %v; no internet host allowed", id, err)
			}
			hosts = append(plugins.InternetHosts{}, parsed...)
		}
		hm.SetInternet(id, hosts)
		return 0
	}))

	// __go_http_get_async_response(requestId)
	// Returns: status, body, headersJson, error, cookiesJson (or nil if not ready)
	L.SetGlobal("__go_http_get_async_response", L.NewFunction(func(L *lua.LState) int {
		requestID := L.CheckString(1)

		resp := hm.GetAsyncResponse(requestID)
		if resp == nil {
			L.Push(lua.LNil)
			return 1
		}

		L.Push(lua.LNumber(resp.Status))
		L.Push(lua.LString(resp.Body))

		respHeadersJSON, _ := json.Marshal(resp.Headers)
		L.Push(lua.LString(string(respHeadersJSON)))

		if resp.Error != "" {
			L.Push(lua.LString(resp.Error))
		} else {
			L.Push(lua.LNil)
		}
		pushCookies(L, resp.Cookies)

		return 5
	}))
}

// pushCookies pushes the response's cookies as a JSON object, {} when there are none.
func pushCookies(L *lua.LState, cookies map[string]string) {
	if cookies == nil {
		cookies = map[string]string{}
	}
	j, _ := json.Marshal(cookies)
	L.Push(lua.LString(string(j)))
}

// optDigest reads the Digest user and password at argument n; none without a user.
func optDigest(L *lua.LState, n int) *digestAuth {
	user := L.OptString(n, "")
	if user == "" {
		return nil
	}
	return &digestAuth{user: user, password: L.OptString(n+1, "")}
}
